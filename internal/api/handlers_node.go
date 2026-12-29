package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"hysteria2-web/internal/cluster"
	"hysteria2-web/internal/models"
)

func (s *Server) handleNodeRegister(w http.ResponseWriter, r *http.Request) {
	if s.registry == nil {
		writeErr(w, http.StatusNotImplemented, "registry недоступен для этой роли")
		return
	}
	var req cluster.RegisterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "неверный JSON")
		return
	}
	if req.Name == "" || req.Name == "main" || (req.Role != models.RoleNode1 && req.Role != models.RoleNode2) || req.Hy2Port < 1 || req.Hy2Port > 65535 {
		writeErr(w, http.StatusBadRequest, "проверьте имя, роль ноды и UDP-порт")
		return
	}
	req.KeyHash = requestNodeHash(r)
	desired, err := s.registry.Register(req)
	if errors.Is(err, cluster.ErrNodeKey) {
		writeErr(w, 403, "Неверный ключ или имя ноды")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, desired)
}

func (s *Server) handleNodeHeartbeat(w http.ResponseWriter, r *http.Request) {
	if s.registry == nil {
		writeErr(w, http.StatusNotImplemented, "registry недоступен для этой роли")
		return
	}
	var req cluster.HeartbeatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "неверный JSON")
		return
	}
	if req.Name == "" || req.Name == "main" {
		writeErr(w, http.StatusBadRequest, "неверное имя ноды")
		return
	}
	req.KeyHash = requestNodeHash(r)
	req.Remote = r.RemoteAddr
	desired, err := s.registry.Heartbeat(req)
	if errors.Is(err, cluster.ErrNodeKey) {
		writeErr(w, 403, "Неверный ключ или имя ноды")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, desired)
}
