package api

import (
	"crypto/rand"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/9seconds/mtg/v2/mtglib"
	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"hysteria2-web/internal/appproxy"
	"hysteria2-web/internal/hysteria"
	"hysteria2-web/internal/models"
)

type proxyView struct {
	models.AppProxy
	Host     string                   `json:"host"`
	Services *appproxy.ServiceResults `json:"services,omitempty"`
}

func (s *Server) proxyHost(node models.Server, kind string) string {
	if kind == "https" {
		if node.Name != "main" || s.manager == nil || !s.manager.HasExternalTLS() {
			return ""
		}
		origin, _ := url.Parse(s.profileOrigin())
		candidates := []string{s.manager.ACMEStatus().Domain, s.db.HysteriaConfig(node).SNI, node.PublicIP}
		if origin != nil {
			candidates = append(candidates, origin.Hostname())
		}
		for _, host := range candidates {
			if hysteria.ValidDomain(host) && s.manager.VerifyTLSIdentity(host) == nil {
				return host
			}
		}
		return ""
	}
	if net.ParseIP(node.PublicIP) == nil && !hysteria.ValidDomain(node.PublicIP) {
		return ""
	}
	return node.PublicIP
}

func (s *Server) listProxies(w http.ResponseWriter, r *http.Request) {
	var rows []models.AppProxy
	var nodes []models.Server
	if s.db.Omit("Secret", "Login").Order("id DESC").Find(&rows).Error != nil || s.db.Find(&nodes).Error != nil {
		writeErr(w, 500, "Не удалось загрузить прокси")
		return
	}
	servers := map[uint]models.Server{}
	for _, n := range nodes {
		servers[n.ID] = n
	}
	result := make([]proxyView, 0, len(rows))
	httpsHosts := map[uint]string{}
	now := time.Now()
	for _, p := range rows {
		node := servers[p.ServerID]
		host, cached := httpsHosts[p.ServerID]
		if p.Kind != "https" || !cached {
			host = s.proxyHost(node, p.Kind)
			if p.Kind == "https" {
				httpsHosts[p.ServerID] = host
			}
		}
		switch {
		case p.StopReason(now) != "":
			p.State = p.StopReason(now)
		case host == "":
			p.State = "address"
		case p.Reported == nil:
			p.State = "pending"
		case now.Sub(*p.Reported) > 90*time.Second:
			p.State = "offline"
		}
		if p.State != "busy" && p.State != "running" {
			p.Detail = ""
		}
		view := proxyView{AppProxy: p, Host: host}
		if s.registry != nil && p.State == "running" {
			view.Services = s.registry.ProxyServices(p, now)
		}
		result = append(result, view)
	}
	writeJSON(w, 200, result)
}

func (s *Server) createProxy(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AutoFirewall              *bool
		Name, Kind                string
		ServerID, RouteID, ExitID uint
		Port, Days, LimitGB       int
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil || in.ServerID == 0 || (in.Port != 0 && in.Port < 1024) || in.Port > 65535 || in.Days < 0 || in.Days > 3650 || in.LimitGB < 0 || in.LimitGB > 1000000 || strings.TrimSpace(in.Name) == "" || len([]rune(in.Name)) > 80 {
		writeErr(w, 400, "Проверьте название, порт, срок и лимит")
		return
	}
	s.db.ProxyMu.Lock()
	defer s.db.ProxyMu.Unlock()
	var node models.Server
	if s.db.First(&node, in.ServerID).Error != nil {
		writeErr(w, 404, "Сервер не найден")
		return
	}
	if node.Name != "main" && (!node.SupportsProxies || node.NodeKeyHash == "") {
		writeErr(w, 409, "Обновите агент ноды и проверьте подключение к Main по HTTPS с индивидуальным ключом")
		return
	}
	if !s.validProxyRoute(node, in.RouteID, in.ExitID) {
		writeErr(w, 409, "Проверьте вход, выход и версию агента выбранного маршрута")
		return
	}
	if s.proxyHost(node, in.Kind) == "" {
		writeErr(w, 409, "Проверьте адрес сервера. Для HTTPS нужен Main с доверенным сертификатом на домен")
		return
	}
	p := models.AppProxy{RouteID: in.RouteID, ExitID: in.ExitID, AutoFirewall: in.AutoFirewall == nil || *in.AutoFirewall, Name: strings.TrimSpace(in.Name), ServerID: node.ID, Port: in.Port, Kind: in.Kind, Enabled: true, State: "pending", Limit: int64(in.LimitGB) << 30}
	switch p.Kind {
	case "mtproto":
		domain := "telegram.org"
		if origin, err := url.Parse(s.profileOrigin()); err == nil && hysteria.ValidDomain(origin.Hostname()) {
			domain = origin.Hostname()
		}
		p.Secret = mtglib.GenerateSecret(domain).Hex()
	case "socks5", "http", "https":
		p.Login = "px" + rand.Text()[:10]
		p.Secret = rand.Text()
	default:
		writeErr(w, 400, "Неизвестный тип прокси")
		return
	}
	if in.Days > 0 {
		expiry := time.Now().UTC().AddDate(0, 0, in.Days)
		p.Expires = &expiry
	}
	if !s.assignPort(w, node, &p, in.AutoFirewall) {
		return
	}
	if s.db.Session(&gorm.Session{Logger: logger.Discard}).Create(&p).Error != nil {
		writeErr(w, 409, "Не удалось создать прокси. Проверьте порт")
		return
	}
	writeJSON(w, 201, map[string]uint{"id": p.ID})
}

func (s *Server) validProxyRoute(node models.Server, routeID, exitID uint) bool {
	if routeID == 0 {
		return exitID == 0
	}
	var route models.VPNRoute
	if !node.CanRoute() || node.Name != "main" && !node.SharedProxies ||
		s.db.First(&route, routeID).Error != nil || route.EntryID != node.ID || route.ExitID != exitID {
		return false
	}
	var exit models.Server
	return exitID == 0 || s.db.First(&exit, exitID).Error == nil && toServerDTO(exit).ExitReady
}

// Edit one access without changing its address, credentials or traffic counters.
func (s *Server) editProxy(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name                      string
		RouteID, ExitID, Revision *uint
		LimitGB                   *int
		Expires                   json.RawMessage
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	var expiry *time.Time
	if dec.Decode(&in) != nil || in.Revision == nil || in.RouteID == nil || in.ExitID == nil ||
		in.LimitGB == nil || *in.LimitGB < 0 || *in.LimitGB > 1000000 ||
		strings.TrimSpace(in.Name) == "" || len([]rune(in.Name)) > 80 ||
		json.Unmarshal(in.Expires, &expiry) != nil || expiry != nil && (expiry.Year() < 1 || expiry.Year() > 9999) {
		writeErr(w, 400, "Проверьте название, маршрут, лимит и срок действия")
		return
	}
	s.db.ProxyMu.Lock()
	defer s.db.ProxyMu.Unlock()
	p, ok := s.findProxy(w, r)
	if !ok {
		return
	}
	if p.Revision != *in.Revision {
		writeErr(w, 409, "Доступ уже изменён. Откройте настройки заново")
		return
	}
	var node models.Server
	if s.db.First(&node, p.ServerID).Error != nil || node.Name != "main" && (!node.ProxyEdits || node.NodeKeyHash == "") {
		writeErr(w, 409, "Для редактирования обновите агент сервера")
		return
	}
	if !s.validProxyRoute(node, *in.RouteID, *in.ExitID) {
		writeErr(w, 409, "Выберите доступный маршрут с тем же входным сервером")
		return
	}
	updates := pendingProxy()
	updates["name"], updates["limit"] = strings.TrimSpace(in.Name), int64(*in.LimitGB)<<30
	updates["route_id"], updates["exit_id"], updates["revision"] = *in.RouteID, *in.ExitID, p.Revision+1
	updates["expires"] = nil
	if expiry != nil {
		updates["expires"] = expiry.UTC()
	}
	if err := s.db.Model(&p).Updates(updates).Error; err != nil {
		writeErr(w, 500, "Не удалось сохранить доступ")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) findProxy(w http.ResponseWriter, r *http.Request) (models.AppProxy, bool) {
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 32)
	var p models.AppProxy
	if err != nil || id == 0 || s.db.First(&p, id).Error != nil {
		writeErr(w, 404, "Прокси не найден")
		return p, false
	}
	return p, true
}
func (s *Server) proxyAccess(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p, ok := s.findProxy(w, r)
	if !ok {
		return
	}
	var node models.Server
	if p.StopReason(time.Now()) != "" || s.db.First(&node, p.ServerID).Error != nil || p.State != "running" || p.Reported == nil || time.Since(*p.Reported) > 90*time.Second {
		writeErr(w, 409, "Сервер ещё не подтвердил запуск")
		return
	}
	host := s.proxyHost(node, p.Kind)
	if host == "" {
		writeErr(w, 409, "Проверьте адрес и сертификат")
		return
	}
	writeJSON(w, 200, proxyView{AppProxy: p, Host: host})
}
func (s *Server) changeProxy(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AutoFirewall *bool
		GroupSize    int
		Enabled      *bool
		Port         int
	}
	if r.Method != http.MethodDelete && json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in) != nil {
		writeErr(w, 400, "Неверный запрос")
		return
	}
	s.db.ProxyMu.Lock()
	defer s.db.ProxyMu.Unlock()
	p, ok := s.findProxy(w, r)
	if !ok {
		return
	}
	var err error
	if r.Method == http.MethodDelete {
		err = s.db.Delete(&p).Error
	} else {
		if in.Enabled == nil {
			// Keep older panels working through the same port group validation.
			if in.Port == 0 && in.AutoFirewall == nil {
				writeErr(w, 400, "Проверьте параметры прокси")
				return
			}
			settings := models.ProxyPort{ServerID: p.ServerID, Kind: p.Kind, Port: p.Port, AutoFirewall: p.AutoFirewall}
			if in.Port != 0 {
				settings.Port = in.Port
			}
			if in.AutoFirewall != nil {
				settings.AutoFirewall = *in.AutoFirewall
			}
			s.writeProxyPort(w, settings, p.Port, max(1, in.GroupSize))
			return
		}
		if in.Port != 0 || in.AutoFirewall != nil {
			writeErr(w, 400, "Проверьте параметры прокси")
			return
		}
		updates := pendingProxy()
		updates["enabled"] = *in.Enabled
		err = s.db.Model(&p).Updates(updates).Error
	}
	if err != nil {
		writeErr(w, 409, "Не удалось изменить прокси. Проверьте порт")
		return
	}
	w.WriteHeader(204)
}

// Queue fresh TCP and service checks on the next sync.
func (s *Server) refreshProxies(w http.ResponseWriter, r *http.Request) {
	if err := s.db.Model(&models.AppProxy{}).Where("enabled=? AND state=?", true, "running").Update("checked", nil).Error; err != nil {
		writeErr(w, 500, "Не удалось запросить проверку")
		return
	}
	if s.registry != nil {
		s.registry.RefreshProxyServices()
	}
	w.WriteHeader(http.StatusNoContent)
}
