package cluster

import (
	"time"

	"hysteria2-web/internal/hysteria"
	"hysteria2-web/internal/models"
)

type nodeMetrics struct {
	received    time.Time
	rtt         int
	traffic     *hysteria.TrafficSample
	exitTraffic *hysteria.ExitTraffic
}

func freshTraffic(checkedAt, now time.Time) bool {
	age := now.Sub(checkedAt)
	return age >= -15*time.Second && age < 25*time.Second
}

// Older agents provide the byte count without the observation interval.
// Keep the volume usable, but only expose durations accepted by the collector.
func trafficInterval(ms int64) int64 {
	if ms < 5000 || ms > 15000 {
		return 0
	}
	return ms
}

// A port-check reply is a second POST in the same round, without new counters.
func (c *serviceCache) storeMetrics(server models.Server, req HeartbeatRequest, now time.Time) {
	if req.PortResult != nil {
		return
	}
	next := nodeMetrics{received: now}
	if req.MainRTTMillis > 0 && req.MainRTTMillis <= 15000 {
		next.rtt = req.MainRTTMillis
	}
	if server.Role == models.RoleNode1 && req.Running && req.SupportsRoutes && req.Traffic != nil && freshTraffic(req.Traffic.CheckedAt, now) {
		next.traffic = req.Traffic.Clone()
		next.traffic.IntervalMS = trafficInterval(next.traffic.IntervalMS)
	}
	if server.Role == models.RoleNode2 && req.Running && req.ExitTraffic != nil {
		sample := *req.ExitTraffic
		if freshTraffic(sample.CheckedAt, now) && sample.Bytes >= 0 && sample.Bytes < 1<<53 {
			sample.IntervalMS = trafficInterval(sample.IntervalMS)
			next.exitTraffic = &sample
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.metrics == nil {
		c.metrics = make(map[uint]nodeMetrics)
	}
	if !c.metrics[server.ID].received.After(now) {
		c.metrics[server.ID] = next
	}
}

// NodeMetrics returns the last immutable sample, scoped to this authenticated
// server. A new heartbeat with no sample invalidates the previous reading.
func (r *Registry) NodeMetrics(id uint, now time.Time) (int, *hysteria.TrafficSample, *hysteria.ExitTraffic) {
	r.services.mu.RLock()
	m := r.services.metrics[id]
	r.services.mu.RUnlock()
	if age := now.Sub(m.received); age < 0 || age >= 25*time.Second {
		return 0, nil, nil
	}
	if m.exitTraffic != nil && !freshTraffic(m.exitTraffic.CheckedAt, now) {
		m.exitTraffic = nil
	}
	return m.rtt, m.traffic, m.exitTraffic
}
