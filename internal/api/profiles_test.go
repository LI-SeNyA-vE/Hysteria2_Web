package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"hysteria2-web/internal/cluster"
	"hysteria2-web/internal/db"
	"hysteria2-web/internal/models"
)

func TestMultiEntrySubscription(t *testing.T) {
	d, err := db.Open("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reg := cluster.NewRegistry(d)
	s := NewServer(nil, d, false, nil, reg, nil, "")
	for _, n := range []models.Server{
		{Name: "main", Role: "main_node1", PublicIP: "192.0.2.1", CascadeTarget: "@direct"},
		{Name: "entry", Role: "node1", PublicIP: "192.0.2.2", CascadeTarget: "exit", SupportsProfiles: true},
		{Name: "exit", Role: "node2", PublicIP: "192.0.2.3"},
	} {
		n.Hy2Port = 443
		n.CertSHA256 = "demo"
		n.Hy2Version = "v2.14.1"
		if err := d.Create(&n).Error; err != nil {
			t.Fatal(err)
		}
	}
	u := models.User{Name: "alice", IsActive: true, Password: "demo", ServerID: 1}
	if err := d.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	if err := d.Create(&models.Subscription{UserID: u.ID, Token: "demo", Name: "demo"}).Error; err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"main", "entry"} {
		p := models.ProfilePair{UserID: u.ID, EntryID: uint(i + 1), ExitID: 3, DirectName: name + " direct", CascadeName: name + " relay"}
		b, _ := json.Marshal(p)
		w := httptest.NewRecorder()
		s.savePair(w, httptest.NewRequest("PUT", "/", strings.NewReader(string(b))))
		if w.Code != 200 || strings.Contains(w.Body.String(), "vpnroute_") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	s.SubscriptionHandler().ServeHTTP(w, httptest.NewRequest("GET", "/sub/demo", nil))
	data, err := base64.StdEncoding.DecodeString(w.Body.String())
	lines := strings.Split(string(data), "\n")
	if err != nil || len(lines) != 4 {
		t.Fatalf("got %d profiles, HTTP %d", len(lines), w.Code)
	}
	for i, role := range []string{"main_node1", "node1"} {
		name := []string{"main", "entry"}[i]
		cfg := reg.BuildDesiredConfig(role, name)
		c := cfg.CascadeClient
		if c == nil || len(c.Exceptions) != 1 || c.DefaultDirect != (i == 0) {
			t.Fatal("incorrect default route")
		}
		for j := 0; j < 2; j++ {
			uri, err := url.Parse(lines[i*2+j])
			if err != nil {
				t.Fatal(err)
			}
			id := uri.User.Username()
			pass, _ := uri.User.Password()
			if id != strings.ToLower(id) || pass == "" || cfg.ServerConfig.Users[id] != pass || uri.Fragment != name+[]string{" direct", " relay"}[j] || (c.Exceptions[0] == id) != (i != j) {
				t.Fatal("mismatched subscription")
			}
			if err := d.AddUsage(id, 100); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := d.First(&u, u.ID).Error; err != nil || u.TrafficUsedBytes != 400 {
		t.Fatal("usage not combined")
	}
	d.Model(&u).Update("is_active", false)
	if n := len(reg.BuildDesiredConfig("node1", "entry").ServerConfig.Users); n != 1 {
		t.Fatalf("disabled credential remained: %d", n)
	}
}
