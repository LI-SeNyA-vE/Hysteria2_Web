// Package cluster реализует протокол между главной панелью и нодами.
// Ноды POST-ят heartbeats на main и получают DesiredNodeConfig в ответ (pull-модель).
package cluster

import (
	"hysteria2-web/internal/appproxy"
	"hysteria2-web/internal/hyconfig"
	"hysteria2-web/internal/hysteria"
	"hysteria2-web/internal/models"
)

// RegisterRequest — нода регистрируется на main при старте.
type RegisterRequest struct {
	SupportsRoutes   bool   `json:"supportsRoutes,omitempty"`
	SupportsProfiles bool   `json:"supportsProfiles,omitempty"`
	KeyHash          string `json:"-"`
	Role             string `json:"role"`
	Name             string `json:"name"`
	PublicIP         string `json:"publicIp"`
	Hy2Port          int    `json:"hy2Port"`
	Hy2Version       string `json:"hy2Version"`
	CertSHA256       string `json:"certSha256"`
	// CascadeTarget — имя node2, через которую этот node1 выходит в интернет.
	// Пусто = первая доступная node2, @direct = прямой выход.
	CascadeTarget string `json:"cascadeTarget,omitempty"`
}

// UsageStat — байты трафика одного пользователя за период (дельта).
type UsageStat struct {
	TX int64 `json:"tx"`
	RX int64 `json:"rx"`
}

// HeartbeatRequest — нода шлёт каждые 10 секунд.
type HeartbeatRequest struct {
	MainRTTMillis int                     `json:"mainRttMs,omitempty"`
	Traffic       *hysteria.TrafficSample `json:"traffic,omitempty"`
	ExitTraffic   *hysteria.ExitTraffic   `json:"exitTraffic,omitempty"`

	ProxyEdits        bool                   `json:"proxyEdits,omitempty"`
	Remote            string                 `json:"-"`
	SupportsChecks    bool                   `json:"supportsChecks,omitempty"`
	MainResults       []ProxyCheck           `json:"mainResults,omitempty"`
	SharedProxies     bool                   `json:"sharedProxies,omitempty"`
	SupportsProxies   bool                   `json:"supportsProxies,omitempty"`
	ProxyReports      []appproxy.Report      `json:"proxyReports,omitempty"`
	RouteReports      []appproxy.RouteReport `json:"routeReports,omitempty"`
	TLS               *hysteria.ACMEStatus   `json:"tls,omitempty"`
	SupportsRoutes    bool                   `json:"supportsRoutes,omitempty"`
	SupportsProfiles  bool                   `json:"supportsProfiles,omitempty"`
	KeyHash           string                 `json:"-"`
	SupportsPortCheck bool                   `json:"supportsPortCheck,omitempty"`
	PortResult        *PortProbe             `json:"portResult,omitempty"`
	Name              string                 `json:"name"`
	Running           bool                   `json:"running"`
	CertSHA256        string                 `json:"certSha256"`
	Usage             map[string]UsageStat   `json:"usage"`
	Logs              []string               `json:"logs,omitempty"`         // последние строки из logbuf hysteria2
	PanelVersion      string                 `json:"panelVersion,omitempty"` // текущая версия панели на ноде
	Hy2Version        string                 `json:"hy2Version,omitempty"`
	Hy2Port           int                    `json:"hy2Port,omitempty"`
}

// NodeServerConfig — параметры, которые main передаёт ноде для генерации server.yaml.
type NodeServerConfig struct {
	Routes        []hyconfig.Route    `json:"routes,omitempty"`
	Transport     *hyconfig.Transport `json:"transport,omitempty"`
	Port          int                 `json:"port,omitempty"`
	ObfsPassword  string              `json:"obfsPassword"`
	MasqueradeURL string              `json:"masqueradeUrl"`
	StatsSecret   string              `json:"statsSecret"`
	Users         map[string]string   `json:"users"` // имя → пароль
	BandwidthUp   string              `json:"bandwidthUp,omitempty"`
	BandwidthDown string              `json:"bandwidthDown,omitempty"`
}

// CascadeClientConfig — параметры для client.yaml на node1 (каскад на node2).
type CascadeClientConfig = hyconfig.CascadeClientConfig

// DesiredNodeConfig — желаемое состояние ноды; main отвечает им на register/heartbeat.
// Version меняется только при изменении контента — нода применяет только при version != lastApplied.
type DesiredNodeConfig struct {
	ServiceRound        int64                `json:"serviceRound,omitempty"`
	MainChecks          []ProxyCheck         `json:"mainChecks,omitempty"`
	Proxies             []models.AppProxy    `json:"proxies,omitempty"`
	TLSDomain           string               `json:"tlsDomain,omitempty"`
	PortCheck           *PortProbe           `json:"portCheck,omitempty"`
	Version             int64                `json:"version"`
	ServerConfig        NodeServerConfig     `json:"serverConfig"`
	CascadeClient       *CascadeClientConfig `json:"cascadeClient,omitempty"`
	Run                 bool                 `json:"run"`
	DesiredPanelVersion string               `json:"desiredPanelVersion,omitempty"` // если задана — нода должна обновиться
}
