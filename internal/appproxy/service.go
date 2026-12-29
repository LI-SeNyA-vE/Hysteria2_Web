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
	"time"

	"github.com/9seconds/mtg/v2/mtglib"

	"hysteria2-web/internal/models"
	"hysteria2-web/internal/portcheck"
)

type Report struct {
	Firewall    string `json:"firewall,omitempty"`
	ID          uint   `json:"id"`
	Port        int    `json:"port"`
	Used        int64  `json:"used"`
	State       string `json:"state"`
	Alternative int    `json:"alternative,omitempty"`
}
type Manager struct {
	route       func(uint, uint) string
	endpoints   map[int]*endpoint
	firewallOff bool
	ctx         context.Context
	mu          sync.Mutex
	tasks       map[uint]*task
	lease       time.Time
	cert        func() (*tls.Certificate, error)
}
type task struct {
	firewall      string
	cfg           models.AppProxy
	ctx           context.Context
	cancel        context.CancelFunc
	used          atomic.Int64
	endpoint      *endpoint
	route         func(uint, uint) string
	telegramMu    sync.RWMutex
	telegramProxy *mtglib.Proxy
	state         string
	alternative   int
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
		state := t.firewall
		if !t.cfg.AutoFirewall || m.firewallOff {
			state = "manual"
		} else if state == "" {
			state = "pending"
		}
		status := t.state
		if status == "running" && t.cfg.ExitID != 0 && (t.route == nil || t.route(t.cfg.RouteID, t.cfg.ExitID) == "") {
			status = "route"
		}
		out = append(out, Report{Firewall: state, ID: id, Port: t.cfg.Port, Used: t.used.Load(), State: status, Alternative: t.alternative})
	}
	return out
}

// A lease prevents a disconnected node from serving revoked credentials indefinitely.
func (m *Manager) Apply(list []models.AppProxy) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ctx.Err() != nil {
		list = nil
	}
	m.lease = time.Now().Add(90 * time.Second)
	next := make(map[uint]models.AppProxy)
	for _, p := range list {
		next[p.ID] = p
	}
	for id, t := range m.tasks {
		p, ok := next[id]
		if ok && t.cfg.AutoFirewall != p.AutoFirewall {
			t.cfg.AutoFirewall = p.AutoFirewall
			t.firewall = ""
		}
		if !ok || (t.state == "running" && t.ctx.Err() != nil) || !p.Enabled || p.Port != t.cfg.Port || p.Secret != t.cfg.Secret || p.Kind != t.cfg.Kind || p.RouteID != t.cfg.RouteID || p.ExitID != t.cfg.ExitID || t.state == "offline" || t.state == "busy" || t.state == "error" {
			t.stop("disabled")
			delete(m.tasks, id)
			if ok {
				p.Used = max(p.Used, t.used.Load())
				next[id] = p
			}
		}
	}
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
		if runtime.GOOS != "linux" {
			t.stop("linux")
			continue
		}
		if err := m.start(t); err != nil {
			if errors.Is(err, errPort) {
				t.alternative, _ = portcheck.Suggest("tcp", "", p.Port)
				t.stop("busy")
			} else {
				t.stop("error")
			}
		}
	}
}

var errPort = errors.New("port unavailable")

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
	e := m.endpoints[p.Port]
	if e == nil {
		ln, err := net.Listen("tcp", ":"+strconv.Itoa(p.Port))
		if err != nil {
			return errPort
		}
		if p.Kind == "https" {
			ln = tls.NewListener(ln, &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return m.cert() }})
		}
		e = &endpoint{Listener: ln, owner: m, kind: p.Kind, members: map[*task]bool{}}
		m.endpoints[p.Port] = e
		go e.run()
	}
	if e.kind != p.Kind {
		return errPort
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
	for {
		used := m.t.used.Load()
		if limit := m.t.cfg.Limit; limit > 0 {
			n = min(n, int(max(int64(0), limit-used)))
		}
		if m.t.used.CompareAndSwap(used, used+int64(n)) {
			return n
		}
	}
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
