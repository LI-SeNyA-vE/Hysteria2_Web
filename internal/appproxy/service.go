// Package appproxy runs authenticated, independently revocable TCP listeners.
package appproxy

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/9seconds/mtg/v2/mtglib"

	"hysteria2-web/internal/hyconfig"
	"hysteria2-web/internal/models"
	"hysteria2-web/internal/portcheck"
)

type Report struct {
	Services       *ServiceResults `json:"services,omitempty"`
	ServiceRound   int64           `json:"serviceRound,omitempty"`
	Revision       uint            `json:"revision,omitempty"`
	Firewall       string          `json:"firewall,omitempty"`
	ID             uint            `json:"id"`
	Port           int             `json:"port"`
	Used           int64           `json:"used"`
	State          string          `json:"state"`
	BusyReason     string          `json:"busyReason,omitempty"`
	TelegramStatus string          `json:"telegramStatus,omitempty"`
	Alternative    int             `json:"alternative,omitempty"`
}
type Manager struct {
	serviceRoutes func() []hyconfig.ServiceRoute
	checks        map[probePath]*routeCheck
	probeSlots    chan struct{}
	route         func(uint, uint) string
	endpoints     map[int]*endpoint
	reserved      map[int]bool
	firewall      map[int]string
	firewallOff   bool
	ctx           context.Context
	mu            sync.Mutex
	tasks         map[uint]*task
	lease         time.Time
	cert          func() (*tls.Certificate, error)
}
type task struct {
	cfg              models.AppProxy
	ctx              context.Context
	cancel           context.CancelFunc
	budget           sync.Mutex // Serialize limit edits with byte reservations.
	used             atomic.Int64
	endpoint         *endpoint
	route            func(uint, uint) string
	telegramMu       sync.RWMutex
	telegramProxy    *mtglib.Proxy
	telegramActivity telegramActivity
	state            string
	conflict         portConflict
}

type portConflict struct {
	reason      string
	alternative int
}

func New(ctx context.Context, cert func() (*tls.Certificate, error), routes ...func(uint, uint) string) *Manager {
	m := &Manager{endpoints: map[int]*endpoint{}, ctx: ctx, tasks: make(map[uint]*task), cert: cert}
	if len(routes) > 0 {
		m.route = routes[0]
	}
	go func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				m.Apply(nil)
				return
			case now := <-tick.C:
				m.mu.Lock()
				for _, t := range m.tasks {
					if t.state != "running" {
						continue
					}
					if reason := t.reason(now); reason != "" {
						t.stop(reason)
					} else if now.After(m.lease) {
						t.stop("offline")
					}
				}
				m.mu.Unlock()
			}
		}
	}()
	return m
}

// ReserveTCP excludes the panel's own listeners, including dormant services.
// Call before the first Apply.
func (m *Manager) ReserveTCP(ports ...int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.reserved == nil {
		m.reserved = make(map[int]bool)
	}
	for _, port := range ports {
		m.reserved[port] = true
	}
}

func (t *task) reason(now time.Time) string {
	cfg := t.cfg
	cfg.Used = t.used.Load()
	return cfg.StopReason(now)
}

func (t *task) stop(reason string) {
	t.cancel()
	if t.endpoint != nil {
		e := t.endpoint
		delete(e.members, t)
		if len(e.members) == 0 {
			e.Close()
			delete(e.owner.endpoints, t.cfg.Port)
		}
		t.endpoint = nil
	}
	if t.telegramProxy != nil {
		go func() {
			t.telegramMu.Lock()
			defer t.telegramMu.Unlock()
			t.telegramProxy.Shutdown()
		}()
	}
	t.state = reason
}

func (m *Manager) Reports() []Report {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Report, 0, len(m.tasks))
	for id, t := range m.tasks {
		state := m.firewall[t.cfg.Port]
		if !t.cfg.AutoFirewall || m.firewallOff {
			state = "manual"
		} else if state == "" {
			state = "pending"
		}
		status := t.state
		report := Report{
			ID: id, Revision: t.cfg.Revision, Port: t.cfg.Port, Used: t.used.Load(),
			Firewall: state, State: status,
		}
		if status == "running" {
			path, ok := t.probePath()
			if !ok {
				report.State = "route"
			} else if c := m.checks[path]; c != nil && c.result != nil {
				report.Services = c.result.forKind(t.cfg.Kind)
				report.ServiceRound = c.round
			}
		}
		if status == "busy" {
			report.BusyReason, report.Alternative = t.conflict.reason, t.conflict.alternative
		}
		if report.State == "running" && t.cfg.Kind == "mtproto" {
			report.TelegramStatus = t.telegramActivity.status(time.Now())
		}
		out = append(out, report)
	}
	return out
}

// A lease prevents a disconnected node from serving revoked credentials indefinitely.
func (m *Manager) Apply(list []models.AppProxy) {
	if runtime.GOOS != "linux" {
		m.apply(list, nil)
		return
	}
	m.apply(list, m.start)
}

func (m *Manager) apply(list []models.AppProxy, start func(*task) error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ctx.Err() != nil {
		list = nil
	}
	now := time.Now()
	m.lease = now.Add(90 * time.Second)
	next := make(map[uint]models.AppProxy)
	taken := make(map[int]bool)
	for _, p := range list {
		next[p.ID] = p
		taken[p.Port] = true
	}
	for id, t := range m.tasks {
		p, ok := next[id]
		if ok && t.keep(p, now) {
			continue
		}
		if t.state == "running" {
			t.stop("disabled")
		}
		delete(m.tasks, id)
		if ok {
			p.Used = max(p.Used, t.used.Load())
			next[id] = p
		}
	}
	// A mismatched protocol cannot join an existing listener. Its failure
	// must not block other accounts of the listener's own protocol.
	type group struct {
		port int
		kind string
	}
	busy := make(map[group]portConflict)
	for id, p := range next {
		if m.tasks[id] != nil || !p.Enabled {
			continue
		}
		ctx, cancel := context.WithCancel(m.ctx)
		t := &task{route: m.route, cfg: p, ctx: ctx, cancel: cancel}
		t.used.Store(p.Used)
		m.tasks[id] = t
		if reason := t.reason(time.Now()); reason != "" {
			t.stop(reason)
			continue
		}
		if start == nil {
			t.stop("linux")
			continue
		}
		key := group{p.Port, p.Kind}
		conflict, found := busy[key]
		if !found {
			err := start(t)
			switch {
			case err == nil:
				continue
			case errors.Is(err, errReserved):
				conflict.reason = "reserved"
			case errors.Is(err, syscall.EADDRINUSE):
				conflict.reason = "in_use"
			case errors.Is(err, errProtocol):
				conflict.reason = "protocol"
			default:
				t.stop("error")
				continue
			}
			conflict.alternative = m.suggestTCP(p.Port, taken)
			busy[key] = conflict
			taken[conflict.alternative] = true
		}
		t.conflict = conflict
		t.stop("busy")
	}
}

// Called with Manager.mu held. Live edits keep connections and the local
// counter. A renewed account needs a fresh context after stop cancelled it.
func (t *task) keep(p models.AppProxy, now time.Time) bool {
	if !p.Enabled || p.Port != t.cfg.Port || p.Kind != t.cfg.Kind || p.Login != t.cfg.Login ||
		p.Secret != t.cfg.Secret || p.RouteID != t.cfg.RouteID || p.ExitID != t.cfg.ExitID {
		return false
	}
	t.cfg.Revision = p.Revision
	t.cfg.AutoFirewall = p.AutoFirewall
	t.cfg.Expires = p.Expires
	t.budget.Lock()
	t.cfg.Limit = p.Limit
	t.budget.Unlock()
	if reason := t.reason(now); reason != "" {
		if t.state == "running" {
			t.stop(reason)
		} else {
			t.state = reason
			t.conflict = portConflict{}
		}
		return true
	}
	return t.state == "linux" || (t.state == "running" && t.ctx.Err() == nil)
}

// Check the node's TCP stack as well as ports assigned in this sync.
func (m *Manager) suggestTCP(port int, taken map[int]bool) int {
	for range 100 {
		port++
		if port > 65535 {
			port = 1024
		}
		if m.reserved[port] || taken[port] {
			continue
		}
		ln, err := portcheck.Bind("tcp", "", port)
		if errors.Is(err, syscall.EADDRINUSE) {
			continue
		}
		if err != nil {
			return 0
		}
		ln.Close()
		return port
	}
	return 0
}

var (
	errReserved = errors.New("port reserved for a local service")
	errProtocol = errors.New("port belongs to another proxy protocol")
)

// Membership is protected by Manager.mu. A listener survives individual revocations.
type endpoint struct {
	net.Listener
	owner   *Manager
	kind    string
	members map[*task]bool
}

func (m *Manager) start(t *task) error {
	p := t.cfg
	if p.Port < 1024 || p.Port > 65535 || p.Secret == "" {
		return errors.New("invalid proxy")
	}
	if m.reserved[p.Port] {
		return errReserved
	}
	e := m.endpoints[p.Port]
	if e != nil && e.kind != p.Kind {
		return errProtocol
	}
	switch p.Kind {
	case "mtproto":
		proxy, err := t.telegram()
		if err != nil {
			return err
		}
		t.telegramProxy = proxy
	case "http", "https", "socks5":
		if p.Login == "" {
			return errors.New("missing login")
		}
		if p.Kind == "https" {
			if m.cert == nil {
				return errors.New("missing certificate")
			}
			if _, err := m.cert(); err != nil {
				return err
			}
		}
	default:
		return errors.New("invalid protocol")
	}
	if e == nil {
		ln, err := net.Listen("tcp", ":"+strconv.Itoa(p.Port))
		if err != nil {
			return err
		}
		if p.Kind == "https" {
			ln = tls.NewListener(ln, &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return m.cert() }})
		}
		e = &endpoint{Listener: ln, owner: m, kind: p.Kind, members: map[*task]bool{}}
		m.endpoints[p.Port] = e
		go e.run()
	}
	e.members[t] = true
	t.endpoint = e
	t.state = "running"
	return nil
}

func (e *endpoint) run() {
	slots := make(chan struct{}, 128)
	for {
		c, err := e.Accept()
		if err != nil {
			e.owner.mu.Lock()
			for t := range e.members {
				t.stop("error")
			}
			e.owner.mu.Unlock()
			return
		}
		select {
		case slots <- struct{}{}:
			go func() {
				defer func() { <-slots }()
				defer c.Close()
				e.owner.mu.Lock()
				accounts := make([]*task, 0, len(e.members))
				for t := range e.members {
					accounts = append(accounts, t)
				}
				e.owner.mu.Unlock()
				if len(accounts) > 0 {
					serveAccounts(c, accounts)
				}
			}()
		default:
			c.Close()
		}
	}
}

// Count traffic on authenticated upstream connections only. Reserve bytes
// before forwarding so concurrent sessions cannot overrun the shared cap.
type meter struct {
	net.Conn
	t *task
}

func (m meter) claim(n int) int {
	m.t.budget.Lock()
	defer m.t.budget.Unlock()
	if limit := m.t.cfg.Limit; limit > 0 {
		n = min(n, int(max(int64(0), limit-m.t.used.Load())))
	}
	m.t.used.Add(int64(n))
	return n
}
func (m meter) Read(b []byte) (int, error) {
	n, err := m.Conn.Read(b)
	if allowed := m.claim(n); allowed < n {
		return allowed, net.ErrClosed
	}
	return n, err
}
func (m meter) Write(b []byte) (int, error) {
	allowed := m.claim(len(b))
	if allowed == 0 {
		return 0, net.ErrClosed
	}
	n, err := m.Conn.Write(b[:allowed])
	m.t.used.Add(int64(n - allowed))
	if n < len(b) && err == nil {
		err = net.ErrClosed
	}
	return n, err
}
func (m meter) CloseWrite() error {
	if c, ok := m.Conn.(interface{ CloseWrite() error }); ok {
		return c.CloseWrite()
	}
	return m.Close()
}
