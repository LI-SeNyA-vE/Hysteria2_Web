package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"hysteria2-web/internal/db"
	"hysteria2-web/internal/hyconfig"
	"hysteria2-web/internal/models"
	"hysteria2-web/internal/portcheck"
)

var hysteriaBandwidth = regexp.MustCompile(`(?i)^(0|[0-9]+\s*(bps|b|kbps|kb|k|mbps|mb|m|gbps|gb|g|tbps|tb|t))$`)

func (s *Server) findHysteriaServer(w http.ResponseWriter, r *http.Request, localName string) (models.Server, bool) {
	var server models.Server
	query := s.db.WithContext(r.Context())
	var err error
	if localName != "" {
		err = query.Where("name = ?", localName).First(&server).Error
	} else {
		id, parseErr := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
		if parseErr != nil || id == 0 {
			writeErr(w, http.StatusBadRequest, "неверный ID сервера")
			return server, false
		}
		err = query.First(&server, id).Error
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeErr(w, http.StatusNotFound, "сервер не найден")
		return server, false
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "не удалось загрузить сервер")
		return server, false
	}
	if server.Role == models.RoleMain {
		writeErr(w, http.StatusBadRequest, "на этом сервере нет Hysteria2")
		return server, false
	}
	return server, true
}

func (s *Server) handleGetNodeConfig(w http.ResponseWriter, r *http.Request) {
	server, ok := s.findHysteriaServer(w, r, "")
	if !ok {
		return
	}
	config := s.db.HysteriaConfig(server)
	if server.Role == models.RoleMainNode1 && s.manager != nil {
		config.CertSHA256 = s.manager.CertSHA256()
	}
	writeJSON(w, http.StatusOK, config)
}

func (s *Server) handleUpdateNodeConfig(w http.ResponseWriter, r *http.Request) {
	server, ok := s.findHysteriaServer(w, r, "")
	if ok {
		s.saveServerHysteria(w, r, server)
	}
}

// saveServerHysteria snapshots one server's effective settings in a single update.
func (s *Server) saveServerHysteria(w http.ResponseWriter, r *http.Request, server models.Server) {
	config := s.db.HysteriaConfig(server)
	previousPort := config.Port
	payload := struct {
		*db.HysteriaConfig
		Transport *hyconfig.Transport `json:"transport"`
	}{HysteriaConfig: &config}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeErr(w, http.StatusBadRequest, "неверный JSON")
		return
	}
	if payload.Transport != nil {
		config.Transport = *payload.Transport
	}
	if config.Port < 1 || config.Port > 65535 {
		writeErr(w, http.StatusBadRequest, "UDP-порт должен быть от 1 до 65535")
		return
	}
	config.MasqueradeURL = strings.TrimSpace(config.MasqueradeURL)
	if config.MasqueradeURL != "" {
		target, err := url.Parse(config.MasqueradeURL)
		if err != nil || (target.Scheme != "https" && target.Scheme != "http") || target.Hostname() == "" || target.User != nil {
			writeErr(w, http.StatusBadRequest, "для фонового сайта укажите полный HTTP или HTTPS URL")
			return
		}
	}
	config.BandwidthUp = strings.TrimSpace(config.BandwidthUp)
	config.BandwidthDown = strings.TrimSpace(config.BandwidthDown)
	for _, limit := range []string{config.BandwidthUp, config.BandwidthDown} {
		if limit != "" && !hysteriaBandwidth.MatchString(limit) {
			writeErr(w, http.StatusBadRequest, "укажите лимит в бит/с, например 100 mbps, или оставьте поле пустым")
			return
		}
	}
	config.SNI = strings.TrimSpace(config.SNI)
	if strings.ContainsAny(config.SNI, " /:@\t\n\r") {
		writeErr(w, http.StatusBadRequest, "SNI должен быть именем сервера без схемы и порта")
		return
	}
	if err := config.Transport.Validate(config.BandwidthUp, config.BandwidthDown); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	transport, err := json.Marshal(config.Transport)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "не удалось подготовить настройки транспорта")
		return
	}
	if config.Port != previousPort {
		var checkErr error
		if server.Role == models.RoleMainNode1 && s.manager != nil {
			checkErr = s.manager.CheckPort(config.Port)
		} else if s.registry != nil {
			checkErr = s.registry.CheckNodePort(r.Context(), server.Name, config.Port)
		}
		var conflict *portcheck.Conflict
		if errors.As(checkErr, &conflict) {
			writeJSON(w, http.StatusConflict, map[string]any{"message": conflict.Error(), "suggestedPort": conflict.Alternative})
			return
		}
		if checkErr != nil {
			writeErr(w, http.StatusConflict, checkErr.Error())
			return
		}
	}
	result := s.db.WithContext(r.Context()).Model(&models.Server{}).Where("id = ?", server.ID).Updates(map[string]any{
		"hysteria_transport": string(transport), "config_port": config.Port, "obfs_password": config.ObfsPassword, "sni": config.SNI,
		"bandwidth_up": config.BandwidthUp, "bandwidth_down": config.BandwidthDown, "masquerade_url": config.MasqueradeURL,
	})
	if result.Error != nil {
		writeErr(w, http.StatusInternalServerError, "не удалось сохранить настройки сервера")
		return
	}
	if result.RowsAffected == 0 {
		writeErr(w, http.StatusNotFound, "сервер не найден")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
