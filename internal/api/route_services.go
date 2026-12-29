package api

import (
	"net/http"
	"time"

	"hysteria2-web/internal/models"
)

// Measurements share a round with proxies but do not invalidate TCP checks,
// modify VPN configuration or restart any listeners.
func (s *Server) refreshVPNRoutes(w http.ResponseWriter, _ *http.Request) {
	if s.registry == nil {
		writeErr(w, http.StatusServiceUnavailable, "Проверка маршрутов недоступна")
		return
	}
	s.registry.RefreshProxyServices()
	w.WriteHeader(http.StatusNoContent)
}

// Reconcile the agent's applied path with the current settings. Never show
// results from the previous exit while a change is propagating.
func (s *Server) attachRouteChecks(servers []serverDTO, now time.Time) {
	var saved []models.VPNRoute
	if s.db.Select("id", "entry_id", "exit_id").Find(&saved).Error != nil {
		return
	}
	paths := make(map[uint]models.VPNRoute, len(saved))
	for _, path := range saved {
		paths[path.ID] = path
	}
	// The server list is ordered by ID. Automatic mode uses the first Node 2
	// and stays direct if it has no address or certificate yet.
	exits := map[string]uint{"": 0, "@direct": 0}
	first := true
	running := make(map[uint]bool)
	for _, server := range servers {
		if server.Role != models.RoleNode2 {
			continue
		}
		if server.ExitReady {
			if first {
				exits[""] = server.ID
			}
			exits[server.Name] = server.ID
			running[server.ID] = server.ConnectionStatus == "online" && server.Hy2Running
		}
		first = false
	}
	for i := range servers {
		srv := &servers[i]
		if (srv.Role != models.RoleNode1 && srv.Role != models.RoleMainNode1) || !srv.Hy2Running || srv.ConnectionStatus != "online" {
			continue
		}
		for _, report := range s.registry.RouteReports(srv.ID, now) {
			if report.ExitID != 0 && !running[report.ExitID] {
				continue
			}
			if report.RouteID == 0 {
				if id, ok := exits[srv.CascadeTarget]; !ok || id != report.ExitID {
					continue
				}
			} else if path, ok := paths[report.RouteID]; !ok || !srv.SupportsRoutes || path.EntryID != srv.ID || path.ExitID != report.ExitID {
				continue
			}
			srv.RouteChecks = append(srv.RouteChecks, routeCheckDTO{
				RouteID: report.RouteID, ExitID: report.ExitID,
				TunnelState: report.TunnelState, Services: report.Services,
			})
		}
	}
}
