package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"hysteria2-web/internal/models"
)

func (s *Server) handleGetACME(w http.ResponseWriter, r *http.Request) {
	server, ok := s.findHysteriaServer(w, r, "")
	if !ok {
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
	if server.Role != models.RoleMainNode1 || s.manager == nil {
		writeErr(w, http.StatusNotImplemented, "выпуск доступен только на главном сервере")
		return
	}
	var request struct {
		Domain string `json:"domain"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&request); err != nil {
		writeErr(w, http.StatusBadRequest, "неверный запрос")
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
