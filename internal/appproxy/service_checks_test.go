package appproxy

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/9seconds/mtg/v2/essentials"
	"hysteria2-web/internal/hyconfig"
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
		s := ServiceResults{CheckedAt: now, Telegram: 14, TelegramDCs: []int{9, 14, 11, 0, 7}}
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
		s.TelegramDCs = []int{82, 94, 0, 56, 73}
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
		want := []int{82, 94, 0, 56, 73}
		if r.ID == 1 {
			want = []int{9, 14, 11, 0, 7}
		}
		if r.Services.Telegram != want[1] || !slices.Equal(r.Services.TelegramDCs, want) {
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
	ms := probeTelegram(ctx, 2, func(context.Context, string, string) (net.Conn, error) {
		return client, nil
	})
	if ms != 0 || time.Until(deadline) > time.Millisecond {
		t.Fatal("accepted a silent connection")
	}
}

func TestServiceCheckUsesCascade(t *testing.T) {
	t.Run("subscription", func(t *testing.T) { checkCascadeProbe(t, 5) })
	t.Run("single-link", func(t *testing.T) { checkCascadeProbe(t, 0) })
}

func checkCascadeProbe(t *testing.T, route uint) {
	ln := loopbackListener(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	ln.(*net.TCPListener).SetDeadline(deadline)
	got := make(chan ServiceResults, 1)
	go func() {
		got <- measurePath(ctx, probePath{route: route, exit: 2, endpoint: ln.Addr().String()}, false)
	}()
	// Withhold all SOCKS replies until every DC has been requested. This
	// catches sequential checks, duplicate addresses and direct fallbacks.
	var conns []net.Conn
	want := make(map[string]bool)
	for dc := 1; dc <= 5; dc++ {
		want[essentials.TelegramCoreAddresses[dc][0]] = true
	}
	for range 5 {
		c, err := ln.Accept()
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(deadline)
		var greeting [3]byte
		if _, err := io.ReadFull(c, greeting[:]); err != nil || greeting != [3]byte{5, 1, 0} {
			t.Fatalf("invalid SOCKS greeting %v: %v", greeting, err)
		}
		if _, err := c.Write([]byte{5, 0}); err != nil {
			t.Fatal(err)
		}
		var req [10]byte
		if _, err := io.ReadFull(c, req[:]); err != nil || [4]byte(req[:4]) != [4]byte{5, 1, 0, 1} || req[8] != 1 || req[9] != 187 {
			t.Fatalf("invalid SOCKS CONNECT %v: %v", req, err)
		}
		addr := net.JoinHostPort(net.IP(req[4:8]).String(), "443")
		if !want[addr] {
			t.Fatalf("unexpected or repeated Telegram address %q", addr)
		}
		delete(want, addr)
		conns = append(conns, c)
	}
	for _, c := range conns {
		c.Close()
	}
	results := <-got
	if results.Telegram != 0 || !slices.Equal(results.TelegramDCs, []int{0, 0, 0, 0, 0}) ||
		results.WebResults != nil || results.CheckedAt.IsZero() {
		t.Fatalf("unexpected cascade result: %+v", results)
	}
}

func TestVPNRouteChecksShareProbesAndFollowAppliedPaths(t *testing.T) {
	const endpoint = "127.0.0.1:1080"
	now := time.Now()
	m := &Manager{ctx: t.Context()}
	routes := []hyconfig.ServiceRoute{
		{ExitID: 2, Endpoint: endpoint},
		{RouteID: 10},
		{RouteID: 11, ExitID: 2, Endpoint: endpoint},
		{RouteID: 12, ExitID: 3, Endpoint: "127.0.0.1:30001"},
		{RouteID: 13, ExitID: 4}, // unavailable, must not inherit direct results
	}
	m.SetServiceRoutes(func() []hyconfig.ServiceRoute { return routes })
	var calls atomic.Int32
	measure := func(_ context.Context, path probePath, web bool) ServiceResults {
		calls.Add(1)
		if !web || (path.exit == 0) != (path.endpoint == "") {
			t.Error("incomplete or misdirected VPN check")
		}
		return ServiceResults{CheckedAt: now, TelegramDCs: make([]int, 5),
			WebResults: &WebResults{YouTube: int(path.exit) + 1, SiteResults: &SiteResults{}}}
	}
	m.scheduleChecks(7, now, measure)
	waitChecks(t, m)
	reports := m.RouteReports()
	if len(reports) != 4 || calls.Load() != 3 {
		t.Fatalf("without proxies: %d reports from %d probes", len(reports), calls.Load())
	}
	for i, r := range reports {
		if r.RouteID != routes[i].RouteID || r.ExitID != routes[i].ExitID ||
			r.ServiceRound != 7 || r.Services.YouTube != int(r.ExitID)+1 {
			t.Fatalf("wrong path or batch %+v", r)
		}
	}
	m.tasks = map[uint]*task{1: {
		cfg:   models.AppProxy{Enabled: true, Kind: "mtproto", RouteID: 11, ExitID: 2},
		route: func(uint, uint) string { return endpoint }, state: "running",
	}}
	m.scheduleChecks(7, now, measure)
	waitChecks(t, m)
	if p := m.Reports()[0]; calls.Load() != 3 || p.Used != 0 || p.Services == nil || p.Services.WebResults != nil {
		t.Fatal("proxy should reuse the VPN check without web results or metering")
	}
	routes = []hyconfig.ServiceRoute{{RouteID: 11, ExitID: 2, Endpoint: "127.0.0.1:30002"}}
	if len(m.RouteReports()) != 0 {
		t.Fatal("reported stale data after listener changed")
	}
	routes = nil
	m.tasks = nil
	m.scheduleChecks(7, now, measure)
	if len(m.checks) != 0 || len(m.RouteReports()) != 0 {
		t.Fatal("kept measurements for stopped paths")
	}
}

func TestVPNRouteFailureEvictsOnlyAffectedPath(t *testing.T) {
	now := time.Now()
	m := &Manager{ctx: t.Context()}
	cfg := hyconfig.ServiceRoute{RouteID: 4, ExitID: 3, Endpoint: "127.0.0.1:31001"}
	active := cfg
	m.SetServiceRoutes(func() []hyconfig.ServiceRoute {
		return []hyconfig.ServiceRoute{{RouteID: 1}, active, {RouteID: 5, ExitID: 3, Endpoint: "127.0.0.1:31002"}}
	})
	var calls atomic.Int32
	measure := func(_ context.Context, p probePath, _ bool) ServiceResults {
		calls.Add(1)
		if p.exit != 0 && p.endpoint == "" {
			t.Error("attempted to check a broken tunnel directly")
		}
		return ServiceResults{CheckedAt: now, Telegram: 10}
	}
	m.scheduleChecks(7, now, measure)
	waitChecks(t, m)
	if len(m.RouteReports()) != 3 || calls.Load() != 3 {
		t.Fatal("expected three measured routes")
	}
	active.Endpoint, active.TunnelState = "", hyconfig.TunnelFailed
	got := m.RouteReports()
	if len(got) != 3 || got[0].Services == nil || got[2].Services == nil ||
		got[1] != (RouteReport{RouteID: 4, ExitID: 3, TunnelState: hyconfig.TunnelFailed}) {
		t.Fatalf("incorrect tunnel failure: %+v", got)
	}
	active = cfg
	if len(m.RouteReports()) != 2 {
		t.Fatal("reused old success after a fast reconnect on the same address")
	}
	active.Endpoint, active.TunnelState = "", hyconfig.TunnelConnecting
	m.scheduleChecks(7, now, measure)
	waitChecks(t, m)
	if got = m.RouteReports(); len(got) != 3 || got[1].TunnelState != hyconfig.TunnelConnecting || calls.Load() != 3 {
		t.Fatal("a pending tunnel should not be probed")
	}
	active = cfg
	m.scheduleChecks(7, now, measure)
	waitChecks(t, m)
	if got = m.RouteReports(); len(got) != 3 || got[1].Services == nil || got[1].TunnelState != "" || calls.Load() != 4 {
		t.Fatal("recovery requires a new measurement of only the affected route")
	}
}

func TestTelegramAvailabilityTracksEachDC(t *testing.T) {
	base := ServiceResults{Telegram: 14, TelegramDCs: []int{9, 14, 11, 0, 7}}
	same := ServiceResults{Telegram: 20, TelegramDCs: []int{1, 20, 2, 0, 80}}
	changed := ServiceResults{Telegram: 14, TelegramDCs: []int{9, 14, 0, 11, 7}}
	if base.availability() != same.availability() || base.availability() == changed.availability() {
		t.Fatal("DC changes must be visible even when the number of replies is the same")
	}
}
