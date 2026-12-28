package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"hysteria2-web/internal/auth"
)

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "неверный JSON")
		return
	}
	token, err := s.auth.Login(req.Password)
	if errors.Is(err, auth.ErrPassword) {
		writeErr(w, http.StatusUnauthorized, "неверный пароль")
		return
	}

	if err != nil {
		writeErr(w, http.StatusInternalServerError, "ошибка генерации токена")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"token": token})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Current string `json:"currentPassword"`
		Next    string `json:"newPassword"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || req.Current == "" {
		writeErr(w, http.StatusBadRequest, "укажите текущий и новый пароли")
		return
	}
	switch err := s.auth.ChangePassword(req.Current, req.Next); err {
	case nil:
		w.WriteHeader(http.StatusNoContent)
	case auth.ErrPassword:
		writeErr(w, http.StatusForbidden, err.Error())
	case auth.ErrLength, auth.ErrSame:
		writeErr(w, http.StatusBadRequest, err.Error())
	case auth.ErrChanged:
		writeErr(w, http.StatusConflict, err.Error())
	default:
		writeErr(w, http.StatusInternalServerError, "не удалось изменить пароль")
	}
}
