package cluster

import (
	"log"
	"sync"
	"sync/atomic"
	"time"

	"hysteria2-web/internal/appproxy"
	"hysteria2-web/internal/models"
)

// Measurements are ephemeral. Keep at most the last batch per authenticated
// server in memory and never include it in durable settings or VPN configs.
type serviceCache struct {
	round    atomic.Int64
	mu       sync.RWMutex
	byServer map[uint]map[uint]serviceSample
	routes   map[uint][]appproxy.RouteReport
}

// Keep only the latest authenticated snapshot, including an empty one from
// a stopped entry, an older agent or a tunnel that has just disappeared.
func (c *serviceCache) storeRoutes(server uint, reports []appproxy.RouteReport, now time.Time) {
	var next []appproxy.RouteReport
	seen := make(map[uint]bool)
	round := c.round.Load()
	for _, report := range reports {
		if report.ServiceRound != round || report.Services == nil || seen[report.RouteID] {
			continue
		}
		if report.Services = report.Services.ForRoute(now); report.Services == nil {
			continue
		}
		seen[report.RouteID] = true
		next = append(next, report)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if n := len(c.routes[server]); n != len(next) {
		log.Printf("cluster: server=%d VPN route reports=%d", server, len(next))
	}
	if len(next) == 0 {
		delete(c.routes, server)
		return
	}
	if c.routes == nil {
		c.routes = make(map[uint][]appproxy.RouteReport)
	}
	c.routes[server] = next
}

func (r *Registry) RouteReports(server uint, now time.Time) []appproxy.RouteReport {
	r.services.mu.RLock()
	reports := r.services.routes[server]
	r.services.mu.RUnlock()
	var current []appproxy.RouteReport
	for _, report := range reports {
		if report.ServiceRound == r.services.round.Load() && report.Services.ForRoute(now) != nil {
			current = append(current, report)
		}
	}
	return current
}

type serviceSample struct {
	revision uint
	port     int
	round    int64
	results  appproxy.ServiceResults
}

func (c *serviceCache) store(server uint, reports []appproxy.Report) {
	next := make(map[uint]serviceSample)
	for _, report := range reports {
		if report.Services == nil || report.State != "running" || report.Used < 0 || report.ServiceRound != c.round.Load() {
			continue
		}
		next[report.ID] = serviceSample{report.Revision, report.Port, report.ServiceRound, *report.Services}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(next) == 0 {
		delete(c.byServer, server)
		return
	}
	if c.byServer == nil {
		c.byServer = make(map[uint]map[uint]serviceSample)
	}
	c.byServer[server] = next
}

func (r *Registry) ProxyServices(p models.AppProxy, now time.Time) *appproxy.ServiceResults {
	r.services.mu.RLock()
	s, ok := r.services.byServer[p.ServerID][p.ID]
	r.services.mu.RUnlock()
	if !ok || s.revision != p.Revision || s.port != p.Port || s.round != r.services.round.Load() {
		return nil
	}
	return s.results.ForProxy(p.Kind, now)
}

// Coalesce repeated clicks across tabs. Echoing the round prevents a delayed
// heartbeat from repopulating the list with pre-refresh measurements.
func (r *Registry) RefreshProxyServices() {
	last := r.services.round.Load()
	now := time.Now().UnixMilli()
	if now-last >= 15000 {
		r.services.round.CompareAndSwap(last, now)
	}
}
