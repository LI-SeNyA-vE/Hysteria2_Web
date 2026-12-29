package cluster

import (
	"context"
	"net"
	"net/netip"
	"strconv"
	"time"

	"hysteria2-web/internal/models"
)

// Probe only a configured proxy on the other end of an authenticated
// heartbeat. Neither side accepts an arbitrary destination from a report.
type ProxyCheck struct {
	ID   uint `json:"id"`
	Port int  `json:"port"`
	OK   bool `json:"ok"`
}

func peerIP(remote string) netip.Addr {
	addr, err := netip.ParseAddrPort(remote)
	ip := addr.Addr().Unmap()
	if err != nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) || ip == netip.MustParseAddr("168.63.129.16") || ip.Is6() && ip.As16()[0]&0xe0 != 0x20 {
		return netip.Addr{}
	}
	return ip
}

func checkTCP(ctx context.Context, ip netip.Addr, p int) bool {
	if !ip.IsValid() || p < 1024 || p > 65535 {
		return false
	}
	d := net.Dialer{Timeout: 2 * time.Second}
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), strconv.Itoa(p)))
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func (r *Registry) recordCheck(server uint, c ProxyCheck) {
	source := r.db.Model(&models.AppProxy{}).Select("port").Where("server_id=? AND id=? AND port=?", server, c.ID, c.Port)
	r.db.Model(&models.AppProxy{}).Where("server_id=? AND port IN (?) AND enabled=? AND state=?", server, source, true, "running").Updates(map[string]any{"checked": time.Now(), "reachable": c.OK})
}

func (r *Registry) proxyChecks(node models.Server, req HeartbeatRequest, desired *DesiredNodeConfig) {
	peer := peerIP(req.Remote)
	if !peer.IsValid() || !req.SupportsChecks {
		return
	}
	var main models.Server
	if r.db.Where("name=?", "main").First(&main).Error != nil {
		return
	}
	if len(req.MainResults) <= 4 {
		for _, c := range req.MainResults {
			r.recordCheck(main.ID, c)
		}
	}
	var targets []models.AppProxy
	now := time.Now()
	if r.db.Select("id", "port", "server_id").Where("server_id IN ? AND enabled=? AND state=? AND reported>? AND (checked IS NULL OR checked<?)", []uint{main.ID, node.ID}, true, "running", now.Add(-45*time.Second), now.Add(-time.Minute)).Order("checked IS NOT NULL, checked, id").Find(&targets).Error != nil {
		return
	}
	// At most four checks per direction per heartbeat. No proxy credentials travel with checks.
	budget := 4
	seen := map[[2]uint]bool{}
	for _, p := range targets {
		key := [2]uint{p.ServerID, uint(p.Port)}
		if seen[key] {
			continue
		}
		seen[key] = true
		c := ProxyCheck{ID: p.ID, Port: p.Port}
		if p.ServerID == main.ID {
			if len(desired.MainChecks) < 4 {
				desired.MainChecks = append(desired.MainChecks, c)
			}
			continue
		}
		ip, err := netip.ParseAddr(node.PublicIP)
		if err != nil || ip.Unmap() != peer || budget == 0 {
			continue
		}
		budget--
		go func() {
			c.OK = checkTCP(context.Background(), peer, c.Port)
			r.recordCheck(node.ID, c)
		}()
	}
}
