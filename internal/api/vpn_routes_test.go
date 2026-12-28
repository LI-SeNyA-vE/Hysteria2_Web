package api

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"hysteria2-web/internal/cluster"
	"hysteria2-web/internal/db"
	"hysteria2-web/internal/models"
)

func TestSharedRoutes(t *testing.T) {
	d, err := db.Open("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reg := cluster.NewRegistry(d)
	s := NewServer(nil, d, false, nil, reg, nil, "")
	for _, name := range []string{"entry", "west", "east"} {
		v := models.Server{Name: name, Role: "node2", PublicIP: name + ".example", Hy2Port: 443, CertSHA256: "pin", Hy2Version: "v2.14.1"}
		if name == "entry" {
			v.Role = "node1"
			v.CascadeTarget = "@direct"
			v.SupportsRoutes = true
		}
		if err := d.Create(&v).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, exit := range []uint{0, 2, 3} {
		v := models.VPNRoute{Name: map[uint]string{0: "direct", 2: "west", 3: "east"}[exit], EntryID: 1, ExitID: exit}
		if exit == 2 {
			v.Excluded = []uint{1}
		}
		data, _ := json.Marshal(v)
		w := httptest.NewRecorder()
		s.saveVPNRoute(w, httptest.NewRequest("PUT", "/", strings.NewReader(string(data))))
		if w.Code != 200 {
			t.Fatal(w.Body.String())
		}
	}
	u := models.User{Name: "new", Password: "demo", IsActive: true}
	if err := d.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	cfg := reg.BuildDesiredConfig("node1", "entry")
	if len(cfg.ServerConfig.Routes) != 3 {
		t.Fatal("missing configured routes")
	}
	req := httptest.NewRequest("GET", "/", nil)
	uris, err := s.subscriptionURIs(req, u, "test")
	if err != nil || len(uris) != 3 {
		t.Fatal("new user must inherit all three", err)
	}
	for i, raw := range uris {
		uri, _ := url.Parse(raw)
		pass, _ := uri.User.Password()
		route := cfg.ServerConfig.Routes[i]
		if pass == "" || route.Users[uri.User.Username()] != pass {
			t.Fatal("wrong credentials")
		}
		if i == 0 && route.Client != nil || i > 0 && (route.Client == nil || route.Client.ServerAddr != uri.Fragment+".example:443") {
			t.Fatal("wrong destination")
		}
	}
	var first models.User
	d.First(&first, 1)
	if list, err := s.subscriptionURIs(req, first, "test"); err != nil || len(list) != 2 || len(cfg.ServerConfig.Routes[1].Users) != 1 {
		t.Fatal("user exclusion failed")
	}
	d.Model(&models.Server{}).Where("id = ?", 3).Update("cert_sha256", "")
	if got := reg.BuildDesiredConfig("node1", "entry").ServerConfig.Routes; len(got) != 2 || got[1].Client.ExitID != 2 {
		t.Fatal("lost unrelated route")
	}
}
