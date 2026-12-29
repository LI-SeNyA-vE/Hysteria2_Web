package models

import "time"

// AppProxy is independent of VPN users and their credentials.
type AppProxy struct {
	AutoFirewall bool       `json:"autoFirewall" gorm:"default:false"`
	Firewall     string     `json:"firewall,omitempty"`
	Checked      *time.Time `json:"checked,omitempty"`
	Reachable    bool       `json:"reachable"`

	RouteID     uint       `json:"routeId"`
	ExitID      uint       `json:"exitId"`
	ID          uint       `json:"id" gorm:"primaryKey"`
	ServerID    uint       `json:"serverId" gorm:"index:proxy_endpoint"`
	Port        int        `json:"port" gorm:"index:proxy_endpoint"`
	Name        string     `json:"name"`
	Kind        string     `json:"kind"`
	Login       string     `json:"login"`
	Secret      string     `json:"secret,omitempty"`
	Enabled     bool       `json:"enabled"`
	Expires     *time.Time `json:"expires,omitempty"`
	Limit       int64      `json:"limit"`
	Used        int64      `json:"used"`
	State       string     `json:"state"`
	Alternative int        `json:"alternative,omitempty"`
	Reported    *time.Time `json:"reported,omitempty"`
}

func (p AppProxy) StopReason(now time.Time) string {
	switch {
	case !p.Enabled:
		return "disabled"
	case p.Expires != nil && !now.Before(*p.Expires):
		return "expired"
	case p.Limit > 0 && p.Used >= p.Limit:
		return "limit"
	}
	return ""
}
