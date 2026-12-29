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
}
