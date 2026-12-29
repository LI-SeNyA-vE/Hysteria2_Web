package cluster

import (
	"hysteria2-web/internal/appproxy"
	"hysteria2-web/internal/db"
	"hysteria2-web/internal/models"
	"testing"
	"time"
)

func TestProxyDiagnostics(t *testing.T) {
	d, err := db.Open("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := NewRegistry(d)
	p := models.AppProxy{ServerID: 1, Kind: "mtproto", Port: 8443, Enabled: true, Revision: 2}
	if err := d.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	report := func(rev uint, state, reason, tg, want string) {
		t.Helper()
		r.saveReports(1, []appproxy.Report{{ID: p.ID, Port: 8443, Revision: rev, State: state, BusyReason: reason, TelegramStatus: tg}})
		var got models.AppProxy
		if err := d.First(&got, p.ID).Error; err != nil || got.Detail != want {
			t.Fatalf("detail %q, want %q (err %v)", got.Detail, want, err)
		}
	}
	report(2, "busy", "reserved", "answered", "reserved")
	report(2, "running", "in_use", "answered", "answered")
	report(1, "busy", "in_use", "", "answered")
	report(2, "route", "", "answered", "")
	report(2, "busy", "forged", "", "")
	report(2, "running", "", "forged", "")
	report(2, "running", "", "dial_failed", "dial_failed")
	report(2, "running", "", "", "")
}

func TestPeerCheckScope(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:8080", "10.0.0.1:3000", "169.254.169.254:80", "[::1]:8080", "[::ffff:192.168.1.1]:80", "bad"} {
		if peerIP(addr).IsValid() {
			t.Fatal(addr)
		}
	}
	d, err := db.Open("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := NewRegistry(d)
	main := models.Server{Name: "main", Role: models.RoleMain}
	if err = d.Create(&main).Error; err != nil {
		t.Fatal(err)
	}
	node := models.Server{Name: "node", PublicIP: "192.0.2.11"}
	if err = d.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	p := models.AppProxy{ServerID: main.ID, Port: 1080, Enabled: true, State: "running", Reported: &now}
	if err = d.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	req := HeartbeatRequest{Remote: "192.0.2.11:50000", SupportsChecks: true}
	var cfg DesiredNodeConfig
	r.proxyChecks(node, req, &cfg)
	if len(cfg.MainChecks) != 1 || cfg.MainChecks[0].Port != 1080 {
		t.Fatal(cfg.MainChecks)
	}
	req.MainResults = []ProxyCheck{{ID: p.ID, Port: 1081, OK: true}}
	r.proxyChecks(node, req, &DesiredNodeConfig{})
	if d.First(&p, p.ID).Error != nil || p.Checked != nil {
		t.Fatal("wrong port accepted")
	}
	req.MainResults = []ProxyCheck{{ID: p.ID, Port: 1080, OK: true}}
	r.proxyChecks(node, req, &DesiredNodeConfig{})
	if d.First(&p, p.ID).Error != nil || p.Checked == nil || !p.Reachable {
		t.Fatal("missing result")
	}
}
