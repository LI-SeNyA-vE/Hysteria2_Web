package hysteria

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func trafficManager() *Manager {
	m := &Manager{statsAddr: "127.0.0.1:9999", srv: &supervisor{}, currentCascade: &outboundCfg{routes: []localRoute{
		{id: 11, exit: 4, users: map[string]string{"vpnpath_11_1": "key", "vpnpath_11_2": "key"}},
		{id: 12, exit: 8}, // proxy only
		{id: 13, users: map[string]string{"vpnpath_13_1": "key"}},
	}}}
	m.srv.child.Store(&os.Process{Pid: 7})
	return m
}

type trafficTransport func(*http.Request) (*http.Response, error)

func (f trafficTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestReadTrafficSharesOneClear(t *testing.T) {
	m := trafficManager()
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	body := `{"vpnpath_11_1":{"tx":6,"rx":2},"vpnpath_11_2":{"tx":1,"rx":5},"vpnpath_11_3":{"tx":20},"vpnpath_12_1":{"rx":25},"single":{"rx":42}}`
	calls := 0
	http.DefaultTransport = trafficTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.RequestURI() != "/traffic?clear=1" || req.Header.Get("Authorization") != "demo" {
			t.Fatal("wrong stats request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	m.recordTraffic(m.srv.child.Load(), map[string]Traffic{}, time.Now().Add(-10*time.Second))
	usage := m.ReadTraffic("demo")
	if calls != 1 || len(usage) != 5 || usage["single"].RX != 42 || usage["vpnpath_11_1"].TX != 6 {
		t.Fatal("route metrics changed accounting or read the counters twice")
	}
	want := []RouteTraffic{{RouteID: 11, ExitID: 4, Bytes: 14}, {RouteID: 13}}
	sample := m.TrafficSample()
	if sample == nil || !slices.Equal(sample.Routes, want) {
		t.Fatalf("got %+v, want %+v", sample, want)
	}
	data, err := json.Marshal(sample)
	if err != nil || strings.Contains(string(data), "vpnpath") || strings.Contains(string(data), "key") {
		t.Fatal("unexpected data in route sample")
	}
	sample.Routes[0].Bytes = 1
	if m.TrafficSample().Routes[0].Bytes != 14 {
		t.Fatal("changed the cached sample")
	}
	body = "invalid"
	if m.ReadTraffic("demo") != nil || m.TrafficSample() != nil {
		t.Fatal("failed read retained the old interval")
	}
}

func TestRouteTrafficWindow(t *testing.T) {
	m := trafficManager()
	child := m.srv.child.Load()
	idle := map[string]Traffic{}
	now := time.Now()
	record := func(delta int, want bool) {
		t.Helper()
		m.recordTraffic(child, idle, now.Add(time.Duration(delta)*time.Second))
		got := m.TrafficSample()
		if (got != nil) != want || got != nil && got.Routes[0].Bytes != 0 {
			t.Fatalf("unexpected sample at %ds: %+v", delta, got)
		}
	}
	record(-80, false) // startup
	record(-70, false) // already stale
	record(-18, false) // gap
	record(-16, false) // catch-up tick
	record(-6, true)
	m.recordTraffic(child, nil, now.Add(-5*time.Second))
	if m.TrafficSample() != nil {
		t.Fatal("failed clear reported as idle")
	}
	record(-4, false)
	record(6, true)
	m.srv.child.Store(&os.Process{Pid: 7}) // same supervisor and PID, new process
	if m.TrafficSample() != nil {
		t.Fatal("sample survived restart")
	}
	record(16, false) // response in flight at restart
	child = m.srv.child.Load()
	record(26, false)
	record(36, true)
	m.srv.child.Store(nil)
	if m.TrafficSample() != nil {
		t.Fatal("sample survived shutdown")
	}
}

func TestRouteTrafficInvalidCounters(t *testing.T) {
	routes := trafficManager().currentCascade.routes
	for _, v := range []Traffic{{RX: -1}, {TX: -1}, {TX: math.MaxInt64}, {TX: 1, RX: math.MaxInt64}} {
		if routeTraffic(routes, map[string]Traffic{"vpnpath_11_1": v, "vpnpath_11_2": {TX: 1}}, time.Now()) != nil {
			t.Fatalf("accepted invalid counters %+v", v)
		}
	}
}

// Measure the extra work per clear, excluding I/O and existing quota writes.
func BenchmarkRouteTraffic(b *testing.B) {
	for _, users := range []int{20, 1000, 10000} {
		b.Run(fmt.Sprintf("%d-logins", users), func(b *testing.B) {
			routes := make([]localRoute, min(100, users/5))
			for i := range routes {
				routes[i] = localRoute{id: uint(i + 1), users: map[string]string{}}
			}
			usage := make(map[string]Traffic, users)
			for i := range users {
				r := routes[i%len(routes)]
				id := fmt.Sprintf("vpnpath_%d_%d", r.id, i+1)
				r.users[id] = "test"
				usage[id] = Traffic{TX: 42, RX: 16}
			}
			now := time.Now()
			b.ReportAllocs()
			for b.Loop() {
				routeTraffic(routes, usage, now)
			}
		})
	}
}
