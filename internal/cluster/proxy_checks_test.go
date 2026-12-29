package cluster

import (
	"hysteria2-web/internal/db"
	"hysteria2-web/internal/models"
	"testing"
	"time"
)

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
