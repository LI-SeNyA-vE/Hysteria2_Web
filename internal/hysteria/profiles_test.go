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
	start := func(mode, path string) {
		cmd := exec.Command(bin, "--disable-update-check", mode, "-c", path)
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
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
		start("server", f)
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
	relay := client(exit, pin, "relay")
	entry, entryPin, _ := server(map[string]string{"vpnroute_f1rst": "demo", "vpnroute_s3cond": "demo"}, &outboundCfg{Addr: relay, DefaultDirect: defaultDirect, Exceptions: []string{map[bool]string{true: "vpnroute_s3cond", false: "vpnroute_f1rst"}[defaultDirect]}})
	direct, cascade := client(entry, entryPin, "vpnroute_f1rst"), client(entry, entryPin, "vpnroute_s3cond")
	payload := strings.Repeat("x", 512*1024)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, payload) }))
	defer origin.Close()
	for _, proxy := range []string{direct, cascade} {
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
		v := stats.ReadTraffic("demo")["relay"]
		t.Logf("cascade=%t relay bytes=%d", proxy == cascade, v.TX+v.RX)
		if (v.TX+v.RX >= int64(len(payload))) != (proxy == cascade) {
			t.Fatal("wrong exit")
		}
	}
}
