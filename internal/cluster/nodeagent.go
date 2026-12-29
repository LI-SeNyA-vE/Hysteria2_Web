package cluster

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"hysteria2-web/internal/appproxy"
	"hysteria2-web/internal/config"
	"hysteria2-web/internal/hysteria"
	"hysteria2-web/internal/portcheck"
	"hysteria2-web/internal/version"
)

// NodeAgent работает на ноде: регистрируется на main и держит heartbeat-цикл.
type NodeAgent struct {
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

func NewNodeAgent(cfg *config.Config, mgr *hysteria.Manager) *NodeAgent {
	return &NodeAgent{cfg: cfg, mgr: mgr}
}

// Run запускает регистрацию и бесконечный heartbeat (отменяется через ctx).
func (a *NodeAgent) Run(ctx context.Context) {
	if strings.HasPrefix(a.cfg.Main.URL, "https://") && strings.HasPrefix(a.cfg.Main.Token, "node_") {
		a.proxies = appproxy.New(ctx, nil)
	}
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
		req.ProxyReports = a.proxies.Reports()
	}
	if a.cfg.Role == "node1" && req.Running {
		for name, v := range a.mgr.ReadTraffic(a.statsSecret) {
			req.Usage[name] = UsageStat(v)
		}
	}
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
		req.Logs = nil
		desired, err = a.post(ctx, "/api/node/heartbeat", req)
		if err != nil {
			return err
		}
	}
	if a.proxies != nil {
		a.proxies.Apply(desired.Proxies)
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
	data, err := json.Marshal(body)
	if err != nil {
		return DesiredNodeConfig{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(a.cfg.Main.URL, "/")+path, bytes.NewReader(data))
	if err != nil {
		return DesiredNodeConfig{}, err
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
	return desired, nil
}
