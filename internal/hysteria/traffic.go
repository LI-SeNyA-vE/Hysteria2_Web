package hysteria

import (
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// TrafficSample is the last complete interval on this VPN entry. No user
// identifiers, proxy traffic or synthetic service checks are reported.
type TrafficSample struct {
	CheckedAt time.Time      `json:"checkedAt"`
	Routes    []RouteTraffic `json:"routes"`
}

type RouteTraffic struct {
	RouteID uint  `json:"routeId"`
	ExitID  uint  `json:"exitId"`
	Bytes   int64 `json:"bytes"`
}

type trafficWindow struct {
	child   *os.Process
	cleared time.Time
	sample  *TrafficSample
}

func (m *Manager) trafficChildLocked() *os.Process {
	if m.srv == nil || m.currentCascade == nil {
		return nil
	}
	return m.srv.child.Load()
}

func (m *Manager) recordTraffic(child *os.Process, usage map[string]Traffic, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	last := m.traffic
	m.traffic = trafficWindow{}
	if child == nil || child != m.trafficChildLocked() || usage == nil {
		return
	}
	// The first successful clear establishes a baseline. Discard gaps or
	// catch-up ticks instead of describing them as a ten-second interval.
	m.traffic = trafficWindow{child: child, cleared: now}
	if elapsed := now.Sub(last.cleared); child != last.child || elapsed < 5*time.Second || elapsed > 15*time.Second {
		return
	}
	m.traffic.sample = routeTraffic(m.currentCascade.routes, usage, now)
}

func routeTraffic(routes []localRoute, usage map[string]Traffic, now time.Time) *TrafficSample {
	// Index routes once, then inspect only logins present in this interval.
	index := make(map[uint]int, len(routes))
	rows := make([]RouteTraffic, len(routes))
	for i, r := range routes {
		if r.id != 0 && len(r.users) != 0 {
			index[r.id] = i
			rows[i] = RouteTraffic{RouteID: r.id, ExitID: r.exit}
		}
	}
	if len(index) == 0 {
		return nil
	}
	for name, v := range usage {
		login, ok := strings.CutPrefix(name, "vpnpath_")
		if !ok {
			continue
		}
		key, _, _ := strings.Cut(login, "_")
		id, err := strconv.ParseUint(key, 10, strconv.IntSize)
		i, found := index[uint(id)]
		if err != nil || !found {
			continue
		}
		if _, allowed := routes[i].users[name]; !allowed {
			continue
		}
		if v.TX < 0 || v.RX < 0 || v.TX > math.MaxInt64-v.RX-rows[i].Bytes {
			return nil
		}
		rows[i].Bytes += v.TX + v.RX
	}
	rows = slices.DeleteFunc(rows, func(r RouteTraffic) bool { return r.RouteID == 0 })
	return &TrafficSample{CheckedAt: now.UTC(), Routes: rows}
}

func (m *Manager) TrafficSample() *TrafficSample {
	m.mu.Lock()
	defer m.mu.Unlock()
	last := m.traffic
	if last.sample == nil || last.child != m.trafficChildLocked() || time.Since(last.cleared) >= 25*time.Second {
		return nil
	}
	return &TrafficSample{CheckedAt: last.sample.CheckedAt, Routes: slices.Clone(last.sample.Routes)}
}
