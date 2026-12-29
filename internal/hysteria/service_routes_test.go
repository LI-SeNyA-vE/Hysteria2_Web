package hysteria

import (
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"hysteria2-web/internal/hyconfig"
)

func TestServiceRoutes(t *testing.T) {
	m := &Manager{}
	check := func(want ...hyconfig.ServiceRoute) {
		t.Helper()
		if got := m.ServiceRoutes(); !slices.Equal(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}
	direct := hyconfig.ServiceRoute{}
	check()
	m.srv = &supervisor{isRunning: true}
	check(direct)

	const shared, dedicated = "127.0.0.1:1080", "127.0.0.1:31001"
	m.clientSrv = &supervisor{socksAddr: shared}
	other := &supervisor{socksAddr: dedicated}
	users := map[string]string{"user": "test"}
	out := &outboundCfg{
		Addr: shared, ExitID: 2, Exceptions: []string{"alternate"},
		routes: []localRoute{
			{id: 10, users: users},
			{id: 11, exit: 2, addr: shared, users: users},
			{id: 12, exit: 3, addr: dedicated, client: other, users: users},
			{id: 13, exit: 2, addr: shared}, // proxy only
		},
	}
	m.currentCascade = out
	link := hyconfig.ServiceRoute{ExitID: 2, Endpoint: shared}
	plain := hyconfig.ServiceRoute{RouteID: 10}
	reused := hyconfig.ServiceRoute{RouteID: 11, ExitID: 2, Endpoint: shared}
	separate := hyconfig.ServiceRoute{RouteID: 12, ExitID: 3, Endpoint: dedicated}
	unavailable := func(r hyconfig.ServiceRoute, state string) hyconfig.ServiceRoute {
		r.Endpoint, r.TunnelState = "", state
		return r
	}
	check(unavailable(link, hyconfig.TunnelConnecting), plain, unavailable(reused, hyconfig.TunnelConnecting), unavailable(separate, hyconfig.TunnelConnecting))
	other.socksState.Store(socksFailed)
	m.clientSrv.socksState.Store(socksFailed)
	check(unavailable(link, hyconfig.TunnelFailed), plain, unavailable(reused, hyconfig.TunnelFailed), unavailable(separate, hyconfig.TunnelFailed))
	other.socksState.Store(socksReady)
	check(unavailable(link, hyconfig.TunnelFailed), plain, unavailable(reused, hyconfig.TunnelFailed), separate)
	m.clientSrv.socksState.Store(socksReady)
	check(link, plain, reused, separate)
	out.DefaultDirect = true
	check(direct, plain, reused, separate)
	m.clientSrv.socksState.Store(socksFailed)
	check(direct, plain, unavailable(reused, hyconfig.TunnelFailed), separate)
	m.noLinkUsers = true
	check(plain, unavailable(reused, hyconfig.TunnelFailed), separate)
	m.srv.isRunning = false
	check()

	for _, path := range []hyconfig.ServiceRoute{reused, unavailable(reused, hyconfig.TunnelFailed)} {
		b, err := json.Marshal(path)
		if err != nil || string(b) != `{"routeId":11,"exitId":2}` {
			t.Fatalf("route must only expose IDs: %s (%v)", b, err)
		}
	}
}

func TestServiceRoutesRejectMismatchedEndpoints(t *testing.T) {
	const shared = "127.0.0.1:1080"
	client := &supervisor{socksAddr: shared}
	client.socksState.Store(socksReady)
	remote := &supervisor{socksAddr: "192.0.2.1:1080"}
	remote.socksState.Store(socksReady)
	users := map[string]string{"user": "test"}
	m := &Manager{
		srv:       &supervisor{isRunning: true},
		clientSrv: client,
		currentCascade: &outboundCfg{
			Addr: shared, ExitID: 2,
			routes: []localRoute{
				{id: 1, exit: 3, addr: shared, users: users},
				{id: 2, exit: 4, addr: "127.0.0.1:31002", client: client, users: users},
				{id: 3, exit: 5, addr: remote.socksAddr, client: remote, users: users},
				{id: 4, exit: 6, users: users},
				{id: 5, addr: shared, users: users},
			},
		},
	}
	if got := m.ServiceRoutes(); len(got) != 1 || got[0].RouteID != 0 || got[0].Endpoint != shared {
		t.Fatalf("wrong endpoint accepted: %+v", got)
	}
	m.clientSrv = nil
	if got := m.ServiceRoutes(); len(got) != 0 {
		t.Fatalf("unexpected direct fallback: %+v", got)
	}
}

func TestServiceRoutesTunnelRecovery(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HY2_SOCKS_TEST_CHILD", exe)
	for _, failure := range []string{"port-busy", "child-exit"} {
		t.Run(failure, func(t *testing.T) {
			ln, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			addr := ln.Addr().String()
			if failure == "child-exit" {
				ln.Close() // child will exit because the config is still missing
			}
			cfg := filepath.Join(t.TempDir(), "client.yaml")
			client := newClientSupervisor(exe, cfg, addr, io.Discard)
			client.args = []string{"-test.run=^TestProxyRouteChild$", "--", cfg}
			m := &Manager{
				srv:       &supervisor{isRunning: true},
				clientSrv: client,
				currentCascade: &outboundCfg{Addr: addr, ExitID: 2, routes: []localRoute{
					{id: 11, exit: 2, addr: addr, users: map[string]string{"user": "test"}},
				}},
			}
			await := func(state, endpoint string) {
				t.Helper()
				deadline := time.Now().Add(8 * time.Second)
				for {
					paths := m.ServiceRoutes()
					if len(paths) != 2 || paths[0].ExitID != 2 || paths[1].ExitID != 2 {
						t.Fatalf("missing cascade or direct fallback: %+v", paths)
					}
					if paths[0].TunnelState == state && paths[1].TunnelState == state &&
						paths[0].Endpoint == endpoint && paths[1].Endpoint == endpoint && m.RouteSOCKS(11, 2) == endpoint {
						return
					}
					if time.Now().After(deadline) {
						t.Fatalf("expected state %q, endpoint %q, got %+v", state, endpoint, paths)
					}
					time.Sleep(10 * time.Millisecond)
				}
			}
			await(hyconfig.TunnelConnecting, "")
			client.start()
			defer client.stop()
			await(hyconfig.TunnelFailed, "")
			ln.Close()
			if err := writeClient(NodeCascadeClient{ServerAddr: "exit.example:443"}, addr, cfg); err != nil {
				t.Fatal(err)
			}
			await("", addr)
			client.stop()
			if client.socksState.Load() != socksConnecting || m.RouteSOCKS(11, 2) != "" {
				t.Fatal("intentional shutdown reported as failure or ready")
			}
		})
	}
}
