package db

import (
	"strconv"

	"hysteria2-web/internal/hyconfig"
	"hysteria2-web/internal/models"
)

// HysteriaConfig holds the effective settings for one server.
type HysteriaConfig struct {
	Transport     hyconfig.Transport `json:"transport"`
	Port          int                `json:"port"`
	ObfsPassword  string             `json:"obfsPassword"`
	MasqueradeURL string             `json:"masqueradeUrl"`
	CertSHA256    string             `json:"certSha256"`
	BandwidthUp   string             `json:"bandwidthUp"`
	BandwidthDown string             `json:"bandwidthDown"`
	SNI           string             `json:"sni"`
}

// HysteriaConfig resolves old defaults until a server gets its own settings.
func (d *DB) HysteriaConfig(server models.Server) HysteriaConfig {
	c := HysteriaConfig{
		Transport: server.Transport, Port: server.Hy2Port, ObfsPassword: server.ObfsPassword, MasqueradeURL: server.MasqueradeURL,
		CertSHA256: server.CertSHA256, BandwidthUp: server.BandwidthUp,
		BandwidthDown: server.BandwidthDown, SNI: server.SNI,
	}
	if server.ConfigPort != 0 {
		c.Port = server.ConfigPort
		return c
	}
	if server.Role == models.RoleMainNode1 || server.Role == models.RoleMain {
		value, _ := d.GetSetting(models.SettingHy2Port)
		if port, err := strconv.Atoi(value); err == nil && port > 0 && port <= 65535 {
			c.Port = port
		}
		c.SNI, _ = d.GetSetting(models.SettingSNI)
	}
	c.ObfsPassword, _ = d.GetSetting(models.SettingObfsPassword)
	if c.MasqueradeURL == "" {
		c.MasqueradeURL, _ = d.GetSettingOrDefault(models.SettingMasqueradeURL, "https://news.ycombinator.com/")
	}
	if c.BandwidthUp == "" {
		c.BandwidthUp, _ = d.GetSetting(models.SettingBandwidthUp)
	}
	if c.BandwidthDown == "" {
		c.BandwidthDown, _ = d.GetSetting(models.SettingBandwidthDown)
	}
	return c
}
