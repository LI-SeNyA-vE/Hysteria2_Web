package api

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"hysteria2-web/internal/models"
	subutil "hysteria2-web/internal/sub"
)

var errNoServer = errors.New("нет доступных входных серверов подписки")

func (s *Server) handleListSubscriptions(w http.ResponseWriter, r *http.Request) {
	var subs []models.Subscription
	if err := s.db.Order("id").Find(&subs).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, "ошибка БД")
		return
	}

	var users []models.User
	s.db.Select("id, name").Find(&users)
	nameByID := make(map[uint]string, len(users))
	for _, u := range users {
		nameByID[u.ID] = u.Name
	}

	origin := s.profileOrigin()
	dtos := make([]subscriptionDTO, len(subs))
	for i, sub := range subs {
		dtos[i] = toSubscriptionDTO(sub, nameByID[sub.UserID], origin)
	}
	writeJSON(w, http.StatusOK, dtos)
}

func (s *Server) handleCreateSubscription(w http.ResponseWriter, r *http.Request) {
	var req createSubscriptionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "неверный JSON")
		return
	}
	if req.UserID == 0 {
		writeErr(w, http.StatusBadRequest, "поле userId обязательно")
		return
	}

	var user models.User
	if err := s.db.First(&user, req.UserID).Error; err != nil {
		writeErr(w, http.StatusNotFound, "пользователь не найден")
		return
	}

	name := req.Name
	if name == "" {
		name = user.Name
	}

	sub := models.Subscription{
		UserID: req.UserID,
		Token:  generateSubToken(),
		Name:   name,
	}
	if err := s.db.Create(&sub).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, "ошибка создания подписки")
		return
	}
	writeJSON(w, http.StatusCreated, toSubscriptionDTO(sub, user.Name, s.profileOrigin()))
}

func (s *Server) handleDeleteSubscription(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "неверный id")
		return
	}
	if err := s.db.Delete(&models.Subscription{}, id).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, "ошибка удаления")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleGetSub — GET /sub/{token} (публичный, без авторизации).
// Возвращает base64 из hysteria2:// URI для VPN-клиентов.
func (s *Server) handleGetSub(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	token := chi.URLParam(r, "token")

	var sub models.Subscription
	if err := s.db.Where("token = ?", token).First(&sub).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			http.NotFound(w, r)
		} else {
			writeErr(w, http.StatusInternalServerError, "ошибка БД")
		}
		return
	}

	var user models.User
	if err := s.db.First(&user, sub.UserID).Error; err != nil || !user.IsActive {
		http.NotFound(w, r)
		return
	}

	uris, err := s.subscriptionURIs(r, user, sub.Name)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}

	var expires int64
	if user.ExpireAt != nil {
		expires = user.ExpireAt.Unix()
	}
	// The panel stores a single traffic counter. Hiddify sums both fields.
	w.Header().Set("Subscription-Userinfo", fmt.Sprintf("upload=0; download=%d; total=%d; expire=%d",
		max(0, user.TrafficUsedBytes), max(0, user.TrafficLimitBytes), max(0, expires)))
	w.Header().Set("Profile-Title", "base64:"+base64.StdEncoding.EncodeToString([]byte(sub.Name)))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}

	now := time.Now()
	s.db.Model(&sub).Update("last_accessed_at", &now)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(subutil.EncodeBase64(uris)))
}

// userConnection builds a profile using the server assigned to the user.
func (s *Server) userConnection(r *http.Request, user models.User, label string) (string, error) {
	var server models.Server
	query := s.db.WithContext(r.Context())
	var err error
	if user.ServerID == 0 {
		err = query.Where("name = ? AND role = ?", "main", models.RoleMainNode1).First(&server).Error
	} else {
		err = query.First(&server, user.ServerID).Error
	}
	if err != nil || (server.Role != models.RoleMainNode1 && server.Role != models.RoleNode1) {
		return "", errors.New("сервер VPN пользователя не найден")
	}
	c := s.db.HysteriaConfig(server)
	if server.Role == models.RoleMainNode1 && s.manager != nil {
		c.CertSHA256 = s.manager.CertSHA256()
	}
	if c.Port == 0 || server.PublicIP == "" {
		return "", errors.New("сервер ещё не сообщил адрес и порт")
	}
	trustedTLS := server.Role == models.RoleMainNode1 && s.manager != nil && s.manager.HasExternalTLS()
	if trustedTLS {
		identity := c.SNI
		if identity == "" {
			identity = server.PublicIP
		}
		if err := s.manager.VerifyTLSIdentity(identity); err != nil {
			return "", errors.New("сертификат сервера недействителен для адреса подключения: " + err.Error())
		}
	} else if server.Role == models.RoleNode1 && server.NodeTLSName != "" {
		// Keep strict verification even when renewal is overdue.
		trustedTLS = true
		c.SNI = server.NodeTLSName
	} else if c.CertSHA256 == "" {
		return "", errors.New("сервер ещё не сообщил отпечаток сертификата")
	}

	return subutil.BuildURI(subutil.URIConfig{
		UserName: user.Name, UserPassword: user.Password, PublicIP: server.PublicIP,
		Hy2Port: c.Port, ObfsPassword: c.ObfsPassword, CertSHA256: c.CertSHA256, TrustedTLS: trustedTLS, SNI: c.SNI, Label: label,
	}), nil
}

func (s *Server) handleGetUserConnection(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id == 0 {
		writeErr(w, http.StatusBadRequest, "неверный ID пользователя")
		return
	}
	var user models.User
	if err := s.db.WithContext(r.Context()).First(&user, id).Error; err != nil {
		writeErr(w, http.StatusNotFound, "пользователь не найден")
		return
	}
	uri, err := s.userConnection(r, user, user.Name)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{"uri": uri})
}
