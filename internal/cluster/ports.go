package cluster

import (
	"context"
	"errors"
	"time"

	"hysteria2-web/internal/portcheck"
)

// Port probes travel over the agent's existing outbound heartbeat connection.
type PortProbe struct {
	ID          uint64 `json:"id"`
	Port        int    `json:"port"`
	Error       string `json:"error,omitempty"`
	Alternative int    `json:"alternative,omitempty"`
}

type pendingProbe struct {
	request PortProbe
	reply   chan PortProbe
}

func (r *Registry) CheckNodePort(ctx context.Context, name string, port int) error {
	r.probeMu.Lock()
	if !r.probeSupport[name] {
		// Older agents and nodes yet to report still use deferred configuration.
		r.probeMu.Unlock()
		return nil
	}
	if r.probes[name] != nil {
		r.probeMu.Unlock()
		return errors.New("на этом сервере уже проверяется порт, повторите сохранение позже")
	}
	r.probeID++
	pending := &pendingProbe{request: PortProbe{ID: r.probeID, Port: port}, reply: make(chan PortProbe, 1)}
	r.probes[name] = pending
	r.probeMu.Unlock()
	defer func() {
		r.probeMu.Lock()
		delete(r.probes, name)
		r.probeMu.Unlock()
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(22 * time.Second):
		return errors.New("нода не ответила на проверку UDP-порта. Проверьте связь и повторите сохранение")
	case result := <-pending.reply:
		if result.Alternative > 0 && result.Alternative <= 65535 && result.Alternative != port {
			return &portcheck.Conflict{Port: port, Alternative: result.Alternative}
		}
		if result.Error != "" {
			return errors.New(result.Error)
		}
		return nil
	}
}

func (r *Registry) portProbe(req HeartbeatRequest) *PortProbe {
	r.probeMu.Lock()
	defer r.probeMu.Unlock()
	r.probeSupport[req.Name] = req.SupportsPortCheck
	p := r.probes[req.Name]
	if p == nil {
		return nil
	}
	if got := req.PortResult; got != nil && got.ID == p.request.ID && got.Port == p.request.Port {
		select {
		case p.reply <- *got:
		default:
		}
		return nil
	}
	return &p.request
}
