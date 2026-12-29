package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"hysteria2-web/internal/models"
)

var initialPorts = map[string]int{"mtproto": 8443, "socks5": 1080, "http": 3128, "https": 9443}

// Main chooses a candidate. Only the server running the listener can confirm
// that the OS allows it to bind. Existing and manually chosen ports stay put.
func (s *Server) assignPort(w http.ResponseWriter, node models.Server, p *models.AppProxy, firewall *bool) bool {
	var rows []models.AppProxy
	var defaults []models.ProxyPort
	if s.db.Select("port", "kind", "auto_firewall", "port_retries").Where("server_id=?", node.ID).Order("id").Find(&rows).Error != nil ||
		s.db.Where("server_id=?", node.ID).Find(&defaults).Error != nil {
		writeErr(w, 500, "Не удалось получить настройки портов")
		return false
	}
	if len(rows) >= 64 {
		writeErr(w, 409, "Максимум 64 прокси на сервер")
		return false
	}
	shared := node.Name == "main" || node.SharedProxies
	reserved := map[int]bool{}
	for _, cfg := range defaults {
		if cfg.Kind != p.Kind {
			reserved[cfg.Port] = true
			continue
		}
		if p.Port == 0 && shared {
			p.Port = cfg.Port
		}
		if firewall == nil {
			p.AutoFirewall = cfg.AutoFirewall
		}
	}
	for _, row := range rows {
		reserved[row.Port] = true
		if shared && row.Kind == p.Kind && (p.Port == 0 || p.Port == row.Port) && (firewall == nil || *firewall == row.AutoFirewall) {
			if p.Port == 0 {
				p.PortRetries = row.PortRetries
			}
			p.Port = row.Port
			p.AutoFirewall = row.AutoFirewall
			return true
		}
	}
	next := initialPorts[p.Kind]
	for reserved[next] {
		next++
	}
	if p.Port == 0 {
		p.Port = next
		p.PortRetries = 5
	} else if reserved[p.Port] {
		writeJSON(w, 409, map[string]any{"message": "Порт занят другим типом прокси или настройками фаервола", "suggestedPort": next})
		return false
	}
	return true
}

func (s *Server) listProxyPorts(w http.ResponseWriter, r *http.Request) {
	ports := []models.ProxyPort{}
	if s.db.Find(&ports).Error != nil {
		writeErr(w, 500, "Не удалось загрузить настройки портов")
		return
	}
	writeJSON(w, 200, ports)
}

func (s *Server) saveProxyPort(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 32)
	var in struct {
		Kind                          string
		Port, PreviousPort, GroupSize int
		AutoFirewall                  *bool
	}
	if err != nil || id == 0 || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in) != nil || in.AutoFirewall == nil {
		writeErr(w, 400, "Проверьте настройки порта")
		return
	}
	s.db.ProxyMu.Lock()
	defer s.db.ProxyMu.Unlock()
	s.writeProxyPort(w, models.ProxyPort{ServerID: uint(id), Kind: in.Kind, Port: in.Port, AutoFirewall: *in.AutoFirewall}, in.PreviousPort, in.GroupSize)
}

func pendingProxy() map[string]any {
	return map[string]any{"state": "pending", "detail": "", "alternative": 0, "reported": nil, "firewall": "", "checked": nil, "reachable": false}
}

// Caller holds ProxyMu. A server may have several historical ports of the
// same kind. Keep those invitations valid and scope changes to one group.
func (s *Server) writeProxyPort(w http.ResponseWriter, cfg models.ProxyPort, old, size int) {
	if initialPorts[cfg.Kind] == 0 || old < 0 || (old == 0) != (size == 0) ||
		(cfg.Port != 0 || old != 0) && (cfg.Port < 1024 || cfg.Port > 65535) {
		writeErr(w, 400, "Выберите TCP-порт от 1024 до 65535")
		return
	}
	var node models.Server
	if s.db.First(&node, cfg.ServerID).Error != nil || node.Name != "main" && (cfg.Kind == "https" || !node.SharedProxies && old == 0) {
		writeErr(w, 409, "Проверьте сервер и версию агента")
		return
	}
	var rows []models.AppProxy
	var defaults []models.ProxyPort
	if s.db.Omit("Secret").Where("server_id=?", cfg.ServerID).Order("id").Find(&rows).Error != nil ||
		s.db.Where("server_id=?", cfg.ServerID).Find(&defaults).Error != nil {
		writeErr(w, 500, "Не удалось проверить порт")
		return
	}
	var count, primary int
	var active, taken bool
	for _, row := range rows {
		if row.Kind == cfg.Kind && primary == 0 {
			primary = row.Port
		}
		if row.Port == old && row.Kind == cfg.Kind {
			count++
			if row.StopReason(time.Now()) == "" && row.State != "busy" {
				active = true
			}
		} else if row.Port == cfg.Port {
			taken = true
		}
	}
	hasRows := primary != 0
	for _, pref := range defaults {
		if pref.Kind == cfg.Kind && pref.Port != 0 {
			if primary == 0 || pref.Port == old {
				primary = pref.Port
			}
		} else if cfg.Port != 0 && pref.Port == cfg.Port {
			taken = true
		}
	}
	if count != size || old == 0 && hasRows {
		writeErr(w, 409, "Состав общего порта изменился. Откройте настройки заново")
		return
	}
	if taken {
		writeErr(w, 409, "Порт уже назначен другому прокси")
		return
	}
	if old != cfg.Port && active {
		writeErr(w, 409, "Для смены порта отключите работающие доступы")
		return
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if old != 0 {
			updates := pendingProxy()
			updates["port"], updates["auto_firewall"] = cfg.Port, cfg.AutoFirewall
			if old != cfg.Port {
				updates["port_retries"] = 0
			}
			if err := tx.Model(&models.AppProxy{}).Where("server_id=? AND port=?", cfg.ServerID, old).Updates(updates).Error; err != nil {
				return err
			}
		}
		if old != 0 && old != primary {
			return nil
		}
		if old != 0 && old == cfg.Port {
			cfg.Port = 0
			for _, pref := range defaults {
				if pref.Kind == cfg.Kind {
					cfg.Port = pref.Port
				}
			}
		}
		return tx.Save(&cfg).Error
	})
	if err != nil {
		writeErr(w, 500, "Не удалось сохранить настройки порта")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
