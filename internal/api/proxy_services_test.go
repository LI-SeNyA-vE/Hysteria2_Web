package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hysteria2-web/internal/appproxy"
	"hysteria2-web/internal/cluster"
	"hysteria2-web/internal/db"
	"hysteria2-web/internal/models"
)

func TestProxyServiceReports(t *testing.T) {
	d, err := db.Open("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := Server{db: d, registry: cluster.NewRegistry(d)}
	for _, name := range []string{"entry", "other"} {
		n := models.Server{Name: name, NodeKeyHash: name, Role: models.RoleNode1, PublicIP: "192.0.2.1"}
		if err := d.Create(&n).Error; err != nil {
			t.Fatal(err)
		}
	}
	beat := func(name string, reports ...appproxy.Report) int64 {
		t.Helper()
		cfg, err := s.registry.Heartbeat(cluster.HeartbeatRequest{Name: name, KeyHash: name,
			SupportsProxies: true, SharedProxies: true, ProxyReports: reports})
		if err != nil {
			t.Fatal(err)
		}
		return cfg.ServiceRound
	}
	list := func() map[uint]map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		s.listProxies(w, httptest.NewRequest("GET", "/api/proxies", nil))
		var rows []struct {
			ID       uint
			Services map[string]any
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &rows) != nil || len(rows) == 0 {
			t.Fatalf("invalid proxy list, status %d", w.Code)
		}
		if strings.Contains(w.Body.String(), "private-login") || strings.Contains(w.Body.String(), "private-key") {
			t.Fatal("proxy credentials in list")
		}
		out := make(map[uint]map[string]any)
		for _, row := range rows {
			out[row.ID] = row.Services
		}
		return out
	}
	now := time.Now().UTC()
	report := func(kind string, port int) appproxy.Report {
		t.Helper()
		p := models.AppProxy{ServerID: 1, Kind: kind, Port: port, Enabled: true, Revision: 2,
			Login: "private-login", Secret: "private-key", Reported: &now, State: "running"}
		if err := d.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
		return appproxy.Report{ID: p.ID, Port: p.Port, Revision: p.Revision, State: "running",
			Services: &appproxy.ServiceResults{CheckedAt: now, Telegram: 100,
				WebResults: &appproxy.WebResults{Yandex: 35, Mail: 0, YouTube: 46}}}
	}
	web, tg := report("socks5", 1080), report("mtproto", 8443)
	beat("other", web)
	if list()[web.ID] != nil {
		t.Fatal("accepted another node's report")
	}
	invalid := make([]appproxy.Report, 6)
	for i := range invalid {
		invalid[i] = report("socks5", 1080)
	}
	invalid[0].Services = nil // Older agent.
	invalid[1].Services.CheckedAt = now.Add(-4 * time.Minute)
	invalid[2].Services.Telegram = -1
	invalid[3].Services.WebResults.Mail = 10001
	invalid[4].State = "busy"
	invalid[5].Revision--
	beat("entry", append(invalid, web, tg)...)
	rows := list()
	for i, r := range invalid {
		if rows[r.ID] != nil {
			t.Errorf("invalid report %d was displayed", i)
		}
	}
	if v := rows[web.ID]; v["checkedAt"] == nil || v["telegram"] != 100.0 || v["yandex"] != 35.0 || v["mail"] != 0.0 || v["youtube"] != 46.0 {
		t.Fatalf("missing service or zero latency value: %v", v)
	}
	if v := rows[tg.ID]; len(v) != 2 || v["checkedAt"] == nil || v["telegram"] != 100.0 {
		t.Fatalf("expected only Telegram for MTProto: %v", v)
	}

	w := httptest.NewRecorder()
	s.refreshProxies(w, httptest.NewRequest("POST", "/api/proxies/refresh", nil))
	if w.Code != 204 || list()[web.ID] != nil {
		t.Fatal("manual refresh did not invalidate the sample")
	}
	web.ServiceRound = beat("entry", web)
	if web.ServiceRound <= 0 || list()[web.ID] != nil {
		t.Fatal("late sample from before refresh was accepted")
	}
	web.Services.CheckedAt = time.Now().UTC()
	beat("entry", web)
	if list()[web.ID]["telegram"] != 100.0 {
		t.Fatal("fresh result not visible")
	}
}
