package api

import (
	"crypto/rand"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/9seconds/mtg/v2/mtglib"
	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"hysteria2-web/internal/hysteria"
	"hysteria2-web/internal/models"
)

// Main is the single writer for ports and route bindings.
var proxyWrite sync.Mutex

type proxyView struct {
	models.AppProxy
	Host string `json:"host"`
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
	if s.db.Omit("Secret").Order("id DESC").Find(&rows).Error != nil || s.db.Find(&nodes).Error != nil {
		writeErr(w, 500, "Не удалось загрузить прокси")
		return
	}
	servers := map[uint]models.Server{}
	for _, n := range nodes {
		servers[n.ID] = n
	}
	result := make([]proxyView, 0, len(rows))
	now := time.Now()
	for _, p := range rows {
		node := servers[p.ServerID]
		host := s.proxyHost(node, p.Kind)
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
		result = append(result, proxyView{p, host})
	}
	writeJSON(w, 200, result)
}

func (s *Server) createProxy(w http.ResponseWriter, r *http.Request) {
	proxyWrite.Lock()
	defer proxyWrite.Unlock()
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
	var node models.Server
	if s.db.First(&node, in.ServerID).Error != nil {
		writeErr(w, 404, "Сервер не найден")
		return
	}
	if node.Name != "main" && (!node.SupportsProxies || node.NodeKeyHash == "") {
		writeErr(w, 409, "Обновите агент ноды и проверьте подключение к Main по HTTPS с индивидуальным ключом")
		return
	}
	shared := node.Name == "main" || node.SharedProxies
	if in.RouteID != 0 {
		var route models.VPNRoute
		if !shared || !node.CanRoute() || s.db.First(&route, in.RouteID).Error != nil || route.EntryID != node.ID || route.ExitID != in.ExitID {
			writeErr(w, 409, "Проверьте маршрут и версию агента входного сервера")
			return
		}
	} else if in.ExitID != 0 {
		writeErr(w, 400, "Укажите маршрут")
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
	var rows []models.AppProxy
	if s.db.Select("port", "kind", "auto_firewall").Where("server_id=?", node.ID).Order("id").Find(&rows).Error != nil || len(rows) >= 64 {
		writeErr(w, 409, "Не удалось выделить порт. Максимум 64 прокси на сервер")
		return
	}
	defaultPort := map[string]int{"mtproto": 8443, "socks5": 1080, "http": 3128, "https": 9443}[p.Kind]
	compatible := false
	reserved := map[int]bool{}
	for _, row := range rows {
		reserved[row.Port] = true
		if shared && row.Kind == p.Kind && (p.Port == 0 || p.Port == row.Port) && (in.AutoFirewall == nil || p.AutoFirewall == row.AutoFirewall) {
			compatible = true
			p.Port = row.Port
			p.AutoFirewall = row.AutoFirewall
			break
		}
	}
	if p.Port == 0 {
		p.Port = defaultPort
		for reserved[p.Port] {
			p.Port++
		}
	} else if reserved[p.Port] && !compatible {
		next := defaultPort
		for reserved[next] {
			next++
		}
		writeJSON(w, 409, map[string]any{"message": "Порт занят другим типом прокси или настройками фаервола", "suggestedPort": next})
		return
	}
	if s.db.Session(&gorm.Session{Logger: logger.Discard}).Create(&p).Error != nil {
		writeErr(w, 409, "Не удалось создать прокси. Проверьте порт")
		return
	}
	writeJSON(w, 201, map[string]uint{"id": p.ID})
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
	writeJSON(w, 200, proxyView{p, host})
}
func (s *Server) changeProxy(w http.ResponseWriter, r *http.Request) {
	proxyWrite.Lock()
	defer proxyWrite.Unlock()
	p, ok := s.findProxy(w, r)
	if !ok {
		return
	}
	var err error
	if r.Method == http.MethodDelete {
		err = s.db.Delete(&p).Error
	} else {
		var in struct {
			AutoFirewall *bool
			GroupSize    int
			Enabled      *bool
			Port         int
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in) != nil {
			writeErr(w, 400, "Неверный запрос")
			return
		}
		updates := map[string]any{"state": "pending", "alternative": 0, "reported": nil, "firewall": "", "checked": nil, "reachable": false}
		switch {
		case in.AutoFirewall != nil && in.Enabled == nil && in.Port == 0:
			updates["auto_firewall"] = *in.AutoFirewall
		case in.AutoFirewall == nil && in.Enabled != nil && in.Port == 0:
			updates["enabled"] = *in.Enabled
		case in.Enabled == nil && (p.State == "busy" || !p.Enabled) && in.Port >= 1024 && in.Port <= 65535:
			updates["port"] = in.Port
			if in.AutoFirewall != nil {
				updates["auto_firewall"] = *in.AutoFirewall
			}
		default:
			writeErr(w, 400, "Проверьте параметры прокси")
			return
		}
		target := s.db.Model(&p)
		if in.Enabled == nil {
			var count int64
			if s.db.Model(&models.AppProxy{}).Where("server_id=? AND port=? AND id<>?", p.ServerID, p.Port, p.ID).Count(&count).Error != nil || count+1 != int64(max(1, in.GroupSize)) {
				writeErr(w, 409, "Состав общего порта изменился. Откройте настройки заново")
				return
			}
			if count > 0 {
				target = s.db.Model(&models.AppProxy{}).Where("server_id=? AND port=?", p.ServerID, p.Port)
				var active int64
				if in.Port != 0 && (s.db.Model(&models.AppProxy{}).Where("server_id=? AND port=? AND enabled=? AND state<>?", p.ServerID, p.Port, true, "busy").Count(&active).Error != nil || active > 0) {
					writeErr(w, 409, "Сначала отключите все доступы на этом порту")
					return
				}
			}
			if in.Port != 0 && (s.db.Model(&models.AppProxy{}).Where("server_id=? AND port=? AND id<>?", p.ServerID, in.Port, p.ID).Count(&count).Error != nil || count != 0) {
				writeErr(w, 409, "Порт уже назначен")
				return
			}
		}
		err = target.Updates(updates).Error
	}
	if err != nil {
		writeErr(w, 409, "Не удалось изменить прокси. Проверьте порт")
		return
	}
	w.WriteHeader(204)
}

// Queue a fresh TCP check on the next authenticated heartbeat.
func (s *Server) refreshProxies(w http.ResponseWriter, r *http.Request) {
	if err := s.db.Model(&models.AppProxy{}).Where("enabled=? AND state=?", true, "running").Update("checked", nil).Error; err != nil {
		writeErr(w, 500, "Не удалось запросить проверку")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
