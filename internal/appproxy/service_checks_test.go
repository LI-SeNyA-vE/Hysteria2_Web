package appproxy

import (
	"context"
	"encoding/json"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"hysteria2-web/internal/models"
)

func waitChecks(t *testing.T, m *Manager) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		m.mu.Lock()
		running := false
		for _, c := range m.checks {
			running = running || c.running
		}
		m.mu.Unlock()
		if !running {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("checks did not finish")
}

func TestChecksShareOnlyAnActivePath(t *testing.T) {
	now := time.Now()
	m := &Manager{ctx: t.Context(), tasks: map[uint]*task{}}
	endpoint := "127.0.0.1:1081"
	route := func(id, exit uint) string {
		if id == 10 && exit == 2 {
			return endpoint
		}
		return ""
	}
	for i := uint(1); i <= 50; i++ {
		p := models.AppProxy{ID: i, Enabled: true, Kind: "socks5", Port: 1080, RouteID: 10, ExitID: 2}
		if i == 1 || i == 2 {
			p.Kind, p.Port = "mtproto", 8443
		}
		if i == 1 {
			p.RouteID, p.ExitID = 0, 0
		}
		m.tasks[i] = &task{cfg: p, route: route, state: "running"}
	}
	var calls atomic.Int32
	measure := func(ctx context.Context, path probePath, web bool) ServiceResults {
		calls.Add(1)
		s := ServiceResults{CheckedAt: now, Telegram: 14}
		if path.exit == 0 {
			if web || path.endpoint != "" {
				t.Error("web test scheduled on Telegram-only path")
			}
			return s
		}
		if path.endpoint != endpoint || !web {
			t.Error("wrong SOCKS route or targets")
		}
		s.Telegram = 94
		s.WebResults = &WebResults{YouTube: 97, SiteResults: &SiteResults{Lenta: 19, Rambler: 0, ChatGPT: 46, Gemini: 89, GitHub: 25}}
		return s
	}
	schedule := func(round int64, delay time.Duration, want int32) {
		t.Helper()
		m.scheduleChecks(round, now.Add(delay), measure)
		waitChecks(t, m)
		if calls.Load() != want {
			t.Fatalf("measured %d paths, want %d", calls.Load(), want)
		}
	}
	schedule(0, 0, 2)
	schedule(0, time.Minute, 2)
	data, err := json.Marshal(m.Reports())
	var reports []Report
	if err != nil || json.Unmarshal(data, &reports) != nil || len(reports) != 50 {
		t.Fatal("invalid reports")
	}
	for _, r := range reports {
		if r.Used != 0 || r.Services == nil || r.State != "running" {
			t.Fatalf("unexpected report: %+v", r)
		}
		if r.ID <= 2 && (r.Services.WebResults != nil || r.TelegramStatus != "idle") {
			t.Fatal("web or customer activity reported for Telegram")
		}
		if r.ID == 1 && r.Services.Telegram != 14 || r.ID != 1 && r.Services.Telegram != 94 {
			t.Fatal("wrong Telegram result")
		}
		if r.ID > 2 && (r.Services.WebResults == nil || r.Services.SiteResults == nil ||
			r.Services.Rambler != 0 || r.Services.YouTube != 97 || r.Services.Lenta != 19 ||
			r.Services.ChatGPT != 46 || r.Services.Gemini != 89 || r.Services.GitHub != 25) {
			t.Fatal("web results missing")
		}
	}
	schedule(1, time.Minute, 4)
	schedule(1, 2*time.Minute, 6)
	endpoint = ""
	schedule(1, 0, 6)
	for _, r := range m.Reports() {
		if r.ID > 1 && (r.State != "route" || r.Services != nil) {
			t.Fatal("missing route fell back to direct")
		}
	}
	endpoint = "127.0.0.1:1082"
	schedule(1, 0, 7)
	m.tasks[1].state = "disabled"
	schedule(1, 0, 7)
	if len(m.checks) != 1 {
		t.Fatal("inactive path still scheduled")
	}
}

func TestServiceRefreshCancelsPreviousRound(t *testing.T) {
	now := time.Now()
	m := &Manager{ctx: t.Context(), tasks: map[uint]*task{
		1: {cfg: models.AppProxy{Enabled: true, Kind: "mtproto"}, state: "running"},
	}}
	started, stopped := make(chan struct{}), make(chan struct{})
	m.scheduleChecks(0, now, func(ctx context.Context, _ probePath, _ bool) ServiceResults {
		close(started)
		<-ctx.Done()
		close(stopped)
		return ServiceResults{CheckedAt: now, Telegram: 33}
	})
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("first round never started")
	}
	m.scheduleChecks(1, now, func(context.Context, probePath, bool) ServiceResults {
		return ServiceResults{CheckedAt: now, Telegram: 12}
	})
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("older round still running")
	}
	waitChecks(t, m)
	if r := m.Reports()[0]; r.ServiceRound != 1 || r.Services == nil || r.Services.Telegram != 12 {
		t.Fatalf("stale result %+v", r)
	}
}

func TestTelegramProbeRequiresReplyAndHonorsDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	deadline, _ := ctx.Deadline()
	client, peer := net.Pipe()
	defer peer.Close()
	ms := probeTelegram(ctx, func(context.Context, string, string) (net.Conn, error) {
		return client, nil
	})
	if ms != 0 || time.Until(deadline) > time.Millisecond {
		t.Fatal("accepted a silent connection")
	}
}

func TestServiceCheckUsesCascade(t *testing.T) {
	ln := loopbackListener(t)
	got := make(chan bool, 1)
	go func() {
		c, err := ln.Accept()
		if err == nil {
			c.Close()
		}
		got <- err == nil
	}()
	results := measurePath(t.Context(), probePath{route: 5, exit: 2, endpoint: ln.Addr().String()}, false)
	select {
	case ok := <-got:
		if !ok || results.Telegram != 0 || results.WebResults != nil || results.CheckedAt.IsZero() {
			t.Fatal("unavailable cascade reported a response")
		}
	case <-time.After(time.Second):
		t.Fatal("probe did not dial selected SOCKS listener")
	}
}
