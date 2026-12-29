package appproxy

import (
	"net"
	"testing"
	"time"

	"github.com/9seconds/mtg/v2/mtglib"

	"hysteria2-web/internal/models"
	"hysteria2-web/internal/portcheck"
)

func TestBusyPortSharedSuggestion(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	occupied := ln.Addr().(*net.TCPAddr).Port
	port := occupied - 3
	m := &Manager{ctx: t.Context(), endpoints: map[int]*endpoint{}, tasks: map[uint]*task{}}
	defer m.Apply(nil)
	m.ReserveTCP(port, port+1)
	var list []models.AppProxy
	for i := range 50 {
		list = append(list, models.AppProxy{ID: uint(i + 1), Enabled: true, Port: port, Kind: "http", Login: "user", Secret: "test", Revision: 7})
	}
	list = append(list, models.AppProxy{ID: 51, Port: port + 2})
	starts := 0
	start := func(a *task) error {
		starts++
		return m.start(a)
	}
	for range 2 {
		starts = 0
		m.apply(list, start)
		reports := m.Reports()
		if starts != 1 || len(reports) != 50 || len(m.endpoints) != 0 {
			t.Fatalf("starts=%d reports=%d listeners=%d", starts, len(reports), len(m.endpoints))
		}
		alt := reports[0].Alternative
		if alt < 1024 || alt >= port && alt <= occupied {
			t.Fatalf("suggested reserved or busy TCP port %d", alt)
		}
		for _, r := range reports {
			if r.State != "busy" || r.BusyReason != "reserved" || r.Alternative != alt || r.Revision != 7 {
				t.Fatalf("inconsistent busy report: %+v", r)
			}
		}
		probe, err := portcheck.Bind("tcp", "", alt)
		if err != nil {
			t.Fatal(err)
		}
		probe.Close()
	}
}

func TestPortConflictReasonsByProtocol(t *testing.T) {
	ln := loopbackListener(t)
	port := ln.Addr().(*net.TCPAddr).Port
	m := &Manager{ctx: t.Context(), endpoints: map[int]*endpoint{}, tasks: map[uint]*task{}}
	defer m.Apply(nil)
	// Exhaust the suggestion window so this test only binds on loopback.
	for i := 1; i <= 100; i++ {
		m.ReserveTCP(1024 + (port-1024+i)%(65536-1024))
	}
	var list []models.AppProxy
	for i, kind := range []string{"http", "socks5", "mtproto", "http", "mtproto", "socks5"} {
		p := models.AppProxy{ID: uint(i + 1), Enabled: true, Port: port, Kind: kind, Login: "user", Secret: "test"}
		if kind == "mtproto" {
			p.Secret = mtglib.GenerateSecret("example.org").Hex()
		}
		list = append(list, p)
	}
	m.apply(list, func(*task) error {
		other, err := net.Listen("tcp4", ln.Addr().String())
		if err == nil {
			other.Close()
			t.Fatal("duplicate loopback bind succeeded")
		}
		return err
	})
	for _, r := range m.Reports() {
		if r.State != "busy" || r.BusyReason != "in_use" || r.TelegramStatus != "" {
			t.Fatalf("unexpected bind conflict report: %+v", r)
		}
	}

	// The same port now has an MTProto listener. Even if another protocol
	// runs first in the map iteration, both Telegram accounts can join it.
	e := &endpoint{Listener: ln, owner: m, kind: "mtproto", members: map[*task]bool{}}
	m.endpoints[port] = e
	starts := map[string]int{}
	m.apply(list, func(a *task) error {
		starts[a.cfg.Kind]++
		return m.start(a)
	})
	if starts["http"] != 1 || starts["socks5"] != 1 || starts["mtproto"] != 2 || len(e.members) != 2 {
		t.Fatalf("unexpected starts %v, members %d", starts, len(e.members))
	}
	reports := m.Reports()
	if len(reports) != len(list) {
		t.Fatalf("got %d reports, want %d", len(reports), len(list))
	}
	for _, r := range reports {
		if list[r.ID-1].Kind == e.kind {
			if r.State != "running" || r.BusyReason != "" || r.TelegramStatus != "idle" {
				t.Fatalf("compatible account blocked: %+v", r)
			}
		} else if r.State != "busy" || r.BusyReason != "protocol" || r.TelegramStatus != "" {
			t.Fatalf("unexpected protocol conflict report: %+v", r)
		}
	}

	past := time.Now().Add(-time.Hour)
	list[0].Expires = &past
	list[2].RouteID, list[2].ExitID = 2, 3
	m.apply(list, m.start)
	for _, r := range m.Reports() {
		switch r.ID {
		case list[0].ID:
			if r.State != "expired" || r.BusyReason != "" || r.Alternative != 0 {
				t.Fatalf("stale conflict after expiry: %+v", r)
			}
		case list[2].ID:
			if r.State != "route" || r.TelegramStatus != "" || r.BusyReason != "" {
				t.Fatalf("unexpected activity with missing route: %+v", r)
			}
		}
	}
}

func TestSharedPortPolicyUpdate(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	m := &Manager{ctx: t.Context(), tasks: map[uint]*task{}}
	e := &endpoint{Listener: ln, owner: m, kind: "socks5", members: map[*task]bool{}}
	m.endpoints = map[int]*endpoint{port: e}
	defer m.Apply(nil)
	first := models.AppProxy{ID: 1, Kind: e.kind, Port: port, Login: "a", Secret: "first", Enabled: true, AutoFirewall: true}
	second := models.AppProxy{ID: 2, Kind: e.kind, Port: port, Login: "b", Secret: "second", Enabled: true, AutoFirewall: true}
	m.apply([]models.AppProxy{first}, m.start)
	neighbor := m.tasks[1]
	m.firewall = map[int]string{port: "ufw"}
	apply := func(state string, used int64) {
		t.Helper()
		second.Revision++
		m.apply([]models.AppProxy{first, second}, m.start)
		if m.tasks[1] != neighbor || neighbor.ctx.Err() != nil || m.endpoints[port] != e {
			t.Fatal("neighbor or listener restarted")
		}
		for _, r := range m.Reports() {
			if r.ID == second.ID {
				if r.Revision != second.Revision || r.State != state || r.Used != used || r.Firewall != "ufw" {
					t.Fatalf("wrong policy report: %+v", r)
				}
				return
			}
		}
		t.Fatal("missing report")
	}
	apply("running", 0)
	active := m.tasks[2]
	traffic := meter{t: active}
	traffic.claim(10)
	second.Limit = 20
	apply("running", 10)
	if m.tasks[2] != active || traffic.claim(15) != 10 {
		t.Fatal("quota edit restarted account or ignored new limit")
	}
	apply("limit", 20)
	if active.ctx.Err() == nil || len(e.members) != 1 {
		t.Fatal("exhausted account still active")
	}
	second.Limit = 30
	apply("running", 20)
	past := time.Now().Add(-time.Hour)
	second.Expires = &past
	apply("expired", 20)
	future := time.Now().Add(time.Hour)
	second.Expires = &future
	apply("running", 20)
	if len(e.members) != 2 || m.tasks[2].ctx.Err() != nil {
		t.Fatal("renewed account missing from shared listener")
	}
}

func TestQuotaEditsWhileMetering(t *testing.T) {
	m := &Manager{ctx: t.Context(), tasks: map[uint]*task{}}
	p := models.AppProxy{ID: 1, Enabled: true}
	start := func(a *task) error { a.state = "running"; return nil }
	m.apply([]models.AppProxy{p}, start)
	defer m.Apply(nil)
	traffic := meter{t: m.tasks[1]}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 1000 {
			traffic.claim(1)
		}
	}()
	for range 100 {
		p.Revision++
		p.Limit = 1000 + int64(p.Revision)
		m.apply([]models.AppProxy{p}, start)
	}
	<-done
	r := m.Reports()[0]
	if r.Used != 1000 || r.Revision != p.Revision || r.State != "running" {
		t.Fatal(r)
	}
}
