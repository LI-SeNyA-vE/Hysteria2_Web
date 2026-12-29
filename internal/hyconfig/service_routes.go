package hyconfig

const (
	TunnelConnecting = "connecting"
	TunnelFailed     = "failed"
)

// ServiceRoute describes an applied VPN path without user credentials.
// RouteID zero is the ordinary link, ExitID zero is direct egress.
type ServiceRoute struct {
	RouteID     uint   `json:"routeId"`
	ExitID      uint   `json:"exitId"`
	Endpoint    string `json:"-"` // local SOCKS5 listener, never sent to Main
	TunnelState string `json:"-"` // nonempty if the configured exit cannot be probed yet
}
