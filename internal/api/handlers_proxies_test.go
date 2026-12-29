package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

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
	exitNode := models.Server{Name: "exit", Role: models.RoleNode2, PublicIP: "192.0.2.4", CertSHA256: "pin"}
	if err := d.Create(&exitNode).Error; err != nil {
		t.Fatal(err)
	}
	r := models.VPNRoute{Name: "via b", EntryID: n.ID, ExitID: exitNode.ID}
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
		if keys[p.Secret] || p.Port != 3128 || p.ExitID != uint(i%2)*exitNode.ID {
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

func TestSharedProxyPortAndAccessEdits(t *testing.T) {
	d, err := db.Open("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := Server{db: d, registry: cluster.NewRegistry(d)}
	router := chi.NewRouter()
	router.Post("/", s.createProxy)
	router.Put("/{id}", s.editProxy)
	router.Put("/ports/{id}", s.saveProxyPort)
	router.Get("/{id}/access", s.proxyAccess)
	router.Patch("/{id}", s.changeProxy)
	router.Delete("/{id}", s.changeProxy)
	call := func(method, path, body string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code != want {
			t.Fatalf("%s %s => %d, want %d", method, path, w.Code, want)
		}
	}
	entry := models.Server{Name: "in", Role: models.RoleNode1, NodeKeyHash: "in", PublicIP: "192.0.2.2", Hy2Version: "v2.14.1", CascadeTarget: "@direct"}
	exit := models.Server{Name: "out", Role: models.RoleNode2, PublicIP: "192.0.2.3", CertSHA256: "pin"}
	if d.Create(&entry).Error != nil || d.Create(&exit).Error != nil {
		t.Fatal("servers")
	}
	route := models.VPNRoute{Name: "via exit", EntryID: entry.ID, ExitID: exit.ID}
	if d.Create(&route).Error != nil || d.Model(&models.User{}).Where("is_active=?", true).Update("is_active", false).Error != nil {
		t.Fatal("proxy-only route")
	}
	heartbeat := func(reports ...appproxy.Report) cluster.DesiredNodeConfig {
		t.Helper()
		cfg, err := s.registry.Heartbeat(cluster.HeartbeatRequest{Name: "in", KeyHash: "in", SupportsRoutes: true, SupportsProxies: true, SharedProxies: true, ProxyEdits: true, ProxyReports: reports})
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	heartbeat()
	call("PUT", "/ports/1", `{"kind":"socks5","port":1081,"autoFirewall":false}`, 204)
	call("PUT", "/ports/1", `{"kind":"https","port":9443,"autoFirewall":false}`, 409)
	call("PUT", "/ports/1", `{"kind":"http","port":1081,"autoFirewall":true}`, 409)
	call("POST", "/", `{"serverId":1,"kind":"socks5","name":"a"}`, 201)
	call("POST", "/", `{"serverId":1,"kind":"socks5","name":"b"}`, 201)
	call("PUT", "/ports/1", `{"kind":"socks5","port":1082,"autoFirewall":false}`, 409)
	busy := appproxy.Report{ID: 1, Port: 1081, State: "busy", Alternative: 1082}
	for _, p := range heartbeat(busy).Proxies {
		if p.AutoFirewall || p.Port != 1081 {
			t.Fatal("manual port or firewall overridden")
		}
	}
	report := appproxy.Report{ID: 1, Port: 1081, State: "running", Used: 21}
	before := heartbeat(report).Proxies
	if len(before) != 2 {
		t.Fatal("missing members")
	}
	if before[0].ID != 1 {
		before[0], before[1] = before[1], before[0]
	}
	call("PUT", "/ports/1", `{"kind":"socks5","port":1082,"previousPort":1081,"groupSize":2,"autoFirewall":false}`, 409)
	call("GET", "/1/access", "", 200)
	edit := `{"revision":0,"name":"changed","routeId":1,"exitId":2,"expires":"2039-10-10T12:00:00Z","limitGB":5}`
	call("PUT", "/1", strings.Replace(edit, `"exitId":2`, `"exitId":0`, 1), 409)
	call("PUT", "/1", strings.Replace(edit, `"limitGB":5`, `"limitGB":-1`, 1), 400)
	call("PUT", "/1", edit, 204)
	call("PUT", "/1", edit, 409)
	report.Used = 31
	cfg := heartbeat(report)
	call("GET", "/1/access", "", 409)
	if cfg.Run || len(cfg.ServerConfig.Routes) != 1 || cfg.ServerConfig.Routes[0].Client.ExitID != exit.ID || len(cfg.Proxies) != 2 {
		t.Fatal("missing proxy-only tunnel or VPN started without users")
	}
	for _, p := range cfg.Proxies {
		old := before[p.ID-1]
		if p.Secret != old.Secret || p.Login != old.Login || p.Port != old.Port {
			t.Fatal("credentials changed")
		}
		if p.ID == 1 && (p.Used != 31 || p.Limit != 5<<30 || p.Name != "changed" || p.Revision != 1 || p.Expires == nil || p.ExitID != exit.ID) {
			t.Fatal("edit not applied")
		}
		if p.ID == 2 && (p.Used != 0 || p.Limit != 0 || p.ExitID != 0 || p.Name != "b") {
			t.Fatal("neighbor affected")
		}
	}
	report.Revision = 1
	heartbeat(report)
	call("GET", "/1/access", "", 200)
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	call("PUT", "/1", strings.Replace(strings.Replace(edit, `"revision":0`, `"revision":1`, 1), "2039-10-10T12:00:00Z", past, 1), 204)
	if len(heartbeat().ServerConfig.Routes) != 0 {
		t.Fatal("expired access kept tunnel")
	}
	call("PATCH", "/2", `{"enabled":false}`, 204)
	call("PUT", "/ports/1", `{"kind":"socks5","port":1082,"previousPort":1081,"groupSize":2,"autoFirewall":true}`, 204)
	call("PUT", "/1", `{"revision":2,"name":"changed","routeId":0,"exitId":0,"limitGB":0,"expires":null}`, 204)
	if p := heartbeat().Proxies[0]; p.Port != 1082 || !p.AutoFirewall || p.Expires != nil || p.Limit != 0 || p.Used != 31 || p.ExitID != 0 {
		t.Fatal("group move / renewal")
	}
	call("DELETE", "/1", "", 204)
	call("DELETE", "/2", "", 204)
	call("POST", "/", `{"serverId":1,"kind":"socks5","name":"again"}`, 201)
	if p := heartbeat().Proxies[0]; p.Port != 1082 || !p.AutoFirewall {
		t.Fatal("server defaults lost")
	}
}

func TestSharedProxyAutoPort(t *testing.T) {
	d, err := db.Open("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := Server{db: d, registry: cluster.NewRegistry(d)}
	n := models.Server{Name: "in", NodeKeyHash: "in", Role: models.RoleNode1, PublicIP: "192.0.2.1", SupportsProxies: true, SharedProxies: true}
	if d.Create(&n).Error != nil {
		t.Fatal("server")
	}
	if d.Create(&models.ProxyPort{ServerID: n.ID, Kind: "http", Port: 1081}).Error != nil {
		t.Fatal("manual reservation")
	}
	for i := range 50 {
		w := httptest.NewRecorder()
		s.createProxy(w, httptest.NewRequest("POST", "/", strings.NewReader(fmt.Sprintf(`{"serverId":1,"kind":"socks5","name":"u%d"}`, i))))
		if w.Code != 201 {
			t.Fatalf("create %d: %d", i, w.Code)
		}
	}
	beat := func(reports []appproxy.Report, port int) {
		t.Helper()
		cfg, err := s.registry.Heartbeat(cluster.HeartbeatRequest{Name: "in", KeyHash: "in", SupportsProxies: true, SharedProxies: true, ProxyReports: reports})
		if err != nil || len(cfg.Proxies) != 50 {
			t.Fatal("heartbeat", err)
		}
		for _, p := range cfg.Proxies {
			if p.Port != port {
				t.Fatalf("got %d want %d", p.Port, port)
			}
		}
	}
	beat(nil, 1080)
	var busy []appproxy.Report
	for i := range 50 {
		busy = append(busy, appproxy.Report{ID: uint(i + 1), State: "busy", Port: 1080, Alternative: 1081})
	}
	beat(busy, 1082)
	beat(busy, 1082) // late reports cannot move the same group twice
	beat([]appproxy.Report{{ID: 1, State: "running", Port: 1082}}, 1082)
	beat([]appproxy.Report{{ID: 2, State: "busy", Port: 1082, Alternative: 1083}}, 1082)
}

// Only run inside a network-isolated Linux test container. The production
// listener binds a wildcard address, so never expose test logins on the host.
func TestIsolatedLinuxProxyPorts(t *testing.T) {
	if runtime.GOOS != "linux" || os.Getenv("HY2_ISOLATED_PROXY_TEST") != "1" {
		t.Skip("requires a Linux container with --network=none")
	}
	d, err := db.Open("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := Server{db: d, registry: cluster.NewRegistry(d)}
	n := models.Server{Name: "in", Role: "node1", NodeKeyHash: "in", PublicIP: "192.0.2.1", SupportsProxies: true, SharedProxies: true}
	if d.Create(&n).Error != nil {
		t.Fatal("server")
	}
	for i := range 50 {
		w := httptest.NewRecorder()
		s.createProxy(w, httptest.NewRequest("POST", "/", strings.NewReader(fmt.Sprintf(`{"serverId":1,"kind":"socks5","name":"user%d"}`, i))))
		if w.Code != 201 {
			t.Fatal(w.Code)
		}
	}
	taken, err := net.Listen("tcp", ":1080")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	m := appproxy.New(t.Context(), nil)
	defer m.Apply(nil)
	m.ReserveTCP(1081)
	sync := func() []models.AppProxy {
		cfg, err := s.registry.Heartbeat(cluster.HeartbeatRequest{Name: "in", KeyHash: "in", SupportsProxies: true, SharedProxies: true, ProxyEdits: true, ProxyReports: m.Reports()})
		if err != nil || len(cfg.Proxies) != 50 {
			t.Fatal("heartbeat", err)
		}
		m.Apply(cfg.Proxies)
		return cfg.Proxies
	}
	sync()
	sync()
	for _, p := range sync() {
		if p.State != "running" || p.Port != 1082 {
			t.Fatalf("port %d state %s", p.Port, p.State)
		}
		c, err := net.DialTimeout("tcp", "127.0.0.1:1082", time.Second)
		if err != nil {
			t.Fatal(err)
		}
		c.SetDeadline(time.Now().Add(time.Second))
		var reply [4]byte
		hello := "\x05\x01\x02\x01" + string(byte(len(p.Login))) + p.Login + string(byte(len(p.Secret))) + p.Secret
		if _, err := io.WriteString(c, hello); err != nil {
			t.Fatal(err)
		}
		_, err = io.ReadFull(c, reply[:])
		c.Close()
		if err != nil || reply != [4]byte{5, 2, 1, 0} {
			t.Fatalf("access %d: %v", p.ID, err)
		}
	}
}
