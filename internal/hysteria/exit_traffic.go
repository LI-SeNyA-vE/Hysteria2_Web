package hysteria

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/netip"
	"os"
	"time"
)

// ExitTraffic includes all bytes through the shared relay account, including
// service checks and proxies. It must never be added to entry usage or quotas.
type ExitTraffic struct {
	CheckedAt  time.Time `json:"checkedAt"`
	IntervalMS int64     `json:"intervalMs,omitempty"`
	Bytes      int64     `json:"bytes"`
}

type exitTrafficWindow struct {
	child *os.Process
	at    time.Time
	total Traffic
}

// ReadExitTraffic only reads cumulative counters; a missing result breaks the
// interval. Network I/O is outside the process lock.
func (m *Manager) ReadExitTraffic(secret string) *ExitTraffic {
	m.mu.Lock()
	child := m.currentChildLocked()
	m.mu.Unlock()

	var total *Traffic
	if child != nil && secret != "" {
		total = m.exitCounters(secret)
	}
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	last := m.exitTraffic
	m.exitTraffic = exitTrafficWindow{}
	if total == nil || child != m.currentChildLocked() {
		return nil
	}
	m.exitTraffic = exitTrafficWindow{child: child, at: now, total: *total}
	elapsed := now.Sub(last.at)
	if last.child != child || elapsed < 5*time.Second || elapsed > 15*time.Second {
		return nil
	}
	tx, rx := total.TX-last.total.TX, total.RX-last.total.RX
	if tx < 0 || rx < 0 || tx > math.MaxInt64-rx {
		return nil
	}
	return &ExitTraffic{CheckedAt: now.UTC(), IntervalMS: elapsed.Milliseconds(), Bytes: tx + rx}
}

func (m *Manager) exitCounters(secret string) *Traffic {
	addr, err := netip.ParseAddrPort(m.statsAddr)
	if err != nil || !addr.Addr().IsLoopback() {
		return nil
	}
	req, err := http.NewRequest(http.MethodGet, "http://"+m.statsAddr+"/traffic", nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", secret)
	client := http.Client{Timeout: 500 * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	// The exit has one relay account. Empty statistics before its first
	// connection are valid, but partial or malformed counters are unknown.
	var counters map[string]struct{ TX, RX *int64 }
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
	if err != nil || len(body) > 4096 || json.Unmarshal(body, &counters) != nil || counters == nil || len(counters) > 1 {
		return nil
	}
	for _, v := range counters {
		if v.TX == nil || v.RX == nil || *v.TX < 0 || *v.RX < 0 {
			return nil
		}
		return &Traffic{TX: *v.TX, RX: *v.RX}
	}
	return &Traffic{}
}
