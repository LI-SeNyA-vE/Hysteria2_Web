package hysteria

import (
	"net/netip"

	"hysteria2-web/internal/hyconfig"
)

// ServiceRoutes snapshots the running entry's paths. Measurements happen
// outside the lock and must never fall back to direct for a missing tunnel.
func (m *Manager) ServiceRoutes() []hyconfig.ServiceRoute {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.srv == nil || !m.srv.running() {
		return nil
	}

	var paths []hyconfig.ServiceRoute
	out := m.currentCascade
	add := func(r localRoute) {
		path := hyconfig.ServiceRoute{RouteID: r.id, ExitID: r.exit}
		if r.exit == 0 {
			if r.addr != "" || r.client != nil {
				return
			}
		} else {
			addr, err := netip.ParseAddrPort(r.addr)
			client := m.routeClientLocked(r)
			if err != nil || !addr.Addr().IsLoopback() || addr.Port() == 0 || client == nil {
				return
			}
			switch client.socksState.Load() {
			case socksReady:
				path.Endpoint = r.addr
			case socksFailed:
				path.TunnelState = hyconfig.TunnelFailed
			default:
				path.TunnelState = hyconfig.TunnelConnecting
			}
		}
		paths = append(paths, path)
	}
	// ACL exceptions are profile-specific. Ordinary links take the fallback
	// even when a client is running on behalf of an exception.
	if !m.noLinkUsers {
		if out == nil || out.DefaultDirect {
			add(localRoute{})
		} else {
			add(localRoute{exit: out.ExitID, addr: out.Addr})
		}
	}
	if out != nil {
		for _, route := range out.routes {
			// addRoutes omits proxy-only tunnels from the VPN server ACL.
			if route.id != 0 && len(route.users) > 0 {
				add(route)
			}
		}
	}
	return paths
}
