package api

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"hysteria2-web/internal/models"
)

func (s *Server) listPairs(w http.ResponseWriter, r *http.Request) {
	var pairs []models.ProfilePair
	if s.db.Order("id").Find(&pairs).Error != nil {
		writeErr(w, 500, "Не удалось загрузить профили")
		return
	}
	writeJSON(w, 200, pairs)
}

func (s *Server) savePair(w http.ResponseWriter, r *http.Request) {
	var p models.ProfilePair
	if json.NewDecoder(r.Body).Decode(&p) != nil || p.UserID == 0 || p.EntryID == 0 || p.ExitID == 0 {
		writeErr(w, 400, "Выберите пользователя, вход и выход")
		return
	}
	p.DirectName = strings.TrimSpace(p.DirectName)
	p.CascadeName = strings.TrimSpace(p.CascadeName)
	if p.DirectName == "" || p.CascadeName == "" || strings.EqualFold(p.DirectName, p.CascadeName) || len(p.DirectName) > 200 || len(p.CascadeName) > 200 || strings.ContainsAny(p.DirectName+p.CascadeName, "\r\n") {
		writeErr(w, 400, "Укажите два разных названия")
		return
	}
	var entry, exit models.Server
	var user models.User
	if s.db.First(&user, p.UserID).Error != nil || s.db.Where("role IN ?", []string{"node1", "main_node1"}).First(&entry, p.EntryID).Error != nil || s.db.Where("role = ?", "node2").First(&exit, p.ExitID).Error != nil || exit.CertSHA256 == "" || exit.PublicIP == "" {
		writeErr(w, 400, "Проверьте пользователя и готовность узлов")
		return
	}
	if !toServerDTO(entry).SupportsProfiles {
		writeErr(w, 409, "Обновите агент входного узла и Hysteria до 2.14 или новее")
		return
	}
	if entry.CascadeTarget != "@direct" {
		var current models.Server
		q := s.db.Where("role = ?", "node2")
		if entry.CascadeTarget != "" {
			q = q.Where("name = ?", entry.CascadeTarget)
		}
		if q.First(&current).Error != nil || current.ID != exit.ID {
			writeErr(w, 409, "Выберите тот же Узел 2, что в основном маршруте входа")
			return
		}
	}
	var others []models.ProfilePair
	if s.db.Where("user_id = ? OR entry_id = ?", p.UserID, p.EntryID).Find(&others).Error != nil {
		writeErr(w, 500, "Ошибка чтения профилей")
		return
	}
	p.ID = 0
	for _, o := range others {
		if o.EntryID == p.EntryID && o.UserID == p.UserID {
			p.ID = o.ID
			p.DirectID = o.DirectID
			p.DirectKey = o.DirectKey
			p.CascadeID = o.CascadeID
			p.CascadeKey = o.CascadeKey
			continue
		}
		if o.EntryID == p.EntryID && o.ExitID != p.ExitID {
			writeErr(w, 409, "Для этого входа уже назначен другой Узел 2")
			return
		}
		if o.UserID == p.UserID && (o.DirectName == p.DirectName || o.DirectName == p.CascadeName || o.CascadeName == p.DirectName || o.CascadeName == p.CascadeName) {
			writeErr(w, 409, "Название уже есть в подписке")
			return
		}
	}
	if p.ID == 0 {
		// Hysteria normalizes userpass identifiers to lowercase before ACL matching.
		p.DirectID = "vpnroute_" + strings.ToLower(rand.Text())
		p.CascadeID = "vpnroute_" + strings.ToLower(rand.Text())
		p.DirectKey = rand.Text()
		p.CascadeKey = rand.Text()
	}
	if s.db.Save(&p).Error != nil {
		writeErr(w, 409, "Не удалось сохранить профили")
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) deletePair(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id == 0 {
		writeErr(w, 400, "Проверьте номер пары")
		return
	}
	if s.db.Delete(&models.ProfilePair{}, id).Error != nil {
		writeErr(w, 500, "Ошибка удаления")
		return
	}
	w.WriteHeader(204)
}

func (s *Server) subscriptionURIs(r *http.Request, user models.User, label string) ([]string, error) {
	var routes []models.VPNRoute
	if s.db.Order("id").Find(&routes).Error != nil {
		return nil, errNoServer
	}
	if len(routes) > 0 {
		return s.routeURIs(r, user, routes)
	}
	var pairs []models.ProfilePair
	if err := s.db.Where("user_id = ?", user.ID).Order("id").Find(&pairs).Error; err != nil {
		return nil, err
	}
	if len(pairs) == 0 {
		if user.ServerID == 0 {
			return nil, errNoServer
		}
		uri, err := s.userConnection(r, user, label)
		return []string{uri}, err
	}
	var uris []string
	for _, p := range pairs {
		var entry models.Server
		if s.db.First(&entry, p.EntryID).Error != nil || !toServerDTO(entry).SupportsProfiles {
			continue
		}
		user.ServerID = p.EntryID
		user.Name, user.Password = p.DirectID, p.DirectKey
		direct, err := s.userConnection(r, user, p.DirectName)
		if err != nil {
			continue
		}
		uris = append(uris, direct)
		var exit models.Server
		if s.db.Where("role = ?", "node2").First(&exit, p.ExitID).Error != nil || !toServerDTO(exit).ExitReady {
			continue
		}
		user.Name, user.Password = p.CascadeID, p.CascadeKey
		if uri, err := s.userConnection(r, user, p.CascadeName); err == nil {
			uris = append(uris, uri)
		}
	}
	if len(uris) == 0 {
		return nil, errNoServer
	}
	return uris, nil
}
