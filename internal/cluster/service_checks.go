package cluster

import (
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
