package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"hysteria2-web/internal/cluster"
	"hysteria2-web/internal/models"
)

func (s *Server) handleGetACME(w http.ResponseWriter, r *http.Request) {
	server, ok := s.findHysteriaServer(w, r, "")
	if !ok {
		return
	}
	if server.Role == models.RoleNode1 && s.registry != nil {
		writeJSON(w, 200, s.registry.TLSStatus(server))
		return
	}
	if server.Role != models.RoleMainNode1 || s.manager == nil {
		writeErr(w, http.StatusNotImplemented, "выпуск доступен только на главном сервере")
		return
	}
	writeJSON(w, http.StatusOK, s.manager.ACMEStatus())
}

func (s *Server) handleIssueACME(w http.ResponseWriter, r *http.Request) {
	server, ok := s.findHysteriaServer(w, r, "")
	if !ok {
		return
	}
	var request struct {
		Domain string `json:"domain"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&request); err != nil {
		writeErr(w, http.StatusBadRequest, "неверный запрос")
		return
	}
	if server.Role == models.RoleNode1 && s.registry != nil && server.NodeKeyHash != "" {
		if err := s.registry.EnableTLS(request.Domain); err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, 202, s.registry.TLSStatus(server))
		return
	}
	if server.Role != models.RoleMainNode1 || s.manager == nil {
		writeErr(w, 400, "выпуск недоступен")
		return
	}
	config := s.db.HysteriaConfig(server)
	host := config.SNI
	if host == "" {
		host = server.PublicIP
	}
	if !strings.EqualFold(host, strings.TrimSpace(request.Domain)) {
		writeErr(w, http.StatusBadRequest, "полное имя должно совпадать с адресом подключения или SNI выбранного сервера")
		return
	}
	if err := s.manager.IssueACME(request.Domain); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, s.manager.ACMEStatus())
}

func (s *Server) handleNodeACME(w http.ResponseWriter, r *http.Request) {
	var c cluster.Challenge
	if s.registry == nil || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&c) != nil || s.registry.Authorize(requestNodeHash(r), c) != nil {
		writeErr(w, 403, "проверка отклонена")
		return
	}
	writeJSON(w, 200, struct{}{})
}

func (s *Server) handleCertificateDNS(w http.ResponseWriter, r *http.Request) {
	server, ok := s.findHysteriaServer(w, r, "")
	if !ok {
		return
	}
	if s.registry == nil || (server.Role != models.RoleNode1 && server.Role != models.RoleMainNode1) {
		writeErr(w, 400, "Проверка DNS недоступна для этой роли.")
		return
	}
	domain := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("domain")))
	if domain != "" && server.Role == models.RoleMainNode1 {
		host := s.db.HysteriaConfig(server).SNI
		if host == "" {
			host = server.PublicIP
		}
		if !strings.EqualFold(domain, host) {
			writeErr(w, 400, "Сначала сохрани этот домен в поле SNI на вкладке «Подключение».")
			return
		}
	}
	result, err := s.registry.CertificateDNS(r.Context(), domain, server.Role == models.RoleNode1)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, result)
}
