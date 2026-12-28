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

func TestRouteNames(t *testing.T) {
	dir := t.TempDir()
	d, err := db.Open("", dir)
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"entry", "west", "east"} {
		v := models.Server{Name: name, Role: "node2", PublicIP: name + ".example", Hy2Port: 443, CertSHA256: "pin", Hy2Version: "v2.14.1"}
		if i == 0 {
			v.Role = "node1"
			v.SupportsRoutes = true
			v.DisplayName = "RU"
		}
		if err := d.Create(&v).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i, name := range []string{"entry · напрямую", "entry → west", "Мой маршрут"} {
		r := models.VPNRoute{Name: name, EntryID: 1, ExitID: []uint{0, 2, 3}[i], Secret: "keep", Excluded: []uint{1}}
		if err := d.Create(&r).Error; err != nil {
			t.Fatal(err)
		}
	}
	sqlDB, err := d.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.Close()
	d, err = db.Open("", dir)
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(nil, d, false, nil, cluster.NewRegistry(d), nil, "")
	check := func(names []string, flags []bool) {
		t.Helper()
		var rows []models.VPNRoute
		if err := d.Order("id").Find(&rows).Error; err != nil || len(rows) != 3 {
			t.Fatal(err, len(rows))
		}
		for i, r := range rows {
			if r.Name != names[i] || r.AutoName == nil || *r.AutoName != flags[i] || r.Secret != "keep" || len(r.Excluded) != 1 || r.Excluded[0] != 1 {
				t.Fatalf("route %d: unexpected name or settings %q", i, r.Name)
			}
		}
	}
	check([]string{"RU · напрямую", "RU → west", "Мой маршрут"}, []bool{true, true, false})
	rename := func(id uint, name string) {
		t.Helper()
		if err := d.RenameServer(id, name); err != nil {
			t.Fatal(err)
		}
	}
	rename(1, "Москва")
	rename(2, "NL")
	rename(3, "NL")
	check([]string{"Москва · напрямую", "Москва → NL", "Мой маршрут"}, []bool{true, true, false})
	w := httptest.NewRecorder()
	s.resetRouteNames(w, httptest.NewRequest("POST", "/", nil))
	if w.Code != 409 {
		t.Fatal(w.Code)
	}
	check([]string{"Москва · напрямую", "Москва → NL", "Мой маршрут"}, []bool{true, true, false})
	rename(3, "DE")
	save := func(body string) {
		t.Helper()
		w := httptest.NewRecorder()
		s.saveVPNRoute(w, httptest.NewRequest("PUT", "/", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatal(w.Body.String())
		}
	}
	save(`{"id":3,"entryId":1,"exitId":3,"autoName":true,"excluded":[1]}`)
	save(`{"id":1,"entryId":1,"exitId":0,"autoName":false,"name":"Москва · напрямую","excluded":[1]}`)
	rename(1, "RU")
	check([]string{"Москва · напрямую", "RU → NL", "RU → DE"}, []bool{false, true, true})
	w = httptest.NewRecorder()
	s.resetRouteNames(w, httptest.NewRequest("POST", "/", nil))
	if w.Code != 204 {
		t.Fatal(w.Code)
	}
	check([]string{"RU · напрямую", "RU → NL", "RU → DE"}, []bool{true, true, true})
	if d.RenameServer(3, "NL") == nil {
		t.Fatal("expected name collision")
	}
	var server models.Server
	if err := d.First(&server, 3).Error; err != nil || server.DisplayName != "DE" {
		t.Fatal("rename was not rolled back")
	}
	user := models.User{ID: 2, Name: "test", UUID: "example", Password: "test"}
	profile := func() *url.URL {
		t.Helper()
		uris, err := s.subscriptionURIs(httptest.NewRequest("GET", "/", nil), user, "test")
		if err != nil || len(uris) != 3 {
			t.Fatal(err, len(uris))
		}
		u, err := url.Parse(uris[1])
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	before := profile()
	rename(2, "Amsterdam")
	after := profile()
	if before.Fragment != "RU → NL" || after.Fragment != "RU → Amsterdam" {
		t.Fatal("incorrect subscription labels")
	}
	before.Fragment = after.Fragment
	if before.String() != after.String() {
		t.Fatal("profile credentials or endpoint changed")
	}
}
