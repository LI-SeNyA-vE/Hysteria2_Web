package hysteria

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"time"

	"hysteria2-web/internal/models"
)

// PollTrafficForever каждые 10 секунд опрашивает Traffic Stats API hysteria2
// и добавляет дельты в traffic_used_bytes пользователей.
func (m *Manager) PollTrafficForever(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if m.IsRunning() {
				m.pollOnce()
			}
		}
	}
}

func (m *Manager) pollOnce() {
	secret, err := m.db.GetSetting(models.SettingStatsSecret)
	if err != nil {
		secret = ""
	}

	for name, v := range m.ReadTraffic(secret) {
		if err := m.db.AddUsage(name, v.TX+v.RX); err != nil {
			log.Printf("stats: %v", err)
		}
	}
}

type Traffic struct {
	TX int64 `json:"tx"`
	RX int64 `json:"rx"`
}

func (m *Manager) ReadTraffic(secret string) map[string]Traffic {
	m.mu.Lock()
	child := m.trafficChildLocked()
	m.mu.Unlock()

	// Share the single destructive read with quota accounting.
	traffic := m.readTraffic(secret)
	m.recordTraffic(child, traffic, time.Now())
	return traffic
}

func (m *Manager) readTraffic(secret string) map[string]Traffic {
	if secret == "" {
		return nil
	}
	req, err := http.NewRequest(http.MethodGet, "http://"+m.statsAddr+"/traffic?clear=1", nil)
	if err != nil {
		return nil
	}
	// Hysteria2 Traffic Stats API: Authorization без "Bearer"
	req.Header.Set("Authorization", secret)

	resp, err := (&http.Client{Timeout: 2 * time.Second}).Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()

	var traffic map[string]Traffic
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&traffic) != nil {
		return nil
	}
	return traffic
}
