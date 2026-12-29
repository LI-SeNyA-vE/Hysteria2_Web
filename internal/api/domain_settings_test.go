package api

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"hysteria2-web/internal/cluster"
	"hysteria2-web/internal/db"
	"hysteria2-web/internal/models"
)

func TestZoneNames(t *testing.T) {
	for host, want := range map[string]string{"t3.example.org": "vpn.example.org", "vpn.example.org": "nodes.example.org", "panel.example.co.uk": "vpn.example.co.uk", "192.0.2.10": "", "localhost": ""} {
		if got := suggestedZone(host); got != want {
			t.Errorf("%s: %s", host, got)
		}
	}
	for _, raw := range []string{"vpn.example.org", " *.VPN.example.org. "} {
		if zoneName(raw) != "vpn.example.org" {
			t.Fatal(raw)
		}
	}
}

func TestDashboardDomainsWithoutEntry(t *testing.T) {
	d, err := db.Open("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main := models.Server{Name: "main", Role: models.RoleMainNode1, PublicIP: "192.0.2.10"}
	if err = d.Create(&main).Error; err != nil {
		t.Fatal(err)
	}
	s := Server{db: d, registry: cluster.NewRegistry(d), subscriptionOrigin: "https://t3.example.org:8443"}
	if err = d.SetSetting("node_tls_zone", "custom.example.org"); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	s.handleDomains(w, httptest.NewRequest("GET", "/api/domains", nil))
	var settings domainSettings
	if err = json.Unmarshal(w.Body.Bytes(), &settings); err != nil {
		t.Fatal(err)
	}
	if settings.Domain != "t3.example.org" || settings.Zone != "custom.example.org" || settings.MainID != main.ID {
		t.Fatalf("%+v", settings)
	}
}
