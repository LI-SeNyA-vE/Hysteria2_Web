package api

import (
	"encoding/json"
	"net"
	"net/http"
	"net/url"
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
		if err := s.registry.EnableTLS(zoneName(request.Domain)); err != nil {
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
	request.Domain = strings.ToLower(strings.TrimSpace(request.Domain))
	if s.registry == nil || request.Domain == "" {
		writeErr(w, 400, "Укажи домен Main")
		return
	}
	if u, err := url.Parse(s.subscriptionOrigin); err == nil && u.Hostname() != "" && net.ParseIP(u.Hostname()) == nil && !strings.EqualFold(u.Hostname(), request.Domain) {
		writeErr(w, 409, "Используй домен публичного адреса панели "+u.Hostname()+", чтобы сертификат подходил для подписок.")
		return
	}
	if s.manager.HasExternalTLS() {
		writeErr(w, 409, "Действующий сертификат уже настроен")
		return
	}
	check, err := s.registry.CertificateDNS(r.Context(), request.Domain, false)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if !check.OK {
		writeErr(w, 409, check.Message)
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
	if server.Role == models.RoleNode1 {
		domain = zoneName(domain)
	}
	result, err := s.registry.CertificateDNS(r.Context(), domain, server.Role == models.RoleNode1)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, result)
}
