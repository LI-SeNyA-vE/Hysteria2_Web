package appproxy

import (
	"net"
	"testing"
	"time"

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
			if r.State != "busy" || r.Alternative != alt || r.Revision != 7 {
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
