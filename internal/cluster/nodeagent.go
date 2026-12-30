package cluster

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"hysteria2-web/internal/appproxy"
	"hysteria2-web/internal/config"
	"hysteria2-web/internal/hysteria"
	"hysteria2-web/internal/portcheck"
	"hysteria2-web/internal/version"
)

// NodeAgent работает на ноде: регистрируется на main и держит heartbeat-цикл.
type NodeAgent struct {
	peer                netip.Addr
	mainRTT             rttSample
	results             chan ProxyCheck
	proxies             *appproxy.Manager
	cfg                 *config.Config
	mgr                 *hysteria.Manager
	statsSecret         string
	lastVersion         int64
	lastCertSHA256      string
	lastPort            int
	nextTLS             time.Time
	tlsDomain, tlsError string
}

func NewNodeAgent(cfg *config.Config, mgr *hysteria.Manager, proxies *appproxy.Manager) *NodeAgent {
	if !strings.HasPrefix(cfg.Main.URL, "https://") || !strings.HasPrefix(cfg.Main.Token, "node_") {
		proxies = nil
	}
	return &NodeAgent{cfg: cfg, mgr: mgr, proxies: proxies}
}

// Run запускает регистрацию и бесконечный heartbeat (отменяется через ctx).
func (a *NodeAgent) Run(ctx context.Context) {

	// Первая регистрация — повторяем до успеха
	for {
		if err := a.register(ctx); err != nil {
			log.Printf("nodeagent: регистрация: %v, повтор через 5с", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
			continue
		}
		break
	}

	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := a.heartbeat(ctx); err != nil {
				log.Printf("nodeagent: heartbeat: %v", err)
			}
		}
	}
}

func (a *NodeAgent) register(ctx context.Context) error {
	// Имя ноды: hostname если доступен, иначе роль (для Docker/dev)
	name := nodeName(a.cfg)
	req := RegisterRequest{SupportsRoutes: true, SupportsProfiles: true,
		Role:          a.cfg.Role,
		Name:          name,
		PublicIP:      a.cfg.PublicIP,
		Hy2Port:       a.cfg.Hy2.Port,
		Hy2Version:    a.mgr.InstalledVersion(),
		CertSHA256:    a.mgr.CertSHA256(),
		CascadeTarget: a.cfg.CascadeTarget,
	}
	desired, err := a.post(ctx, "/api/node/register", req)
	if err != nil {
		return err
	}
	return a.applyIfChanged(ctx, desired)
}

func (a *NodeAgent) heartbeat(ctx context.Context) error {
	// Main only keeps the latest maxNodeLogLines per node.
	logs := a.mgr.LogBuf().Lines()
	logs = logs[max(0, len(logs)-maxNodeLogLines):]
	req := HeartbeatRequest{SupportsRoutes: true, SupportsProfiles: true, SupportsPortCheck: true,
		Name:         nodeName(a.cfg),
		Running:      a.mgr.IsRunning(),
		CertSHA256:   a.lastCertSHA256,
		TLS:          a.tlsReport(),
		Usage:        map[string]UsageStat{},
		Logs:         logs,
		PanelVersion: version.Version,
		Hy2Version:   a.mgr.InstalledVersion(),
		Hy2Port:      a.lastPort,
	}
	if a.proxies != nil {
		req.SupportsProxies = true
		req.SharedProxies = true
		req.ProxyEdits = true
		if a.results == nil {
			a.results = make(chan ProxyCheck, 4)
		}
		req.SupportsChecks = true
		for len(a.results) > 0 && len(req.MainResults) < 4 {
			req.MainResults = append(req.MainResults, <-a.results)
		}
		req.ProxyReports = a.proxies.Reports()
		if req.Running && a.cfg.Role == "node1" {
			req.RouteReports = a.proxies.RouteReports()
		}
	}
	if a.cfg.Role == "node1" && req.Running {
		usage := a.mgr.ReadTraffic(a.statsSecret)
		req.Traffic = a.mgr.TrafficSample()
		for name, v := range usage {
			req.Usage[name] = UsageStat(v)
		}
	} else if a.cfg.Role == "node2" && req.Running && a.statsSecret != "" {
		// The exit sees the shared cascade login, never charge it to users.
		req.ExitTraffic = a.mgr.ReadExitTraffic(a.statsSecret)
	}
	req.MainRTTMillis = a.mainRTT.millis(time.Now())
	desired, err := a.post(ctx, "/api/node/heartbeat", req)
	if err != nil {
		return err
	}
	if probe := desired.PortCheck; probe != nil {
		if err := a.mgr.CheckPort(probe.Port); err != nil {
			probe.Error = err.Error()
			var conflict *portcheck.Conflict
			if errors.As(err, &conflict) {
				probe.Alternative = conflict.Alternative
			}
		}
		req.PortResult = probe
		req.Usage = nil
		req.Traffic = nil
		req.ExitTraffic = nil
		req.MainRTTMillis = a.mainRTT.millis(time.Now())
		req.Logs = nil
		desired, err = a.post(ctx, "/api/node/heartbeat", req)
		if err != nil {
			return err
		}
	}
	if a.proxies != nil {
		a.proxies.Apply(desired.Proxies)
		a.proxies.CheckServices(desired.ServiceRound)
		if ip := a.peer; ip.IsValid() && len(desired.MainChecks) <= 4 {
			for _, c := range desired.MainChecks {
				go func() {
					c.OK = checkTCP(ctx, ip, c.Port)
					select {
					case a.results <- c:
					default:
					}
				}()
			}
		}
	}
	return a.applyIfChanged(ctx, desired)
}

func (a *NodeAgent) applyIfChanged(ctx context.Context, desired DesiredNodeConfig) error {
	// Обновление панели если main запросил другую версию
	if desired.DesiredPanelVersion != "" && desired.DesiredPanelVersion != version.Version {
		log.Printf("nodeagent: запрошено обновление до %s (текущая %s)", desired.DesiredPanelVersion, version.Version)
		if err := selfUpdate(ctx, desired.DesiredPanelVersion); err != nil {
			log.Printf("nodeagent: ошибка обновления: %v", err)
		}
		// selfUpdate завершает процесс — дальше не выполняется
		return nil
	}

	a.tlsDomain = desired.TLSDomain
	a.ensureTLS(desired.TLSDomain)
	if err := a.mgr.ActivateNodeTLS(desired.TLSDomain); err != nil {
		return err
	}
	pin := a.mgr.CertSHA256()
	if desired.Version == a.lastVersion && pin == a.lastCertSHA256 {
		return nil // конфиг не изменился
	}
	log.Printf("nodeagent: применяю конфиг версии %d", desired.Version)

	nc := hysteria.NodeConfig{
		Routes:        desired.ServerConfig.Routes,
		Port:          desired.ServerConfig.Port,
		Transport:     desired.ServerConfig.Transport,
		Users:         desired.ServerConfig.Users,
		ObfsPassword:  desired.ServerConfig.ObfsPassword,
		MasqueradeURL: desired.ServerConfig.MasqueradeURL,
		StatsSecret:   desired.ServerConfig.StatsSecret,
		BandwidthUp:   desired.ServerConfig.BandwidthUp,
		BandwidthDown: desired.ServerConfig.BandwidthDown,
		Run:           desired.Run,
	}
	nc.Cascade = desired.CascadeClient
	if err := a.mgr.ApplyNodeConfig(ctx, nc); err != nil {
		return fmt.Errorf("применение конфига: %w", err)
	}

	a.statsSecret = nc.StatsSecret
	a.lastVersion = desired.Version
	a.lastPort = nc.Port
	if a.lastPort == 0 {
		a.lastPort = a.cfg.Hy2.Port
	}
	// Обновляем certSHA256 после возможной генерации
	a.lastCertSHA256 = pin
	if pin == "" && !a.mgr.HasExternalTLS() {
		a.lastCertSHA256 = a.mgr.CertSHA256()
	}
	return nil
}

// nodeName возвращает hostname сервера, либо роль как запасной вариант (Docker/dev).
func nodeName(cfg *config.Config) string {
	if h, err := os.Hostname(); err == nil && h != "" {
		return h
	}
	return cfg.Role
}

func (a *NodeAgent) post(ctx context.Context, path string, body any) (DesiredNodeConfig, error) {
	a.peer = netip.Addr{}
	a.mainRTT = rttSample{}
	data, err := json.Marshal(body)
	if err != nil {
		return DesiredNodeConfig{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(a.cfg.Main.URL, "/")+path, bytes.NewReader(data))
	if err != nil {
		return DesiredNodeConfig{}, err
	}
	var connection atomic.Pointer[httptrace.GotConnInfo]
	if req.URL.Scheme == "https" && http.DefaultTransport != nil {
		// A CONNECT proxy is not the Main machine. Skip probes in that case.
		if proxy, err := http.ProxyFromEnvironment(req); err == nil && proxy == nil {
			req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
				GotConn: func(info httptrace.GotConnInfo) { connection.Store(&info) },
			}))
		}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Node-Token", a.cfg.Main.Token)

	resp, err := (&http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		return DesiredNodeConfig{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return DesiredNodeConfig{}, fmt.Errorf("main вернул %d для %s", resp.StatusCode, path)
	}
	var desired DesiredNodeConfig
	if err := json.NewDecoder(resp.Body).Decode(&desired); err != nil {
		return DesiredNodeConfig{}, err
	}
	// Read the kernel estimate after a successful exchange, including when
	// the transport reused an idle connection. Report it on the next beat.
	if info := connection.Load(); info != nil {
		if addr, ok := info.Conn.RemoteAddr().(*net.TCPAddr); ok && addr.IP.IsGlobalUnicast() {
			a.peer = peerIP(addr.String())
			a.mainRTT = rttSample{at: time.Now(), micros: tcpRTTMicros(info.Conn)}
		}
	}
	return desired, nil
}
