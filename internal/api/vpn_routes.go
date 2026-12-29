package api

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"hysteria2-web/internal/models"
)

func (s *Server) listVPNRoutes(w http.ResponseWriter, r *http.Request) {
	var routes []models.VPNRoute
	if err := s.db.Order("id").Find(&routes).Error; err != nil {
		writeErr(w, 500, "Не удалось загрузить маршруты")
		return
	}
	writeJSON(w, 200, routes)
}

func (s *Server) saveVPNRoute(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID       uint   `json:"id"`
		AutoName *bool  `json:"autoName"`
		Name     string `json:"name"`
		EntryID  uint   `json:"entryId"`
		ExitID   *uint  `json:"exitId"`
		Excluded []uint `json:"excluded"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil || in.EntryID == 0 || in.ExitID == nil {
		writeErr(w, 400, "Укажите вход и выход")
		return
	}
	s.db.ProxyMu.Lock()
	defer s.db.ProxyMu.Unlock()
	name := strings.TrimSpace(in.Name)
	var entry models.Server
	if s.db.First(&entry, in.EntryID).Error != nil || !entry.CanRoute() {
		writeErr(w, 400, "Выберите вход с новым агентом и Hysteria 2.14 или новее")
		return
	}
	var exit models.Server
	if *in.ExitID != 0 {
		if s.db.First(&exit, *in.ExitID).Error != nil || !toServerDTO(exit).ExitReady {
			writeErr(w, 400, "Выберите Узел 2 с адресом и сертификатом")
			return
		}
	}
	auto := name == ""
	if in.AutoName != nil {
		auto = *in.AutoName
	}
	if auto {
		name = models.RouteName(entry, exit)
	}
	if name == "" || len(name) > 200 || strings.ContainsAny(name, "\r\n") {
		writeErr(w, 400, "Проверьте название маршрута (до 200 байт)")
		return
	}
	slices.Sort(in.Excluded)
	in.Excluded = slices.Compact(in.Excluded)
	if len(in.Excluded) > 0 {
		var n int64
		if s.db.Model(&models.User{}).Where("id IN ?", in.Excluded).Count(&n).Error != nil || int(n) != len(in.Excluded) {
			writeErr(w, 400, "Обновите список пользователей")
			return
		}
	}
	var v models.VPNRoute
	if in.ID != 0 && s.db.First(&v, in.ID).Error != nil {
		writeErr(w, 404, "Маршрут удалён")
		return
	}
	if v.EntryID != in.EntryID || v.ExitID != *in.ExitID {
		if v.ID != 0 && s.proxyUsesRoute(v.ID) {
			writeErr(w, 409, "Маршрут используется прокси. Выберите другой маршрут в настройках этих доступов")
			return
		}
		v.Secret = rand.Text()
	}
	v.AutoName = &auto
	v.Name = name
	v.EntryID = in.EntryID
	v.ExitID = *in.ExitID
	v.Excluded = in.Excluded
	if err := s.db.Save(&v).Error; err != nil {
		writeErr(w, 409, "Проверьте, что название и связка входа с выходом уникальны")
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) deleteVPNRoute(w http.ResponseWriter, r *http.Request) {
	s.db.ProxyMu.Lock()
	defer s.db.ProxyMu.Unlock()
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id == 0 {
		writeErr(w, 400, "Проверьте маршрут")
		return
	}
	if s.proxyUsesRoute(uint(id)) {
		writeErr(w, 409, "Маршрут используется прокси")
		return
	}
	if err := s.db.Delete(&models.VPNRoute{}, id).Error; err != nil {
		writeErr(w, 500, "Ошибка удаления")
		return
	}
	w.WriteHeader(204)
}

func (s *Server) routeURIs(r *http.Request, u models.User, routes []models.VPNRoute) ([]string, error) {
	var servers []models.Server
	if err := s.db.Find(&servers).Error; err != nil {
		return nil, errNoServer
	}
	byID := map[uint]models.Server{}
	for _, v := range servers {
		byID[v.ID] = v
	}
	var uris []string
	for _, v := range routes {
		if slices.Contains(v.Excluded, u.ID) || !byID[v.EntryID].CanRoute() || v.ExitID != 0 && !toServerDTO(byID[v.ExitID]).ExitReady {
			continue
		}
		login := u
		login.ServerID = v.EntryID
		login.Name, login.Password = v.Login(u)
		if uri, err := s.userConnection(r, login, v.Name); err == nil {
			uris = append(uris, uri)
		}
	}
	if len(uris) == 0 {
		return nil, errNoServer
	}
	return uris, nil
}

func (s *Server) resetRouteNames(w http.ResponseWriter, r *http.Request) {
	if err := s.db.ResetRouteNames(); err != nil {
		writeErr(w, 409, "Названия не изменены. Проверьте доступность серверов, длину и уникальность имён.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) proxyUsesRoute(id uint) bool {
	var n int64
	return s.db.Model(&models.AppProxy{}).Where("route_id=?", id).Count(&n).Error != nil || n != 0
}
