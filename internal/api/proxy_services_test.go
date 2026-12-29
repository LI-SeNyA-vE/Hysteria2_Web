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
				WebResults: &appproxy.WebResults{YouTube: 46, SiteResults: &appproxy.SiteResults{
					Lenta: 35, Rambler: 0, ChatGPT: 120, Gemini: 155, GitHub: 20}}}}
	}
	web, tg := report("socks5", 1080), report("mtproto", 8443)
	web.Services.TelegramDCs = []int{89, 100, 92, 111, 121}
	web.Services.ExitCountry, web.Services.Gemini, web.Services.ChatGPT = "RU", 0, 0
	web.Services.WebIssues = &appproxy.WebIssues{Gemini: "region", ChatGPT: "denied"}
	otherExit := report("http", 3128)
	otherExit.Services.ExitCountry = "NL"
	tg.Services.WebResults = web.Services.WebResults // Shared path, but MTProto exposes only Telegram.
	tg.Services.Telegram = 0                         // DC2 timed out, but other DCs answered.
	tg.Services.TelegramDCs = []int{1, 0, 45, 0, 10000}
	timeouts := report("mtproto", 8443)
	timeouts.Services.Telegram = 0
	timeouts.Services.TelegramDCs = make([]int, 5)
	beat("other", web)
	if list()[web.ID] != nil {
		t.Fatal("accepted another node's report")
	}
	legacy := report("socks5", 1080)
	legacy.Services = nil
	if err := json.Unmarshal([]byte(`{"telegram":88,"youtube":53,"mail":40,"yandex":-1}`), &legacy.Services); err != nil {
		t.Fatal(err)
	}
	legacy.Services.CheckedAt = now
	invalid := make([]appproxy.Report, 7)
	for i := range invalid {
		invalid[i] = report("socks5", 1080)
	}
	invalid[0].Services = nil // Older agent.
	invalid[1].Services.CheckedAt = now.Add(-4 * time.Minute)
	invalid[2].Services.Telegram = -1
	invalid[3].Services.GitHub = 10001
	invalid[4].State = "busy"
	invalid[5].Revision--
	invalid[6].Services.Lenta = -1
	for _, dcs := range [][]int{
		{0, 100, -1, 0, 0}, {0, 100, 0, 0, 10001}, {0, 99, 0, 0, 0},
		{0, 100, 0, 0}, {0, 100, 0, 0, 0, 0},
	} {
		bad := report("mtproto", 8443)
		bad.Services.TelegramDCs = dcs
		invalid = append(invalid, bad)
	}
	beat("entry", append(invalid, web, otherExit, tg, timeouts, legacy)...)
	rows := list()
	for i, r := range invalid {
		if rows[r.ID] != nil {
			t.Errorf("invalid report %d was displayed", i)
		}
	}
	for id, want := range map[uint]map[string]any{
		web.ID: {
			"telegram": 100.0, "telegramDCs": []any{89.0, 100.0, 92.0, 111.0, 121.0},
			"exitCountry": "RU", "webIssues": map[string]any{"gemini": "region", "chatgpt": "denied"},
			"youtube": 46.0, "lenta": 35.0, "rambler": 0.0, "chatgpt": 0.0, "gemini": 0.0, "github": 20.0,
		},
		otherExit.ID: {
			"telegram": 100.0, "exitCountry": "NL",
			"youtube": 46.0, "lenta": 35.0, "rambler": 0.0, "chatgpt": 120.0, "gemini": 155.0, "github": 20.0,
		},
		tg.ID:       {"telegram": 0.0, "telegramDCs": []any{1.0, 0.0, 45.0, 0.0, 10000.0}},
		timeouts.ID: {"telegram": 0.0, "telegramDCs": []any{0.0, 0.0, 0.0, 0.0, 0.0}},
		legacy.ID:   {"telegram": 88.0, "youtube": 53.0},
	} {
		want["checkedAt"] = now.Format(time.RFC3339Nano)
		if !reflect.DeepEqual(rows[id], want) {
			t.Errorf("proxy %d services = %v, want %v", id, rows[id], want)
		}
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
