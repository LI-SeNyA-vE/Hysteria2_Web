package cluster

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net"
	"slices"
	"strconv"
	"sync"
	"time"

	"gorm.io/gorm"

	"hysteria2-web/internal/db"
	"hysteria2-web/internal/hyconfig"
	"hysteria2-web/internal/hysteria"
	"hysteria2-web/internal/models"
)

var ErrNodeKey = errors.New("invalid node key")

const maxNodeLogLines = 500

// Registry — серверная сторона протокола (работает на main).
type Registry struct {
	services     serviceCache
	Challenges   hysteria.Challenges
	tlsContext   context.Context
	db           *db.DB
	probeMu      sync.Mutex
	probeID      uint64
	probes       map[string]*pendingProbe
	probeSupport map[string]bool
	logsMu       sync.RWMutex
	nodeLogs     map[string][]string // имя ноды → последние строки логов
}

func NewRegistry(d *db.DB) *Registry {
	return &Registry{db: d, probes: make(map[string]*pendingProbe), probeSupport: make(map[string]bool), nodeLogs: make(map[string][]string)}
}

// Register создаёт/обновляет запись Server и возвращает DesiredNodeConfig.
func (r *Registry) Register(req RegisterRequest) (DesiredNodeConfig, error) {
	now := time.Now()
	var s models.Server
	err := r.db.Where("name = ?", req.Name).First(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		s = models.Server{
			SupportsRoutes:   req.SupportsRoutes,
			NodeKeyHash:      req.KeyHash,
			SupportsProfiles: req.SupportsProfiles,
			Name:             req.Name,
			Role:             req.Role,
			PublicIP:         req.PublicIP,
			Hy2Port:          req.Hy2Port,
			Hy2Version:       req.Hy2Version,
			CertSHA256:       req.CertSHA256,
			CascadeTarget:    req.CascadeTarget,
			LastSeenAt:       &now,
		}
		if err := r.db.Transaction(func(tx *gorm.DB) error {
			if req.KeyHash != "" {
				used := tx.Where("digest = ? AND role = ? AND ready = ? AND expires_at > ?", req.KeyHash, req.Role, true, now).Delete(&models.NodeInvite{})
				if used.Error != nil || used.RowsAffected != 1 {
					return ErrNodeKey
				}
			}
			return tx.Create(&s).Error
		}); err != nil {
			return DesiredNodeConfig{}, err
		}
	} else if err != nil {
		return DesiredNodeConfig{}, err
	} else {
		if s.NodeKeyHash != req.KeyHash || (req.KeyHash != "" && s.Role != req.Role) {
			return DesiredNodeConfig{}, ErrNodeKey
		}
		updates := map[string]any{
			"role":              req.Role,
			"supports_routes":   req.SupportsRoutes,
			"supports_profiles": req.SupportsProfiles,
			"public_ip":         req.PublicIP,
			"hy2_port":          req.Hy2Port,
			"hy2_version":       req.Hy2Version,
			"last_seen_at":      &now,
		}
		if s.NodeTLSName == "" {
			updates["cert_sha256"] = req.CertSHA256
		}
		// The installer supplies the initial route only. Main owns subsequent changes.
		r.db.Model(&s).Updates(updates)
	}
	r.services.storeMetrics(s, HeartbeatRequest{}, now)
	log.Printf("cluster: нода «%s» зарегистрирована (роль: %s, ip: %s)", req.Name, req.Role, req.PublicIP)
	return r.buildDesiredConfig(req.Role, req.Name), nil
}

// Heartbeat обновляет lastSeenAt, аккумулирует трафик и возвращает DesiredNodeConfig.
func (r *Registry) Heartbeat(req HeartbeatRequest) (DesiredNodeConfig, error) {
	now := time.Now()
	var s models.Server
	if err := r.db.Where("name = ?", req.Name).First(&s).Error; err != nil || s.NodeKeyHash != req.KeyHash {
		return DesiredNodeConfig{}, ErrNodeKey
	}

	updates := map[string]any{
		"last_seen_at":      &now,
		"hy2_running":       req.Running,
		"shared_proxies":    req.SharedProxies && req.KeyHash != "",
		"proxy_edits":       req.ProxyEdits && req.SharedProxies && req.KeyHash != "",
		"supports_proxies":  req.SupportsProxies && req.KeyHash != "",
		"supports_routes":   req.SupportsRoutes,
		"supports_profiles": req.SupportsProfiles,
	}
	r.recordTLS(s, req, updates)
	if req.CertSHA256 != "" && req.CertSHA256 != s.CertSHA256 {
		updates["cert_sha256"] = req.CertSHA256
	}
	if req.PanelVersion != "" && req.PanelVersion != s.PanelVersion {
		updates["panel_version"] = req.PanelVersion
	}
	if req.Hy2Version != "" && req.Hy2Version != s.Hy2Version {
		updates["hy2_version"] = req.Hy2Version
	}
	if req.Hy2Port > 0 && req.Hy2Port <= 65535 && req.Hy2Port != s.Hy2Port && req.Running {
		updates["hy2_port"] = req.Hy2Port
	}
	wasRunning, lastSeen := s.Hy2Running, s.LastSeenAt
	if err := r.db.Model(&s).Updates(updates).Error; err != nil {
		log.Printf("cluster: server=%d heartbeat write failed: %v", s.ID, err)
	} else {
		if wasRunning != req.Running {
			log.Printf("cluster: server=%d VPN running=%t", s.ID, req.Running)
		}
		if lastSeen != nil && now.Sub(*lastSeen) >= 30*time.Second {
			log.Printf("cluster: server=%d heartbeat gap=%s", s.ID, now.Sub(*lastSeen).Round(time.Second))
		}
	}

	if req.KeyHash != "" && s.Name != "main" {
		r.services.storeMetrics(s, req, now)
	}

	// Сохраняем логи ноды в памяти (обрезаем до maxNodeLogLines)
	if len(req.Logs) > 0 {
		r.logsMu.Lock()
		lines := req.Logs
		if len(lines) > maxNodeLogLines {
			lines = lines[len(lines)-maxNodeLogLines:]
		}
		r.nodeLogs[req.Name] = lines
		r.logsMu.Unlock()
	}

	// Аккумулируем трафик пользователей
	for name, usage := range req.Usage {
		delta := usage.TX + usage.RX
		if delta <= 0 {
			continue
		}
		if err := r.db.AddUsage(name, delta); err != nil {
			log.Printf("cluster: трафик «%s»: %v", name, err)
		}
	}

	desired := r.buildDesiredConfig(s.Role, s.Name)
	desired.PortCheck = r.portProbe(req)
	if s.Role == models.RoleNode1 && req.KeyHash != "" {
		if !req.Running {
			req.RouteReports = nil
		}
		r.services.storeRoutes(s.ID, req.RouteReports, now)
		desired.ServiceRound = r.services.round.Load()
	}
	if req.SupportsProxies && req.KeyHash != "" && s.Name != "main" {
		r.saveReports(s.ID, req.ProxyReports)
		desired.Proxies = r.proxyList(s.ID, req.SharedProxies)
		desired.ServiceRound = r.services.round.Load()
		r.proxyChecks(s, req, &desired)
	}
	return desired, nil
}

// buildDesiredConfig формирует конфиг, который нода должна применить.
// serverName — уникальное имя ноды (hostname), нужно для поиска её CascadeTarget.
func (r *Registry) buildDesiredConfig(role, serverName string) DesiredNodeConfig {
	statsSecret, _ := r.db.GetSetting(models.SettingStatsSecret)
	var srvRecord models.Server
	if err := r.db.Where("name = ?", serverName).First(&srvRecord).Error; err != nil {
		return DesiredNodeConfig{Run: false, Version: configVersion(NodeServerConfig{}, nil, false)}
	}
	config := r.db.HysteriaConfig(srvRecord)

	// Каскадные учётные данные — генерируются один раз и хранятся в Settings.
	cascadeUser, cascadePass := r.ensureCascadeCredentials()

	users := make(map[string]string)
	runNode := true
	var cascadeClient *CascadeClientConfig
	var routes []hyconfig.Route

	switch role {
	case models.RoleNode2:
		// node2 принимает только системного пользователя-каскада
		if cascadeUser != "" {
			users[cascadeUser] = cascadePass
		} else {
			runNode = false
		}

	case models.RoleNode1, models.RoleMainNode1:
		// node1 / main_node1 принимают всех активных пользователей + каскадный клиент
		var activeUsers []models.User
		r.db.AllowedUsers().Find(&activeUsers)
		for _, u := range activeUsers {
			users[u.Name] = u.Password
		}
		cascadeClient = r.buildCascadeClientForNode1(srvRecord.CascadeTarget, cascadeUser, cascadePass)
		// Never let an unavailable pinned exit turn ordinary accounts into direct logins.
		if srvRecord.CascadeTarget != "" && srvRecord.CascadeTarget != "@direct" && cascadeClient == nil {
			clear(users)
		}
		if (role == models.RoleMainNode1 || srvRecord.SupportsProfiles) && models.SupportsACL(srvRecord.Hy2Version) {
			pairs, _ := r.db.ActivePairs(srvRecord.ID)
			if len(pairs) > 0 && srvRecord.CascadeTarget == "@direct" {
				var exit models.Server
				if r.db.Where("role = ?", models.RoleNode2).First(&exit, pairs[0].ExitID).Error == nil {
					cascadeClient = r.buildCascadeClientForNode1(exit.Name, cascadeUser, cascadePass)
					if cascadeClient != nil {
						cascadeClient.DefaultDirect = true
					}
				}
			}
			for _, p := range pairs {
				users[p.DirectID] = p.DirectKey
				if cascadeClient != nil {
					if cascadeClient.ExitID == p.ExitID {
						users[p.CascadeID] = p.CascadeKey
						if cascadeClient.DefaultDirect {
							cascadeClient.Exceptions = append(cascadeClient.Exceptions, p.CascadeID)
						}
					}
					if !cascadeClient.DefaultDirect {
						cascadeClient.Exceptions = append(cascadeClient.Exceptions, p.DirectID)
					}
				}
			}
		}
		// Не запускаем hysteria без юзеров — он отказывается стартовать с пустым userpass
		hasVPN := len(users) > 0
		if srvRecord.CanRoute() {
			var proxyRoutes []uint
			r.db.Model(&models.AppProxy{}).Where("server_id = ? AND enabled = ? AND exit_id > 0", srvRecord.ID, true).
				Where("(expires IS NULL OR expires > ?) AND (\"limit\" = 0 OR used < \"limit\")", time.Now().UTC()).
				Pluck("route_id", &proxyRoutes)
			var all []models.VPNRoute
			if err := r.db.Where("entry_id = ?", srvRecord.ID).Order("id").Find(&all).Error; err != nil {
				log.Printf("routes: %v", err)
			}
			for _, v := range all {
				route := hyconfig.Route{ID: v.ID, Users: make(map[string]string)}
				if v.ExitID != 0 {
					var exit models.Server
					if r.db.Where("role = ?", models.RoleNode2).First(&exit, v.ExitID).Error != nil {
						continue
					}
					route.Client = r.buildCascadeClientForNode1(exit.Name, cascadeUser, cascadePass)
					if route.Client == nil || route.Client.ExitID != v.ExitID {
						continue
					}
				}
				for _, u := range activeUsers {
					if !slices.Contains(v.Excluded, u.ID) {
						id, key := v.Login(u)
						route.Users[id] = key
					}
				}
				if len(route.Users) > 0 {
					hasVPN = true
				}
				if len(route.Users) > 0 || slices.Contains(proxyRoutes, v.ID) {
					routes = append(routes, route)
				}
			}
		}
		if !hasVPN {
			runNode = false
		}

	default:
		var activeUsers []models.User
		r.db.AllowedUsers().Find(&activeUsers)
		for _, u := range activeUsers {
			users[u.Name] = u.Password
		}
		if len(users) == 0 {
			runNode = false
		}
	}

	if role == models.RoleMainNode1 {
		if stopped, _ := r.db.GetSetting(models.SettingHy2ManualStop); stopped == "1" {
			runNode = false
		}
	}

	serverCfg := NodeServerConfig{Routes: routes,
		Port:          config.Port,
		ObfsPassword:  config.ObfsPassword,
		MasqueradeURL: config.MasqueradeURL,
		StatsSecret:   statsSecret,
		Users:         users,
		BandwidthUp:   config.BandwidthUp,
		BandwidthDown: config.BandwidthDown,
	}

	if config.Transport != (hyconfig.Transport{}) {
		serverCfg.Transport = &config.Transport
	}

	desiredVer, _ := r.db.GetSetting(models.SettingDesiredNodeVersion)

	desired := DesiredNodeConfig{
		TLSDomain:           r.NodeDomain(srvRecord),
		ServerConfig:        serverCfg,
		CascadeClient:       cascadeClient,
		Run:                 runNode,
		DesiredPanelVersion: desiredVer,
	}
	desired.Version = configVersion(serverCfg, cascadeClient, runNode)
	return desired
}

// buildCascadeClientForNode1 возвращает CascadeClientConfig для node1→node2.
// cascadeTarget — имя node2, пустая строка для автовыбора или @direct для прямого выхода.
func (r *Registry) buildCascadeClientForNode1(cascadeTarget, cascadeUser, cascadePass string) *CascadeClientConfig {
	if cascadeTarget == "@direct" {
		return nil
	}
	var node2 models.Server
	var err error
	if cascadeTarget != "" {
		err = r.db.Where("name = ? AND role = ?", cascadeTarget, models.RoleNode2).First(&node2).Error
	} else {
		err = r.db.Where("role = ?", models.RoleNode2).First(&node2).Error
	}
	if err != nil {
		return nil // node2 не найдена
	}
	if node2.CertSHA256 == "" || node2.PublicIP == "" {
		return nil // ещё нет сертификата
	}
	config := r.db.HysteriaConfig(node2)
	return &CascadeClientConfig{ExitID: node2.ID,
		ServerAddr:   net.JoinHostPort(node2.PublicIP, strconv.Itoa(config.Port)),
		UserName:     cascadeUser,
		Password:     cascadePass,
		ObfsPassword: config.ObfsPassword,
		PinSHA256:    node2.CertSHA256,
		SNI:          config.SNI,
	}
}

// ensureCascadeCredentials возвращает cascade_user/cascade_password, генерируя их при первом вызове.
func (r *Registry) ensureCascadeCredentials() (user, pass string) {
	user, _ = r.db.GetSetting(models.SettingCascadeUser)
	pass, _ = r.db.GetSetting(models.SettingCascadePassword)
	if user != "" {
		return
	}
	user = "cascade-" + randomHex(6)
	pass = randomHex(24)
	_ = r.db.SetSetting(models.SettingCascadeUser, user)
	_ = r.db.SetSetting(models.SettingCascadePassword, pass)
	return
}

// BuildDesiredConfig публичная обёртка над buildDesiredConfig — используется main_node1.
func (r *Registry) BuildDesiredConfig(role, serverName string) DesiredNodeConfig {
	return r.buildDesiredConfig(role, serverName)
}

// GetNodeLogs возвращает последние логи ноды по её имени.
func (r *Registry) GetNodeLogs(name string) []string {
	r.logsMu.RLock()
	defer r.logsMu.RUnlock()
	src := r.nodeLogs[name]
	if len(src) == 0 {
		return []string{}
	}
	out := make([]string, len(src))
	copy(out, src)
	return out
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// configVersion вычисляет детерминированный хэш конфига — меняется только при изменении контента.
func configVersion(cfg NodeServerConfig, cascade *CascadeClientConfig, run bool) int64 {
	// JSON preserves field boundaries and serializes the user map in key order.
	data, _ := json.Marshal(struct {
		Server  NodeServerConfig
		Cascade *CascadeClientConfig
		Run     bool
	}{cfg, cascade, run})
	h := sha256.Sum256(data)
	return int64(binary.LittleEndian.Uint64(h[:8]))
}
