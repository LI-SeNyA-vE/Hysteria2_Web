package api

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"hysteria2-web/internal/appproxy"
	"hysteria2-web/internal/cluster"
	"hysteria2-web/internal/db"
	"hysteria2-web/internal/models"
)

func TestProxyLifecycle(t *testing.T) {
	d, err := db.Open("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := Server{db: d, registry: cluster.NewRegistry(d)}
	router := chi.NewRouter()
	router.Get("/", s.listProxies)
	router.Post("/", s.createProxy)
	router.Get("/{id}/access", s.proxyAccess)
	router.Patch("/{id}", s.changeProxy)
	router.Delete("/{id}", s.changeProxy)
	call := func(method, path, data string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(data)))
		if w.Code != status {
			t.Fatalf("%s %s got %d", method, path, w.Code)
		}
		return w.Body.String()
	}
	for _, name := range []string{"a", "b"} {
		n := models.Server{Name: name, NodeKeyHash: name, SupportsProxies: true, Role: "node1", PublicIP: "192.0.2.1"}
		if err := d.Create(&n).Error; err != nil {
			t.Fatal(err)
		}
		body := fmt.Sprintf(`{"name":"test","kind":"socks5","serverId":%d,"port":1080,"days":1,"limitGB":1}`, n.ID)
		call("POST", "/", body, 201)
		call("POST", "/", body, 409)
	}
	call("POST", "/", `{"name":"test","kind":"https","serverId":1,"port":9443}`, 409)
	call("POST", "/", `{"name":"test","kind":"http","serverId":1,"port":22}`, 400)
	beat := func(name string, reports ...appproxy.Report) []models.AppProxy {
		cfg, err := s.registry.Heartbeat(cluster.HeartbeatRequest{Name: name, KeyHash: name, SupportsProxies: true, ProxyReports: reports})
		if err != nil {
			t.Fatal(err)
		}
		return cfg.Proxies
	}
	a, b := beat("a"), beat("b")
	if len(a) != 1 || len(b) != 1 || a[0].ID == b[0].ID || a[0].Secret == "" || a[0].Secret == b[0].Secret {
		t.Fatal("node isolation")
	}
	if !a[0].AutoFirewall {
		t.Fatal("automatic firewall not enabled by default")
	}
	id := a[0].ID
	path := fmt.Sprintf("/%d", id)
	call("GET", path+"/access", "", 409)
	beat("b", appproxy.Report{ID: id, Port: 1080, Used: 99, State: "running"})
	beat("a", appproxy.Report{ID: id, Port: 1080, Used: 8, State: "running"})
	beat("a", appproxy.Report{ID: id, Port: 1080, Used: 5, State: "running"})
	var p proxyView
	if json.Unmarshal([]byte(call("GET", path+"/access", "", 200)), &p) != nil || p.Used != 8 || p.Secret != a[0].Secret || p.Limit != 1<<30 || p.Expires == nil {
		t.Fatal("access or counters")
	}
	if strings.Contains(call("GET", "/", "", 200), "secret") {
		t.Fatal("credential leak")
	}
	call("PATCH", path, `{"enabled":false}`, 204)
	if len(beat("a")) != 0 {
		t.Fatal("still enabled")
	}
	call("PATCH", path, `{"port":1088}`, 204)
	call("PATCH", path, `{"autoFirewall":true}`, 204)
	call("PATCH", path, `{"port":1089,"autoFirewall":false}`, 204)
	call("PATCH", path, `{"enabled":true}`, 204)
	if changed := beat("a"); len(changed) != 1 || changed[0].Port != 1089 || changed[0].AutoFirewall {
		t.Fatal("manual mode or port lost")
	}
	if len(beat("a")) != 1 {
		t.Fatal("missing proxy")
	}
	call("DELETE", path, "", 204)
	if len(beat("a")) != 0 {
		t.Fatal("still present")
	}

	n := models.Server{Name: "main", Role: "main_node1", PublicIP: "192.0.2.3", Hy2Version: "v2.14.1"}
	if err := d.Create(&n).Error; err != nil {
		t.Fatal(err)
	}
	r := models.VPNRoute{Name: "via b", EntryID: n.ID, ExitID: 2}
	if err := d.Create(&r).Error; err != nil {
		t.Fatal(err)
	}
	for i := range 50 {
		route, exit := uint(0), uint(0)
		if i%2 == 1 {
			route, exit = r.ID, r.ExitID
		}
		call("POST", "/", fmt.Sprintf(`{"name":"proxy","kind":"http","serverId":%d,"routeId":%d,"exitId":%d}`, n.ID, route, exit), 201)
	}
	var proxies []models.AppProxy
	d.Where("server_id=?", n.ID).Order("id").Find(&proxies)
	keys := map[string]bool{}
	for i, p := range proxies {
		if keys[p.Secret] || p.Port != 3128 || p.ExitID != uint(i%2*2) {
			t.Fatal("shared port or exit")
		}
		keys[p.Secret] = true
	}
	if len(keys) != 50 || !s.proxyUsesRoute(r.ID) {
		t.Fatal("missing keys or route")
	}
	first := fmt.Sprintf("/%d", proxies[0].ID)
	call("PATCH", first, `{"autoFirewall":false}`, 409)
	call("PATCH", first, `{"autoFirewall":false,"groupSize":50}`, 204)
	call("PATCH", first, `{"enabled":false}`, 204)
	var remaining int64
	d.Model(&models.AppProxy{}).Where("server_id=? AND enabled=? AND auto_firewall=?", n.ID, true, false).Count(&remaining)
	if remaining != 49 {
		t.Fatal(remaining)
	}
}

func TestProxyPortMigration(t *testing.T) {
	dir := t.TempDir()
	d, err := db.Open("", dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = d.Exec("CREATE UNIQUE INDEX proxy_listener ON app_proxies(server_id,port)").Error; err != nil {
		t.Fatal(err)
	}
	p := models.AppProxy{Kind: "socks5", ServerID: 1, Port: 1080, Login: "existing", Secret: "original", Used: 112, Enabled: true}
	if err = d.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := d.DB.DB()
	if err = sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	d, err = db.Open("", dir)
	if err != nil {
		t.Fatal(err)
	}
	var saved models.AppProxy
	if err = d.First(&saved, p.ID).Error; err != nil || saved.Secret != p.Secret || saved.Used != 112 || saved.Port != 1080 || !saved.Enabled {
		t.Fatal("existing access changed", err)
	}
	p.ID = 0
	p.Secret = "another"
	p.Login = "second"
	if err = d.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
}
