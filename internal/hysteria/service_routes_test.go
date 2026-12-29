package hysteria

import (
	"encoding/json"
	"slices"
	"testing"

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
	check(plain) // neither SOCKS listener is ready
	other.socksReady.Store(true)
	check(plain, separate)
	m.clientSrv.socksReady.Store(true)
	check(link, plain, reused, separate)
	out.DefaultDirect = true
	check(direct, plain, reused, separate)
	m.clientSrv.socksReady.Store(false)
	check(direct, plain, separate)
	m.noLinkUsers = true
	check(plain, separate)
	m.srv.isRunning = false
	check()

	b, err := json.Marshal(reused)
	if err != nil || string(b) != `{"routeId":11,"exitId":2}` {
		t.Fatalf("route must only expose IDs: %s (%v)", b, err)
	}
}

func TestServiceRoutesRejectMismatchedEndpoints(t *testing.T) {
	const shared = "127.0.0.1:1080"
	client := &supervisor{socksAddr: shared}
	client.socksReady.Store(true)
	remote := &supervisor{socksAddr: "192.0.2.1:1080"}
	remote.socksReady.Store(true)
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
