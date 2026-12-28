package hysteria

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"

	"gopkg.in/yaml.v3"

	"hysteria2-web/internal/hyconfig"
	"hysteria2-web/internal/models"
)

// outboundCfg задаёт исходящий socks5-прокси (для каскада node1→node2).
type outboundCfg struct {
	routes        []localRoute
	DefaultDirect bool
	ExitID        uint
	Exceptions    []string
	Addr          string // 127.0.0.1:1080
}

// buildClientYAML записывает client.yaml для подключения к node2 (каскад).
func (m *Manager) buildClientYAML(cc NodeCascadeClient) error {
	return writeClient(cc, m.socksAddr, m.clientYAMLPath())
}
func writeClient(cc NodeCascadeClient, addr, file string) error {
	cfg := clientYAML{
		Server: cc.ServerAddr,
		Auth:   cc.UserName + ":" + cc.Password, // hysteria2 client: "user:pass" строка
		Obfs: &obfsYAML{
			Type:       "salamander",
			Salamander: salamaYAML{Password: cc.ObfsPassword},
		},
		TLS: clientTLSYAML{
			PinSHA256: cc.PinSHA256, SNI: cc.SNI,
			Insecure: true,
		},
		Socks5: socks5ListenYAML{Listen: addr},
	}
	if cc.ObfsPassword == "" {
		cfg.Obfs = nil
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(file, data, 0o600)
}

// ── client.yaml структуры ───────────────────────────────────────────────────

type clientYAML struct {
	Server string           `yaml:"server"`
	Auth   string           `yaml:"auth"` // "user:password"
	Obfs   *obfsYAML        `yaml:"obfs,omitempty"`
	TLS    clientTLSYAML    `yaml:"tls"`
	Socks5 socks5ListenYAML `yaml:"socks5"`
}

type clientTLSYAML struct {
	SNI       string `yaml:"sni,omitempty"`
	PinSHA256 string `yaml:"pinSHA256"`
	Insecure  bool   `yaml:"insecure"`
}

type socks5ListenYAML struct {
	Listen string `yaml:"listen"`
}

// buildServerYAMLFromConfig генерирует server.yaml из переданных параметров (без DB).
func (m *Manager) buildServerYAMLFromConfig(transport *hyconfig.Transport, port int, users map[string]string, obfsPassword, masqURL, statsSecret, bwUp, bwDown string, outbound *outboundCfg) error {
	if port == 0 {
		port = m.port
	}
	cfg := buildCfg(port,
		m.tlsCertPath(),
		m.tlsKeyPath(),
		obfsPassword, masqURL, statsSecret, bwUp, bwDown, users, outbound)
	cfg.TrafficStats.Listen = m.statsAddr
	cfg.setTransport(transport)
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(m.serverYAMLPath(), data, 0o600)
}

// buildServerYAML загружает активных пользователей и настройки из БД,
// генерирует server.yaml в dataDir. outbound != nil только для node1 (каскад).
// Если outbound == nil, используется m.currentCascade (сохранённый после ApplyNodeConfig).
func (m *Manager) buildServerYAML(outbound *outboundCfg) error {
	if outbound == nil {
		m.mu.Lock()
		outbound = m.currentCascade
		m.mu.Unlock()
	}
	// A cold start or manual reload may precede the first route sync.
	var main models.Server
	if err := m.db.Where("name = ?", "main").Limit(1).Find(&main).Error; err != nil {
		return err
	}
	if outbound == nil || outbound.Addr == "" {
		if main.CascadeTarget != "" && main.CascadeTarget != "@direct" {
			return fmt.Errorf("ожидается готовность выбранного Узла 2")
		}
	}
	// Загружаем активных пользователей
	var users []models.User
	_ = m.db.Where("is_active = ?", true).Find(&users).Error
	userMap := make(map[string]string, len(users))
	for _, u := range users {
		userMap[u.Name] = u.Password
	}

	if main.ID != 0 && models.SupportsACL(main.Hy2Version) {
		pairs, err := m.db.ActivePairs(main.ID)
		if err != nil {
			return err
		}
		if outbound != nil {
			copy := *outbound
			copy.Exceptions = nil
			if len(copy.routes) > 0 {
				var routes []models.VPNRoute
				if err := m.db.Where("entry_id = ?", main.ID).Find(&routes).Error; err != nil {
					return err
				}
				valid := map[string]string{}
				for _, v := range routes {
					for _, u := range users {
						if !slices.Contains(v.Excluded, u.ID) {
							id, key := v.Login(u)
							valid[id] = key
						}
					}
				}
				copy.filterActive(valid)
			}
			outbound = &copy
		}
		for _, p := range pairs {
			userMap[p.DirectID] = p.DirectKey
			if outbound == nil {
				continue
			}
			if !outbound.DefaultDirect {
				outbound.Exceptions = append(outbound.Exceptions, p.DirectID)
			}
			if p.ExitID == outbound.ExitID {
				userMap[p.CascadeID] = p.CascadeKey
				if outbound.DefaultDirect {
					outbound.Exceptions = append(outbound.Exceptions, p.CascadeID)
				}
			}
		}
	}
	c := m.GetConfig()
	secret, _ := m.db.GetSetting(models.SettingStatsSecret)
	cfg := buildCfg(c.Port, m.tlsCertPath(), m.tlsKeyPath(),
		c.ObfsPassword, c.MasqueradeURL, secret, c.BandwidthUp, c.BandwidthDown, userMap, outbound)
	cfg.TrafficStats.Listen = m.statsAddr
	cfg.setTransport(&c.Transport)

	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(m.serverYAMLPath(), data, 0o600)
}

// ── YAML-структуры конфига hysteria2 server ─────────────────────────────────

type serverYAML struct {
	hyconfig.Transport `yaml:",inline"`
	Listen             string         `yaml:"listen"`
	TLS                tlsYAML        `yaml:"tls"`
	Obfs               *obfsYAML      `yaml:"obfs,omitempty"`
	Auth               authYAML       `yaml:"auth"`
	Bandwidth          *bandwidthYAML `yaml:"bandwidth,omitempty"`
	Masquerade         *masqYAML      `yaml:"masquerade,omitempty"`
	TrafficStats       statsYAML      `yaml:"trafficStats"`
	Outbounds          []outboundYAML `yaml:"outbounds,omitempty"`
	ACL                *aclYAML       `yaml:"acl,omitempty"`
}

type bandwidthYAML struct {
	DisableLossCompensation bool   `yaml:"disableLossCompensation,omitempty"`
	Up                      string `yaml:"up,omitempty"`
	Down                    string `yaml:"down,omitempty"`
}

type tlsYAML struct {
	Cert string `yaml:"cert"`
	Key  string `yaml:"key"`
}

type obfsYAML struct {
	Type       string     `yaml:"type"`
	Salamander salamaYAML `yaml:"salamander"`
}

type salamaYAML struct {
	Password string `yaml:"password"`
}

type authYAML struct {
	Type     string            `yaml:"type"`
	UserPass map[string]string `yaml:"userpass"`
}

type masqYAML struct {
	Type  string    `yaml:"type"`
	Proxy masqProxy `yaml:"proxy"`
}

type masqProxy struct {
	URL         string `yaml:"url"`
	RewriteHost bool   `yaml:"rewriteHost"`
}

type statsYAML struct {
	Listen string `yaml:"listen"`
	Secret string `yaml:"secret"`
}

type outboundYAML struct {
	Name   string      `yaml:"name"`
	Type   string      `yaml:"type"`
	Socks5 *socks5YAML `yaml:"socks5,omitempty"`
}

type socks5YAML struct {
	Addr string `yaml:"addr"`
}

type aclYAML struct {
	Inline []string  `yaml:"inline,omitempty"`
	Rules  []aclRule `yaml:"rules,omitempty"`
}
type aclRule struct {
	Outbound string `yaml:"outbound"`
	Match    string `yaml:"match,omitempty"`
}

func (c *serverYAML) setTransport(t *hyconfig.Transport) {
	if t == nil {
		return
	}
	c.Transport = *t
	if t.DisableLossCompensation {
		if c.Bandwidth == nil {
			c.Bandwidth = &bandwidthYAML{}
		}
		c.Bandwidth.DisableLossCompensation = true
	}
}

func buildCfg(port int, certPath, keyPath, obfs, masqURL, statsSecret, bwUp, bwDown string,
	users map[string]string, out *outboundCfg) serverYAML {

	cfg := serverYAML{
		Listen: fmt.Sprintf(":%d", port),
		TLS:    tlsYAML{Cert: certPath, Key: keyPath},
		Auth: authYAML{
			Type:     "userpass",
			UserPass: users,
		},
		TrafficStats: statsYAML{
			Listen: "127.0.0.1:9999",
			Secret: statsSecret,
		},
	}

	if masqURL != "" {
		cfg.Masquerade = &masqYAML{Type: "proxy", Proxy: masqProxy{URL: masqURL, RewriteHost: true}}
	}
	if obfs != "" {
		cfg.Obfs = &obfsYAML{
			Type:       "salamander",
			Salamander: salamaYAML{Password: obfs},
		}
	}
	if bwUp != "" || bwDown != "" {
		cfg.Bandwidth = &bandwidthYAML{Up: bwUp, Down: bwDown}
	}

	if out != nil && out.Addr != "" {
		cfg.Outbounds = []outboundYAML{{
			Name:   "cascade",
			Type:   "socks5",
			Socks5: &socks5YAML{Addr: out.Addr},
		}}
		// без ACL hysteria2 игнорирует кастомные outbound и идёт direct
		cfg.ACL = &aclYAML{Inline: []string{"cascade(all)"}}
		if len(out.Exceptions) > 0 || out.DefaultDirect {
			normal, alternate := "cascade", "direct"
			if out.DefaultDirect {
				normal, alternate = alternate, normal
			}
			cfg.ACL = &aclYAML{}
			if len(out.Exceptions) > 0 {
				ids, _ := json.Marshal(out.Exceptions)
				cfg.ACL.Rules = append(cfg.ACL.Rules, aclRule{Outbound: alternate, Match: "auth.id in " + string(ids)})
			}
			cfg.ACL.Rules = append(cfg.ACL.Rules, aclRule{Outbound: normal})
		}
	}

	if out != nil {
		cfg.addRoutes(out)
	}
	return cfg
}
