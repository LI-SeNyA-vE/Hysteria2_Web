package api

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"hysteria2-web/internal/appproxy"
	"hysteria2-web/internal/cluster"
	"hysteria2-web/internal/db"
	"hysteria2-web/internal/hyconfig"
	"hysteria2-web/internal/models"
)

func TestVPNRouteServiceReports(t *testing.T) {
	d, err := db.Open("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := Server{db: d, registry: cluster.NewRegistry(d)}
	now := time.Now().UTC()
	server := func(name, role string) models.Server {
		t.Helper()
		seen := now
		n := models.Server{Name: name, Role: role, NodeKeyHash: "private-" + name, PublicIP: name + ".example",
			Hy2Port: 443, Hy2Version: "v2.14.1", Hy2Running: true, CertSHA256: "pin", LastSeenAt: &seen,
			SupportsRoutes: true, SupportsProxies: true, CascadeTarget: "@direct"}
		if err := d.Create(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}
	entry, other := server("entry", models.RoleNode1), server("other", models.RoleNode1)
	west, east := server("west", models.RoleNode2), server("east", models.RoleNode2)
	path := models.VPNRoute{Name: "via west", EntryID: entry.ID, ExitID: west.ID}
	if err := d.Create(&path).Error; err != nil {
		t.Fatal(err)
	}
	update := func(row any, column string, value any) {
		t.Helper()
		if err := d.Model(row).Update(column, value).Error; err != nil {
			t.Fatal(err)
		}
	}
	beat := func(n models.Server, reports ...appproxy.RouteReport) int64 {
		t.Helper()
		cfg, err := s.registry.Heartbeat(cluster.HeartbeatRequest{Name: n.Name, KeyHash: n.NodeKeyHash,
			Running: true, Hy2Version: n.Hy2Version, SupportsRoutes: true, SupportsProxies: true,
			SharedProxies: true, RouteReports: reports})
		if err != nil {
			t.Fatal(err)
		}
		return cfg.ServiceRound
	}
	report := func(route, exit uint, ms int) appproxy.RouteReport {
		return appproxy.RouteReport{RouteID: route, ExitID: exit, Services: &appproxy.ServiceResults{
			CheckedAt: now, Telegram: ms, TelegramDCs: []int{0, ms, 21, 54, 60},
			WebResults: &appproxy.WebResults{YouTube: 46, SiteResults: &appproxy.SiteResults{
				Lenta: 35, Rambler: 0, ChatGPT: 120, Gemini: 155, GitHub: 20}}}}
	}
	expect := func(want ...appproxy.RouteReport) {
		t.Helper()
		w := httptest.NewRecorder()
		s.handleListServers(w, httptest.NewRequest("GET", "/api/servers", nil))
		var rows []struct {
			ID          uint
			RouteChecks []appproxy.RouteReport
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &rows) != nil || len(rows) != 4 {
			t.Fatalf("invalid server list, status %d", w.Code)
		}
		body := w.Body.String()
		if strings.Contains(body, "serviceRound") || strings.Contains(body, "private-") {
			t.Fatal("internal round or node credentials in server list")
		}
		if len(want) > 0 {
			for _, field := range []string{`"routeChecks"`, `"routeId"`, `"exitId"`} {
				if !strings.Contains(body, field) {
					t.Fatalf("missing JSON field %s", field)
				}
			}
		}
		type key struct {
			server, route, exit uint
			state               string
		}
		got, expected := map[key]*appproxy.ServiceResults{}, map[key]*appproxy.ServiceResults{}
		for _, row := range rows {
			for _, r := range row.RouteChecks {
				k := key{row.ID, r.RouteID, r.ExitID, r.TunnelState}
				if _, exists := got[k]; exists {
					t.Fatalf("duplicate route check %v", k)
				}
				got[k] = r.Services
			}
		}
		states := 0
		for _, r := range want {
			expected[key{entry.ID, r.RouteID, r.ExitID, r.TunnelState}] = r.Services
			if r.TunnelState != "" {
				states++
			}
		}
		if strings.Count(body, `"tunnelState"`) != states || strings.Count(body, `"services"`) != len(want)-states {
			t.Fatal("expected exactly one of tunnelState or services per route check")
		}
		if !reflect.DeepEqual(got, expected) {
			t.Fatalf("route checks %v, want %v", got, expected)
		}
	}

	link, vpn := report(0, 0, 21), report(path.ID, west.ID, 82)
	link.Services.ExitCountry, link.Services.Gemini = "RU", 0
	link.Services.WebIssues = &appproxy.WebIssues{Gemini: "region", Rambler: "denied"}
	vpn.Services.ExitCountry = "NL"
	beat(other, vpn)
	expect()
	tunnel := appproxy.RouteReport{RouteID: path.ID, ExitID: west.ID, TunnelState: hyconfig.TunnelConnecting}
	beat(other, tunnel)
	expect()
	beat(entry, tunnel, link)
	expect(tunnel, link)
	tunnel.TunnelState = hyconfig.TunnelFailed
	beat(entry, tunnel)
	expect(tunnel)
	update(&west, "hy2_running", false)
	expect()
	update(&west, "hy2_running", true)
	beat(entry, vpn, link)
	expect(link, vpn)
	legacy := report(path.ID, west.ID, 82) // Full measurements before country and issue reporting.
	beat(entry, legacy)
	expect(legacy)
	beat(entry) // An older agent sends no reports.
	expect()
	for _, corrupt := range []func(*appproxy.ServiceResults){
		func(r *appproxy.ServiceResults) { r.CheckedAt = now.Add(-4 * time.Minute) },
		func(r *appproxy.ServiceResults) { r.WebResults = nil },
		func(r *appproxy.ServiceResults) { r.SiteResults = nil },
		func(r *appproxy.ServiceResults) { r.TelegramDCs = nil },
		func(r *appproxy.ServiceResults) { r.TelegramDCs[1]++ },
		func(r *appproxy.ServiceResults) { r.Gemini = 10001 },
	} {
		bad := report(path.ID, west.ID, 15)
		corrupt(bad.Services)
		beat(entry, bad, link)
		expect(link)
	}

	// A cached response must still match both live servers and the current VPN route.
	for _, n := range []*models.Server{&entry, &west} {
		beat(entry, vpn)
		expect(vpn)
		update(n, "hy2_running", false)
		expect()
		update(n, "hy2_running", true)
		beat(entry, vpn)
		update(n, "last_seen_at", now.Add(-2*time.Minute))
		expect()
		update(n, "last_seen_at", now)
	}
	beat(entry, vpn)
	update(&path, "exit_id", east.ID)
	expect()
	beat(entry, tunnel)
	expect()
	changed := report(path.ID, east.ID, 99)
	beat(entry, changed)
	expect(changed)
	if err := d.Delete(&path).Error; err != nil {
		t.Fatal(err)
	}
	expect()

	// An automatic link chooses the first exit, or direct if it is unconfigured.
	update(&entry, "cascade_target", "")
	auto := report(0, west.ID, 42)
	beat(entry, auto)
	expect(auto)
	update(&west, "cert_sha256", "")
	expect()
	beat(entry, link)
	expect(link)
	update(&entry, "cascade_target", "missing")
	beat(entry, link)
	expect()
	update(&entry, "cascade_target", east.Name)
	tunnel.RouteID, tunnel.ExitID = 0, east.ID
	beat(entry, tunnel)
	expect(tunnel)
	update(&entry, "cascade_target", "@direct")
	expect()
	update(&entry, "cascade_target", east.Name)
	pinned := report(0, east.ID, 52)
	beat(entry, pinned)
	expect(pinned)

	w := httptest.NewRecorder()
	s.refreshVPNRoutes(w, httptest.NewRequest("POST", "/api/vpn-routes/refresh", nil))
	if w.Code != 204 {
		t.Fatalf("refresh status %d", w.Code)
	}
	expect()
	pinned.ServiceRound = beat(entry, pinned)
	if pinned.ServiceRound <= 0 {
		t.Fatal("refresh did not request new measurements")
	}
	expect()
	pinned.Services.CheckedAt = time.Now().UTC()
	beat(entry, pinned)
	expect(pinned)
}
