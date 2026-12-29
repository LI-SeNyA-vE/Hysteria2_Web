package cluster

import (
	"testing"
	"time"

	"hysteria2-web/internal/appproxy"
	"hysteria2-web/internal/hyconfig"
)

func TestRouteTunnelReportsAreLiveAndScoped(t *testing.T) {
	now := time.Now()
	var registry Registry
	failed := appproxy.RouteReport{RouteID: 4, ExitID: 3, TunnelState: hyconfig.TunnelFailed}
	other := appproxy.RouteReport{ExitID: 3, TunnelState: hyconfig.TunnelConnecting}
	const server = 2
	registry.services.storeRoutes(server, []appproxy.RouteReport{
		{RouteID: 4, ExitID: 3, TunnelState: "unknown"},
		{RouteID: 4, TunnelState: hyconfig.TunnelFailed},
		{RouteID: 4, ExitID: 3, TunnelState: hyconfig.TunnelFailed, Services: &appproxy.ServiceResults{}},
		{RouteID: 4, ExitID: 3, TunnelState: hyconfig.TunnelFailed, ServiceRound: 7},
		failed, failed, other,
	}, now)
	registry.RefreshProxyServices()
	if got := registry.RouteReports(server, now.Add(15*time.Second)); len(got) != 2 || got[0] != failed || got[1] != other {
		t.Fatalf("unexpected tunnel reports: %+v", got)
	}
	if len(registry.RouteReports(1, now)) != 0 || len(registry.RouteReports(server, now.Add(30*time.Second))) != 0 {
		t.Fatal("wrong server or stale report")
	}
	registry.services.storeRoutes(server, nil, now.Add(time.Second))
	registry.services.storeRoutes(server, []appproxy.RouteReport{failed}, now)
	if len(registry.RouteReports(server, now.Add(2*time.Second))) != 0 {
		t.Fatal("older heartbeat repopulated a stopped tunnel")
	}
}
