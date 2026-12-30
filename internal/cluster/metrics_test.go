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
	lastActive := now.Add(-time.Minute)
	sample := &hysteria.TrafficSample{CheckedAt: now, Routes: []hysteria.RouteTraffic{{RouteID: 4, ExitID: 3, Bytes: 81, LastActiveAt: &lastActive}}}
	req := HeartbeatRequest{MainRTTMillis: 28, Traffic: sample, Running: true, SupportsRoutes: true}
	store := func(req HeartbeatRequest, offset time.Duration) {
		r.services.storeMetrics(node, req, now.Add(offset))
	}
	store(req, 0)
	store(HeartbeatRequest{PortResult: &PortProbe{}}, time.Second)
	sample.Routes[0].Bytes = 100
	lastActive = time.Time{}
	if ms, got, _ := r.NodeMetrics(node.ID, now.Add(10*time.Second)); ms != 28 || got == nil || got.Routes[0].Bytes != 81 ||
		got.Routes[0].LastActiveAt == nil || !got.Routes[0].LastActiveAt.Equal(now.Add(-time.Minute)) {
		t.Fatalf("follow-up POST overwrote counters: %d %+v", ms, got)
	}
	if ms, got, _ := r.NodeMetrics(node.ID, now.Add(25*time.Second)); ms != 0 || got != nil {
		t.Fatal("stale sample still visible")
	}
	store(HeartbeatRequest{}, 10*time.Second)
	store(req, 0)
	if ms, got, _ := r.NodeMetrics(node.ID, now.Add(11*time.Second)); ms != 0 || got != nil {
		t.Fatal("old sample survived an empty report")
	}
	req.MainRTTMillis = -1
	req.Running = false
	store(req, 12*time.Second)
	if ms, got, _ := r.NodeMetrics(node.ID, now.Add(12*time.Second)); ms != 0 || got != nil {
		t.Fatal("stopped VPN or invalid latency accepted")
	}
	node.Role = models.RoleNode2
	req.MainRTTMillis, req.Running = 34, true
	store(req, 14*time.Second)
	if ms, got, _ := r.NodeMetrics(node.ID, now.Add(14*time.Second)); ms != 34 || got != nil {
		t.Fatal("an exit can report RTT but cannot attribute usage to VPN routes")
	}
}

func TestAgentTrafficIntervals(t *testing.T) {
	var r Registry
	now := time.Now()
	for _, tc := range []struct{ sent, want int64 }{
		{0, 0}, {-1, 0}, {4999, 0}, {5000, 5000}, {8851, 8851}, {15000, 15000}, {15001, 0},
	} {
		req := HeartbeatRequest{
			Running: true, SupportsRoutes: true,
			Traffic:     &hysteria.TrafficSample{CheckedAt: now, IntervalMS: tc.sent, Routes: []hysteria.RouteTraffic{{RouteID: 2, Bytes: 25}}},
			ExitTraffic: &hysteria.ExitTraffic{CheckedAt: now, IntervalMS: tc.sent, Bytes: 40},
		}
		r.services.storeMetrics(models.Server{ID: 1, Role: models.RoleNode1}, req, now)
		r.services.storeMetrics(models.Server{ID: 2, Role: models.RoleNode2}, req, now)
		_, entry, _ := r.NodeMetrics(1, now)
		_, _, exit := r.NodeMetrics(2, now)
		if entry == nil || entry.IntervalMS != tc.want || entry.Routes[0].Bytes != 25 ||
			exit == nil || exit.IntervalMS != tc.want || exit.Bytes != 40 {
			t.Fatalf("interval %d ms: entry=%+v exit=%+v", tc.sent, entry, exit)
		}
	}
}

func TestExitTrafficValidation(t *testing.T) {
	now := time.Now().UTC()
	node := models.Server{ID: 3, Role: models.RoleNode2}
	var r Registry
	save := func(role string, running bool, at time.Time, bytes int64) *hysteria.ExitTraffic {
		t.Helper()
		srv := models.Server{ID: node.ID, Role: role}
		sample := &hysteria.ExitTraffic{CheckedAt: at, Bytes: bytes}
		r.services.storeMetrics(srv, HeartbeatRequest{Running: running, ExitTraffic: sample}, now)
		sample.Bytes = 123 // The cached sample must not alias the request.
		_, _, exit := r.NodeMetrics(srv.ID, now)
		return exit
	}
	for _, size := range []int64{0, 1, 1<<53 - 1} {
		if got := save(node.Role, true, now, size); got == nil || got.Bytes != size {
			t.Fatalf("unexpected exit reading for %d: %+v", size, got)
		}
	}
	for _, size := range []int64{-1, 1 << 53} {
		if save(node.Role, true, now, size) != nil {
			t.Fatalf("unsafe byte count %d", size)
		}
	}
	if save(models.RoleNode1, true, now, 0) != nil || save(node.Role, false, now, 0) != nil ||
		save(node.Role, true, now.Add(16*time.Second), 0) != nil || save(node.Role, true, now.Add(-25*time.Second), 0) != nil {
		t.Fatal("invalid source, state or timestamp accepted")
	}
	save(node.Role, true, now.Add(-20*time.Second), 64)
	r.services.storeMetrics(node, HeartbeatRequest{PortResult: &PortProbe{}}, now.Add(time.Second))
	if _, _, got := r.NodeMetrics(node.ID, now.Add(time.Second)); got == nil || got.Bytes != 64 {
		t.Fatal("follow-up POST overwrote exit traffic")
	}
	if _, _, got := r.NodeMetrics(node.ID, now.Add(5*time.Second)); got != nil {
		t.Fatal("expired measurement survived a recent heartbeat")
	}
	save(node.Role, true, now, 64)
	r.services.storeMetrics(node, HeartbeatRequest{Running: true}, now.Add(time.Second))
	if _, _, got := r.NodeMetrics(node.ID, now.Add(time.Second)); got != nil {
		t.Fatal("empty report did not clear exit traffic")
	}
}
