package appproxy

import (
	"cmp"
	"slices"

	"hysteria2-web/internal/hyconfig"
)

// RouteReport is scoped to the authenticated entry server by Main.
// RouteID zero is the default outbound for single links.
type RouteReport struct {
	RouteID      uint            `json:"routeId"`
	ExitID       uint            `json:"exitId"`
	ServiceRound int64           `json:"serviceRound,omitempty"`
	Services     *ServiceResults `json:"services,omitempty"`
}

func (m *Manager) SetServiceRoutes(snapshot func() []hyconfig.ServiceRoute) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.serviceRoutes = snapshot
}

// Called with m.mu held. Direct routes share one probe. A default outbound
// can also reuse the same SOCKS listener as a named route and its proxies.
func (m *Manager) vpnPaths() map[uint]probePath {
	if m.serviceRoutes == nil {
		return nil
	}
	paths := make(map[uint]probePath)
	for _, r := range m.serviceRoutes() {
		if r.ExitID == 0 && r.Endpoint == "" {
			paths[r.RouteID] = probePath{}
		} else if r.ExitID != 0 && r.Endpoint != "" {
			paths[r.RouteID] = probePath{route: r.RouteID, exit: r.ExitID, endpoint: r.Endpoint}
		}
	}
	if link := paths[0]; link.exit != 0 {
		for id, p := range paths {
			if id != 0 && p.exit == link.exit && p.endpoint == link.endpoint {
				paths[0] = p
				break
			}
		}
	}
	return paths
}

func (m *Manager) RouteReports() []RouteReport {
	m.mu.Lock()
	defer m.mu.Unlock()
	var reports []RouteReport
	// Read applied paths again. A tunnel may have disappeared or changed
	// since the probes started.
	for id, path := range m.vpnPaths() {
		if c := m.checks[path]; c != nil && c.web && c.result != nil {
			reports = append(reports, RouteReport{RouteID: id, ExitID: path.exit, ServiceRound: c.round, Services: c.result})
		}
	}
	slices.SortFunc(reports, func(a, b RouteReport) int { return cmp.Compare(a.RouteID, b.RouteID) })
	return reports
}
