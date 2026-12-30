package api

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"hysteria2-web/internal/cluster"
	"hysteria2-web/internal/db"
	"hysteria2-web/internal/hysteria"
	"hysteria2-web/internal/models"
)

func TestServerListRouteTraffic(t *testing.T) {
	d, err := db.Open("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := Server{db: d, registry: cluster.NewRegistry(d)}
	now := time.Now().UTC()
	node := func(name, role string) models.Server {
		t.Helper()
		n := models.Server{Name: name, Role: role, NodeKeyHash: name + "-test", PublicIP: name + ".example",
			Hy2Port: 443, Hy2Version: "v2.14.1", Hy2Running: true, CertSHA256: "pin", LastSeenAt: &now,
			SupportsRoutes: true, CascadeTarget: "@direct"}
		if err := d.Create(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}
	entry, exit := node("entry", models.RoleNode1), node("exit", models.RoleNode2)
	route := models.VPNRoute{Name: "test", EntryID: entry.ID, ExitID: exit.ID}
	if err := d.Create(&route).Error; err != nil {
		t.Fatal(err)
	}
	beat := func(n models.Server, ms int, sample *hysteria.TrafficSample) {
		t.Helper()
		_, err := s.registry.Heartbeat(cluster.HeartbeatRequest{Name: n.Name, KeyHash: n.NodeKeyHash,
			Running: true, SupportsRoutes: true, MainRTTMillis: ms, Traffic: sample})
		if err != nil {
			t.Fatal(err)
		}
	}
	list := func() []serverDTO {
		t.Helper()
		w := httptest.NewRecorder()
		s.handleListServers(w, httptest.NewRequest("GET", "/api/servers", nil))
		var rows []serverDTO
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &rows) != nil || len(rows) != 2 {
			t.Fatalf("unexpected server list, status %d", w.Code)
		}
		return rows
	}
	sample := &hysteria.TrafficSample{CheckedAt: now, Routes: []hysteria.RouteTraffic{{RouteID: route.ID, ExitID: exit.ID, Bytes: 2048}}}
	beat(entry, 13, sample)
	beat(exit, 39, sample)
	rows := list()
	if rows[0].MainRTTMillis != 13 || rows[1].MainRTTMillis != 39 || rows[1].RouteTraffic != nil {
		t.Fatal("incorrect node scope")
	}
	if a := rows[0].RouteTraffic; a == nil || len(a.Routes) != 1 || a.Routes[0].Bytes != 2048 {
		t.Fatalf("missing route counters independent of service checks: %+v", a)
	}
	sample.Routes[0].Bytes = 0
	beat(entry, 13, sample)
	if a := list()[0].RouteTraffic; a == nil || a.Routes[0].Bytes != 0 {
		t.Fatal("a measured idle route must have an explicit zero")
	}
	if err := d.Model(&route).Update("exit_id", 0).Error; err != nil {
		t.Fatal(err)
	}
	if list()[0].RouteTraffic != nil {
		t.Fatal("previous exit counters survived a route change")
	}
	beat(entry, 0, nil)
	if row := list()[0]; row.MainRTTMillis != 0 || row.RouteTraffic != nil {
		t.Fatal("old agent should not report any measurements")
	}
}

func TestRouteTrafficValidation(t *testing.T) {
	now := time.Now()
	paths := map[uint]models.VPNRoute{1: {EntryID: 2, ExitID: 3}}
	running := map[uint]bool{3: true}
	row := hysteria.RouteTraffic{RouteID: 1, ExitID: 3, Bytes: 4}
	measure := func(at time.Time, entry uint, rows ...hysteria.RouteTraffic) *hysteria.TrafficSample {
		return currentTraffic(&hysteria.TrafficSample{CheckedAt: at, Routes: rows}, entry, paths, running, now)
	}
	if measure(now, 2, row) == nil || measure(now, 4, row) != nil || measure(now, 2, row, row) != nil ||
		measure(now.Add(-25*time.Second), 2, row) != nil || measure(now.Add(time.Minute), 2, row) != nil {
		t.Fatal("invalid source, duplicate or stale report")
	}
	running[3] = false
	if measure(now, 2, row) != nil {
		t.Fatal("traffic displayed for disconnected exit")
	}
	running[3] = true
	row.Bytes = -1
	if measure(now, 2, row) != nil {
		t.Fatal("negative byte count accepted")
	}
}
