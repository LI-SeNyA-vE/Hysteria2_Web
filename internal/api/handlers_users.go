package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"hysteria2-web/internal/models"
)

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	var users []models.User
	if err := s.db.Order("id").Find(&users).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, "ошибка БД")
		return
	}
	dtos := make([]userDTO, len(users))
	for i, u := range users {
		dtos[i] = toUserDTO(u)
	}
	writeJSON(w, http.StatusOK, dtos)
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req createUserRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "неверный JSON")
		return
	}
	if !validTrafficLimit(req.TrafficLimitGb) || (req.ExpireDays != nil && (*req.ExpireDays < 0 || *req.ExpireDays > 36500)) {
		writeErr(w, 400, "Проверьте лимит трафика и срок действия")
		return
	}
	if req.Name == "" {
		writeErr(w, http.StatusBadRequest, "поле name обязательно")
		return
	}

	user := models.User{
		Name:              req.Name,
		UUID:              generateUUID(),
		Password:          generateUserPassword(12),
		TrafficLimitBytes: int64(req.TrafficLimitGb * GiB),
		IsActive:          true,
		ServerID:          req.ServerID,
	}
	if req.ExpireDays != nil && *req.ExpireDays > 0 {
		t := time.Now().UTC().Add(time.Duration(*req.ExpireDays) * 24 * time.Hour)
		user.ExpireAt = &t
	}

	if err := s.db.Create(&user).Error; err != nil {
		if strings.Contains(err.Error(), "duplicate") || strings.Contains(err.Error(), "unique") {
			writeErr(w, http.StatusConflict, "пользователь с таким именем уже существует")
			return
		}
		writeErr(w, http.StatusInternalServerError, "ошибка создания пользователя")
		return
	}
	if s.manager != nil {
		_ = s.manager.ReloadConfig()
	}
	writeJSON(w, http.StatusCreated, toUserDTO(user))
}

func validTrafficLimit(gb float64) bool {
	return gb == 0 || gb*GiB >= 1 && gb*GiB < 1<<63
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "неверный id")
		return
	}

	var user models.User
	if err := s.db.First(&user, id).Error; err != nil {
		writeErr(w, http.StatusNotFound, "пользователь не найден")
		return
	}

	var req updateUserRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "неверный JSON")
		return
	}

	fields := map[string]any{}
	if req.Name != nil {
		fields["name"] = *req.Name
	}
	if req.IsActive != nil {
		fields["is_active"] = *req.IsActive
	}
	if req.TrafficLimitGb != nil {
		if !validTrafficLimit(*req.TrafficLimitGb) {
			writeErr(w, 400, "Некорректный лимит трафика")
			return
		}
		fields["traffic_limit_bytes"] = int64(*req.TrafficLimitGb * GiB)
	}
	if req.ExpireAt != nil {
		var expiry *time.Time
		if err := json.Unmarshal(req.ExpireAt, &expiry); err != nil || expiry != nil && (expiry.Year() < 1 || expiry.Year() > 9999) {
			writeErr(w, 400, "Укажите дату и время в формате RFC3339 или null")
			return
		}
		if expiry == nil {
			fields["expire_at"] = nil
		} else {
			fields["expire_at"] = expiry.UTC()
		}
	}
	// Never overwrite usage collected by a heartbeat while the editor is open.
	if len(fields) == 0 {
		writeErr(w, 400, "Нет параметров для изменения")
		return
	}
	if err := s.db.Model(&models.User{}).Where("id = ?", id).Updates(fields).Error; err != nil {
		writeErr(w, 500, "Ошибка сохранения")
		return
	}
	user = models.User{}
	if err := s.db.First(&user, id).Error; err != nil {
		writeErr(w, 404, "Пользователь не найден")
		return
	}
	// The existing sync loop only restarts Hysteria when the allowed logins change.
	if s.manager != nil && (req.Name != nil || req.IsActive != nil) {
		_ = s.manager.ReloadConfig()
	}
	writeJSON(w, http.StatusOK, toUserDTO(user))
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "неверный id")
		return
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ?", id).Delete(&models.ProfilePair{}).Error; err != nil {
			return err
		}
		return tx.Delete(&models.User{}, id).Error
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, "ошибка удаления")
		return
	}
	if s.manager != nil {
		_ = s.manager.ReloadConfig()
	}
	w.WriteHeader(http.StatusNoContent)
}
