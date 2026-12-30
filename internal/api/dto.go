package api

import (
	"encoding/json"
	"time"

	"hysteria2-web/internal/appproxy"
	"hysteria2-web/internal/hysteria"
	"hysteria2-web/internal/models"
	"hysteria2-web/internal/version"
)

// GiB — делитель для конвертации байтов в гигабайты, показываемые фронтом.
const GiB = 1 << 30

// serverDTO зеркалит frontend/src/types Server (camelCase JSON).
type serverDTO struct {
	MainRTTMillis int                     `json:"mainRttMs,omitempty"`
	RouteTraffic  *hysteria.TrafficSample `json:"routeTraffic,omitempty"`
	ExitTraffic   *hysteria.ExitTraffic   `json:"exitTraffic,omitempty"`

	RouteChecks      []routeCheckDTO `json:"routeChecks,omitempty"`
	ProxyEdits       bool            `json:"proxyEdits"`
	ConnectionStatus string          `json:"connectionStatus"`
	SharedProxies    bool            `json:"sharedProxies"`
	SupportsProxies  bool            `json:"supportsProxies"`
	SupportsRoutes   bool            `json:"supportsRoutes"`
	SupportsProfiles bool            `json:"supportsProfiles"`
	CascadeTarget    string          `json:"cascadeTarget"`
	ExitReady        bool            `json:"exitReady"`
	ID               uint            `json:"id"`
	Role             string          `json:"role"`
	Name             string          `json:"name"`
	DisplayName      string          `json:"displayName"`
	PublicIP         string          `json:"publicIp"`
	PanelURL         string          `json:"panelUrl"`
	Hy2Port          int             `json:"hy2Port"`
	Hy2Version       string          `json:"hy2Version"`
	Hy2Running       bool            `json:"hy2Running"`
	PanelVersion     string          `json:"panelVersion"`
	CreatedAt        string          `json:"createdAt"`
	LastSeenAt       *string         `json:"lastSeenAt"`
}

type routeCheckDTO struct {
	RouteID     uint                     `json:"routeId"`
	ExitID      uint                     `json:"exitId"`
	TunnelState string                   `json:"tunnelState,omitempty"`
	Services    *appproxy.ServiceResults `json:"services,omitempty"`
}

// Main timestamps heartbeats and evaluates their age on the same clock.
func connectionStatus(s models.Server, now time.Time) string {
	if s.Role == models.RoleMain || s.Role == models.RoleMainNode1 {
		return "online"
	}
	if s.LastSeenAt == nil || now.Sub(*s.LastSeenAt) >= time.Minute {
		return "offline"
	}
	if now.Sub(*s.LastSeenAt) >= 30*time.Second {
		return "delayed"
	}
	return "online"
}

func toServerDTO(s models.Server) serverDTO {
	if s.Role == models.RoleMain || s.Role == models.RoleMainNode1 {
		s.PanelVersion = version.Version
	}
	var lastSeen *string
	if s.LastSeenAt != nil {
		t := s.LastSeenAt.Format(time.RFC3339)
		lastSeen = &t
	}
	return serverDTO{
		ProxyEdits:       s.Name == "main" || s.ProxyEdits,
		ConnectionStatus: connectionStatus(s, time.Now()),
		SharedProxies:    s.Name == "main" || s.SharedProxies,
		SupportsProxies:  s.Name == "main" || s.SupportsProxies,
		SupportsRoutes:   s.CanRoute(),
		SupportsProfiles: (s.Role == models.RoleMainNode1 || s.SupportsProfiles) && models.SupportsACL(s.Hy2Version),
		CascadeTarget:    s.CascadeTarget,
		ExitReady:        s.Role == models.RoleNode2 && s.CertSHA256 != "" && s.PublicIP != "",
		ID:               s.ID,
		Role:             s.Role,
		Name:             s.Name,
		DisplayName:      s.DisplayName,
		PublicIP:         s.PublicIP,
		PanelURL:         s.PanelURL,
		Hy2Port:          s.Hy2Port,
		Hy2Version:       s.Hy2Version,
		Hy2Running:       s.Hy2Running,
		PanelVersion:     s.PanelVersion,
		CreatedAt:        s.CreatedAt.Format(time.RFC3339),
		LastSeenAt:       lastSeen,
	}
}

// userDTO зеркалит frontend/src/types User.
type userDTO struct {
	ID             uint    `json:"id"`
	Name           string  `json:"name"`
	UUID           string  `json:"uuid"`
	Password       string  `json:"password"`
	TrafficLimitGb float64 `json:"trafficLimitGb"`
	TrafficUsedGb  float64 `json:"trafficUsedGb"`
	ExpireAt       *string `json:"expireAt"`
	IsActive       bool    `json:"isActive"`
	ServerID       uint    `json:"serverId"`
	CreatedAt      string  `json:"createdAt"`
}

func toUserDTO(u models.User) userDTO {
	var expireAt *string
	if u.ExpireAt != nil {
		s := u.ExpireAt.Format(time.RFC3339)
		expireAt = &s
	}
	return userDTO{
		ID:             u.ID,
		Name:           u.Name,
		UUID:           u.UUID,
		Password:       u.Password,
		TrafficLimitGb: float64(u.TrafficLimitBytes) / GiB,
		TrafficUsedGb:  float64(u.TrafficUsedBytes) / GiB,
		ExpireAt:       expireAt,
		IsActive:       u.IsActive,
		ServerID:       u.ServerID,
		CreatedAt:      u.CreatedAt.Format(time.RFC3339),
	}
}

// createUserRequest зеркалит CreateUserRequest.
type createUserRequest struct {
	Name           string  `json:"name"`
	TrafficLimitGb float64 `json:"trafficLimitGb"`
	ExpireDays     *int    `json:"expireDays"`
	ServerID       uint    `json:"serverId"`
}

// updateUserRequest — частичное обновление (Partial<User>). Только не-nil поля применяются.
type updateUserRequest struct {
	Name           *string         `json:"name"`
	TrafficLimitGb *float64        `json:"trafficLimitGb"`
	IsActive       *bool           `json:"isActive"`
	ExpireAt       json.RawMessage `json:"expireAt"`
}

// subscriptionDTO зеркалит Subscription.
type subscriptionDTO struct {
	ID             uint    `json:"id"`
	UserID         uint    `json:"userId"`
	UserName       string  `json:"userName"`
	Token          string  `json:"token"`
	URL            string  `json:"url"`
	Name           string  `json:"name"`
	LastAccessedAt *string `json:"lastAccessedAt"`
	CreatedAt      string  `json:"createdAt"`
}

func toSubscriptionDTO(s models.Subscription, userName, origin string) subscriptionDTO {
	var last *string
	if s.LastAccessedAt != nil {
		v := s.LastAccessedAt.Format(time.RFC3339)
		last = &v
	}
	var link string
	if origin != "" {
		link = origin + "/sub/" + s.Token
	}
	return subscriptionDTO{
		ID:             s.ID,
		UserID:         s.UserID,
		UserName:       userName,
		Token:          s.Token,
		URL:            link,
		Name:           s.Name,
		LastAccessedAt: last,
		CreatedAt:      s.CreatedAt.Format(time.RFC3339),
	}
}

type createSubscriptionRequest struct {
	UserID uint   `json:"userId"`
	Name   string `json:"name"`
}

// hysteriaStatusDTO зеркалит HysteriaStatus.
type hysteriaStatusDTO struct {
	Installed bool   `json:"installed"`
	Running   bool   `json:"running"`
	Version   string `json:"version"`
	Port      int    `json:"port"`
}

// dashboardStatsDTO зеркалит DashboardStats.
type dashboardStatsDTO struct {
	TotalUsers     int               `json:"totalUsers"`
	ActiveUsers    int               `json:"activeUsers"`
	TotalTrafficGb float64           `json:"totalTrafficGb"`
	Uptime         string            `json:"uptime"`
	Hysteria       hysteriaStatusDTO `json:"hysteria"`
}
