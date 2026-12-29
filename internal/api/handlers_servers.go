package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"hysteria2-web/internal/models"
)

var processStart = time.Now()

func (s *Server) handleListServers(w http.ResponseWriter, r *http.Request) {
	var servers []models.Server
	if err := s.db.Order("id").Find(&servers).Error; err != nil {
		writeErr(w, http.StatusInternalServerError, "ошибка БД")
		return
	}
	dtos := make([]serverDTO, len(servers))
	for i, srv := range servers {
		if srv.Role == models.RoleMainNode1 && s.manager != nil {
			status := s.manager.Status()
			srv.Hy2Version = status.Version
			srv.Hy2Running = status.Running
			srv.Hy2Port = status.Port
		}
		dtos[i] = toServerDTO(srv)
	}
	if s.registry != nil {
		s.attachRouteChecks(dtos, time.Now())
	}
	writeJSON(w, http.StatusOK, dtos)
}

func (s *Server) handleGetServerLogs(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "неверный id")
		return
	}
	var srv models.Server
	if err := s.db.First(&srv, id).Error; err != nil {
		writeErr(w, http.StatusNotFound, "сервер не найден")
		return
	}

	var lines []string
	if srv.Role == models.RoleMain || srv.Role == models.RoleMainNode1 {
		if s.manager != nil {
			lines = s.manager.LogBuf().Lines()
		}
	} else {
		if s.registry != nil {
			lines = s.registry.GetNodeLogs(srv.Name)
		}
	}
	if lines == nil {
		lines = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"lines": lines})
}

func (s *Server) handleUpdateServer(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "неверный id")
		return
	}
	var req struct {
		DisplayName string `json:"displayName"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "неверный JSON")
		return
	}
	name := strings.TrimSpace(req.DisplayName)
	if id == 0 || strings.ContainsAny(name, "\r\n") {
		writeErr(w, 400, "Проверьте имя сервера")
		return
	}
	if err := s.db.RenameServer(uint(id), name); err != nil {
		writeErr(w, http.StatusConflict, "Не удалось сохранить имя. Проверьте длину и уникальность названий маршрутов.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteServer(w http.ResponseWriter, r *http.Request) {
	s.db.ProxyMu.Lock()
	defer s.db.ProxyMu.Unlock()
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "неверный id")
		return
	}
	var count int64
	if s.db.Model(&models.AppProxy{}).Where("server_id = ?", id).Count(&count).Error != nil || count > 0 {
		writeErr(w, 409, "Сначала удалите прокси на этом сервере")
		return
	}
	if s.db.Model(&models.VPNRoute{}).Where("entry_id = ? OR exit_id = ?", id, id).Count(&count).Error != nil || count > 0 {
		writeErr(w, 409, "Сначала измените маршруты с этим сервером")
		return
	}
	if s.db.Model(&models.ProfilePair{}).Where("entry_id = ? OR exit_id = ?", id, id).Count(&count).Error != nil || count > 0 {
		writeErr(w, 409, "Сначала удалите пары профилей для этого узла")
		return
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("server_id = ?", id).Delete(&models.ProxyPort{}).Error; err != nil {
			return err
		}
		return tx.Delete(&models.Server{}, id).Error
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, "ошибка удаления")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGetStats(w http.ResponseWriter, r *http.Request) {
	var total, active int64
	s.db.Model(&models.User{}).Count(&total)
	s.db.AllowedUsers().Count(&active)

	var trafficSum int64
	s.db.Model(&models.User{}).Select("COALESCE(SUM(traffic_used_bytes), 0)").Scan(&trafficSum)

	var hySt hysteriaStatusDTO
	if s.manager != nil {
		st := s.manager.Status()
		hySt = hysteriaStatusDTO{
			Installed: st.Installed,
			Running:   st.Running,
			Version:   st.Version,
			Port:      st.Port,
		}
	}

	writeJSON(w, http.StatusOK, dashboardStatsDTO{
		TotalUsers:     int(total),
		ActiveUsers:    int(active),
		TotalTrafficGb: float64(trafficSum) / GiB,
		Uptime:         formatUptime(time.Since(processStart)),
		Hysteria:       hySt,
	})
}

func formatUptime(d time.Duration) string {
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	minutes := int(d.Minutes()) % 60
	if days > 0 {
		return fmt.Sprintf("%dд %dч %dм", days, hours, minutes)
	}
	if hours > 0 {
		return fmt.Sprintf("%dч %dм", hours, minutes)
	}
	return fmt.Sprintf("%dм", minutes)
}

// An empty target preserves the original automatic selection by lowest ID.
func (s *Server) handleRoute(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	var req struct {
		Target *string `json:"target"`
	}
	if err != nil || id == 0 || json.NewDecoder(r.Body).Decode(&req) != nil || req.Target == nil {
		writeErr(w, 400, "Укажите вход и маршрут")
		return
	}
	target := *req.Target
	if target != "@direct" {
		var pair models.ProfilePair
		found := s.db.Where("entry_id = ?", id).Limit(1).Find(&pair)
		if found.Error != nil {
			writeErr(w, 500, "Ошибка чтения профилей")
			return
		}
		if found.RowsAffected > 0 {
			var exit models.Server
			q := s.db.Where("role = ?", "node2")
			if target != "" {
				q = q.Where("name = ?", target)
			}
			if q.First(&exit).Error != nil || exit.ID != pair.ExitID {
				writeErr(w, 409, "Сначала измените выход у пар профилей этого входа")
				return
			}
		}
	}
	if target != "" && target != "@direct" {
		var exit models.Server
		if s.db.Where("role = ? AND name = ?", models.RoleNode2, target).First(&exit).Error != nil || exit.PublicIP == "" || exit.CertSHA256 == "" {
			writeErr(w, 400, "Выберите Узел 2 с адресом и сертификатом")
			return
		}
	}
	result := s.db.Model(&models.Server{}).Where("id = ? AND role IN ?", id, []string{models.RoleNode1, models.RoleMainNode1}).Update("cascade_target", target)
	if result.Error != nil {
		writeErr(w, 500, "Не удалось сохранить маршрут")
		return
	}
	if result.RowsAffected != 1 {
		writeErr(w, 404, "Входной узел не найден")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
