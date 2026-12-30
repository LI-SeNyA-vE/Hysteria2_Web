package cluster

import (
	"testing"
	"time"

	"hysteria2-web/internal/hysteria"
	"hysteria2-web/internal/models"
)

func TestLatestNodeMetrics(t *testing.T) {
	var r Registry
	node := models.Server{ID: 2, Role: models.RoleNode1}
	now := time.Now()
	sample := &hysteria.TrafficSample{CheckedAt: now, Routes: []hysteria.RouteTraffic{{RouteID: 4, ExitID: 3, Bytes: 81}}}
	req := HeartbeatRequest{MainRTTMillis: 28, Traffic: sample, Running: true, SupportsRoutes: true}
	store := func(req HeartbeatRequest, offset time.Duration) {
		r.services.storeMetrics(node, req, now.Add(offset))
	}
	store(req, 0)
	store(HeartbeatRequest{PortResult: &PortProbe{}}, time.Second)
	sample.Routes[0].Bytes = 100
	if ms, got := r.NodeMetrics(node.ID, now.Add(10*time.Second)); ms != 28 || got == nil || got.Routes[0].Bytes != 81 {
		t.Fatalf("follow-up POST overwrote counters: %d %+v", ms, got)
	}
	if ms, got := r.NodeMetrics(node.ID, now.Add(25*time.Second)); ms != 0 || got != nil {
		t.Fatal("stale sample still visible")
	}
	store(HeartbeatRequest{}, 10*time.Second)
	store(req, 0)
	if ms, got := r.NodeMetrics(node.ID, now.Add(11*time.Second)); ms != 0 || got != nil {
		t.Fatal("old sample survived an empty report")
	}
	req.MainRTTMillis = -1
	req.Running = false
	store(req, 12*time.Second)
	if ms, got := r.NodeMetrics(node.ID, now.Add(12*time.Second)); ms != 0 || got != nil {
		t.Fatal("stopped VPN or invalid latency accepted")
	}
	node.Role = models.RoleNode2
	req.MainRTTMillis, req.Running = 34, true
	store(req, 14*time.Second)
	if ms, got := r.NodeMetrics(node.ID, now.Add(14*time.Second)); ms != 34 || got != nil {
		t.Fatal("an exit can report RTT but cannot attribute usage to VPN routes")
	}
}
