package hysteria

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
	"hysteria2-web/internal/hyconfig"
)

func TestProfileACL(t *testing.T) {
	for _, direct := range []bool{false, true} {
		cfg := buildCfg(443, "", "", "", "", "", "", "", nil, &outboundCfg{Addr: "127.0.0.1:1080", DefaultDirect: direct, Exceptions: []string{"test"}})
		rules := cfg.ACL.Rules
		if len(rules) != 2 || rules[0].Match != `auth.id in ["test"]` || rules[1].Match != "" || rules[0].Outbound == rules[1].Outbound || (rules[1].Outbound == "direct") != direct {
			t.Fatalf("%+v", rules)
		}
	}
}

// HY2_TEST_BINARY points to a local Hysteria 2.14+ executable. No public traffic.
func TestTwoHops(t *testing.T) {
	bin := os.Getenv("HY2_TEST_BINARY")
	if bin == "" {
		t.Skip("set HY2_TEST_BINARY to run the loopback integration")
	}
	for _, defaultDirect := range []bool{true, false} {
		t.Run(map[bool]string{true: "direct", false: "cascade"}[defaultDirect], func(t *testing.T) { checkTwoHops(t, bin, defaultDirect) })
	}
}
func checkTwoHops(t *testing.T, bin string, defaultDirect bool) {
	start := func(mode, path string) *os.Process {
		cmd := exec.Command(bin, "--disable-update-check", mode, "-c", path)
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
		return cmd.Process
	}
	tcp := func() string {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		return l.Addr().String()
	}
	server := func(users map[string]string, out *outboundCfg) (string, string, *Manager) {
		d := t.TempDir()
		m := New(d, 0, nil)
		pin, err := m.generateCert()
		if err != nil {
			t.Fatal(err)
		}
		l, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := l.LocalAddr().String()
		l.Close()
		cfg := buildCfg(0, m.tlsCertPath(), m.tlsKeyPath(), "", "", "demo", "", "", users, out)
		cfg.Listen = addr
		m.statsAddr = tcp()
		cfg.TrafficStats.Listen = m.statsAddr
		data, err := yaml.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		f := filepath.Join(d, "server.yaml")
		if err := os.WriteFile(f, data, 0600); err != nil {
			t.Fatal(err)
		}
		m.srv = &supervisor{}
		m.srv.child.Store(start("server", f))
		m.currentCascade = out
		return addr, pin, m
	}
	client := func(addr, pin, name string) string {
		m := New(t.TempDir(), 0, nil)
		m.socksAddr = tcp()
		if err := m.buildClientYAML(NodeCascadeClient{ServerAddr: addr, UserName: name, Password: "demo", PinSHA256: pin}); err != nil {
			t.Fatal(err)
		}
		start("client", m.clientYAMLPath())
		return m.socksAddr
	}
	exit, pin, stats := server(map[string]string{"relay": "demo"}, nil)
	secondExit, secondPin, secondStats := server(map[string]string{"relay": "demo"}, nil)
	manager := New(t.TempDir(), 0, nil)
	config := NodeConfig{Routes: []hyconfig.Route{
		{ID: 1, Users: map[string]string{"vpnpath_1_1": "demo"}},
		{ID: 2, Users: map[string]string{"vpnpath_2_1": "demo"}, Client: &NodeCascadeClient{ServerAddr: exit, ExitID: 2, UserName: "relay", Password: "demo", PinSHA256: pin}},
		{ID: 3, Users: map[string]string{"vpnpath_3_1": "demo"}, Client: &NodeCascadeClient{ServerAddr: secondExit, ExitID: 3, UserName: "relay", Password: "demo", PinSHA256: secondPin}},
	}}
	if !defaultDirect {
		manager.socksAddr = tcp()
		config.Cascade = config.Routes[1].Client
		if err := manager.buildClientYAML(*config.Cascade); err != nil {
			t.Fatal(err)
		}
		start("client", manager.clientYAMLPath())
	}
	out, clients, err := manager.prepareRoutes(config)
	if err != nil {
		t.Fatal(err)
	}
	var last *os.Process
	for _, c := range clients {
		last = start("client", c.args[2])
	}
	entry, entryPin, incoming := server(map[string]string{"ordinary": "demo"}, out)
	direct, cascade, alternate := client(entry, entryPin, "vpnpath_1_1"), client(entry, entryPin, "vpnpath_2_1"), client(entry, entryPin, "vpnpath_3_1")
	payload := strings.Repeat("x", 512*1024)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, payload) }))
	defer origin.Close()
	exits := map[string]*Manager{cascade: stats, alternate: secondStats}
	for i, proxy := range []string{direct, cascade, alternate} {
		// The first transfer brings up the clients. The remaining two
		// exercise the real non-clearing exit counter and the entry meter.
		if i > 0 {
			for _, counter := range exits {
				counter.ReadExitTraffic("demo")
			}
		}
		u, _ := url.Parse("socks5://" + proxy)
		c := http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(u), DisableKeepAlives: true}, Timeout: 2 * time.Second}
		var err error
		for i := 0; i < 30; i++ {
			time.Sleep(100 * time.Millisecond)
			var resp *http.Response
			resp, err = c.Get(origin.URL)
			if err != nil {
				continue
			}
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if string(b) != payload {
				t.Fatal("unexpected response")
			}
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if i > 0 {
			time.Sleep(5 * time.Second) // shortest complete reporting interval
		}
		incoming.ReadTraffic("demo")
		if i > 0 {
			sample := incoming.TrafficSample()
			if sample == nil || len(sample.Routes) != 3 || sample.IntervalMS < 5000 || sample.IntervalMS > 15000 {
				t.Fatalf("entry counters missing: %+v", sample)
			}
			for _, row := range sample.Routes {
				if (row.Bytes >= int64(len(payload))) != (row.RouteID == uint(i+1)) {
					t.Fatalf("traffic on wrong route: %+v", row)
				}
			}
			if i == 2 && sample.Routes[1].LastActiveAt == nil {
				t.Fatal("idle route lost its previous activity")
			}
		}
		for port, counter := range exits {
			var measured *ExitTraffic
			if i > 0 {
				measured = counter.ReadExitTraffic("demo")
			}
			v := counter.ReadTraffic("demo")["relay"]
			if i > 0 && (measured == nil || measured.Bytes != v.TX+v.RX || measured.IntervalMS < 5000 || measured.IntervalMS > 15000) {
				t.Fatalf("non-clearing exit sample %+v disagrees with relay usage %+v", measured, v)
			}
			if measured != nil {
				t.Logf("via %s exit %s bytes=%d interval=%dms", proxy, port, measured.Bytes, measured.IntervalMS)
			}
			if (v.TX+v.RX >= int64(len(payload))) != (proxy == port) {
				t.Fatal("wrong exit")
			}
		}
	}

	// Disconnect the last relay. Traffic must not fall through to a different exit.
	if err := last.Kill(); err != nil {
		t.Fatal(err)
	}
	for _, proxy := range []string{alternate, direct, cascade} {
		u, _ := url.Parse("socks5://" + proxy)
		c := http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(u), DisableKeepAlives: true}, Timeout: 2 * time.Second}
		resp, err := c.Get(origin.URL)
		if resp != nil {
			resp.Body.Close()
		}
		if (err == nil) == (proxy == alternate) {
			t.Fatal("relay failure affected another path or traffic escaped")
		}
	}
}
