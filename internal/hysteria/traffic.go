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
	CheckedAt  time.Time      `json:"checkedAt"`
	IntervalMS int64          `json:"intervalMs,omitempty"`
	Routes     []RouteTraffic `json:"routes"`
}

type RouteTraffic struct {
	RouteID      uint       `json:"routeId"`
	ExitID       uint       `json:"exitId"`
	Bytes        int64      `json:"bytes"`
	LastActiveAt *time.Time `json:"lastActiveAt,omitempty"`
}

type trafficWindow struct {
	child   *os.Process
	cleared time.Time
	sample  *TrafficSample
}

func (m *Manager) currentChildLocked() *os.Process {
	if m.srv == nil {
		return nil
	}
	return m.srv.child.Load()
}

func (m *Manager) trafficChildLocked() *os.Process {
	if m.currentCascade == nil {
		return nil
	}
	return m.currentChildLocked()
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
	elapsed := now.Sub(last.cleared)
	if child != last.child || elapsed < 5*time.Second || elapsed > 15*time.Second {
		return
	}
	m.traffic.sample = routeTraffic(m.currentCascade.routes, usage, now, last.sample)
	if m.traffic.sample != nil {
		m.traffic.sample.IntervalMS = elapsed.Milliseconds()
	}
}

func routeTraffic(routes []localRoute, usage map[string]Traffic, now time.Time, previous *TrafficSample) *TrafficSample {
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
	// A missing route, changed exit or discarded interval breaks the chain.
	if previous != nil {
		for _, prev := range previous.Routes {
			i, ok := index[prev.RouteID]
			if !ok || rows[i].ExitID != prev.ExitID || rows[i].Bytes != 0 {
				continue
			}
			rows[i].LastActiveAt = prev.LastActiveAt
			if prev.Bytes > 0 {
				at := previous.CheckedAt
				rows[i].LastActiveAt = &at
			}
		}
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
	return last.sample.Clone()
}

// Clone makes snapshots safe to share with the agent and the API cache.
func (s *TrafficSample) Clone() *TrafficSample {
	if s == nil {
		return nil
	}
	clone := *s
	clone.Routes = slices.Clone(s.Routes)
	for i, row := range clone.Routes {
		if row.LastActiveAt != nil {
			at := *row.LastActiveAt
			clone.Routes[i].LastActiveAt = &at
		}
	}
	return &clone
}
