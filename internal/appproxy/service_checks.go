package appproxy

import (
	"context"
	"log"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/9seconds/mtg/v2/essentials"
	"github.com/9seconds/mtg/v2/mtglib/dcprobe"
)

const telegramDCCount = 5

// Times are milliseconds to a verified response. Zero means no valid reply.
// Omitted fields indicate that the service was not tested.
type ServiceResults struct {
	CheckedAt   time.Time `json:"checkedAt"`
	Telegram    int       `json:"telegram"`              // DC2 for pre-v2.1.51 readers
	TelegramDCs []int     `json:"telegramDCs,omitempty"` // DC1 through DC5, in order
	*WebResults
}

type WebResults struct {
	YouTube int `json:"youtube"`
	*SiteResults
}

// Keep this group optional so reports from older agents do not appear
// to have failed all of the new HTTP checks.
type SiteResults struct {
	Lenta   int `json:"lenta"`
	Rambler int `json:"rambler"`
	ChatGPT int `json:"chatgpt"`
	Gemini  int `json:"gemini"`
	GitHub  int `json:"github"`
}

func (s ServiceResults) forKind(kind string) *ServiceResults {
	if kind == "mtproto" {
		s.WebResults = nil
	} else if s.WebResults == nil {
		return nil
	}
	return &s
}

// Validate untrusted agent data again when rendering the current proxy.
func (s ServiceResults) ForProxy(kind string, now time.Time) *ServiceResults {
	valid := func(ms int) bool { return ms >= 0 && ms <= 10000 }
	if age := now.Sub(s.CheckedAt); age > 3*time.Minute || age < -15*time.Second || !valid(s.Telegram) {
		return nil
	}
	if dcs := s.TelegramDCs; dcs != nil {
		if len(dcs) != telegramDCCount || dcs[1] != s.Telegram {
			return nil
		}
		for _, ms := range dcs {
			if !valid(ms) {
				return nil
			}
		}
	}
	if w := s.WebResults; w != nil {
		if !valid(w.YouTube) {
			return nil
		}
		if sites := w.SiteResults; sites != nil && (!valid(sites.Lenta) || !valid(sites.Rambler) ||
			!valid(sites.ChatGPT) || !valid(sites.Gemini) || !valid(sites.GitHub)) {
			return nil
		}
	}
	return s.forKind(kind)
}

type probePath struct {
	route, exit uint
	endpoint    string
}

// VPN measurements were introduced after the full web and five-DC batch.
func (s ServiceResults) ForRoute(now time.Time) *ServiceResults {
	if s.WebResults == nil || s.SiteResults == nil || len(s.TelegramDCs) != telegramDCCount {
		return nil
	}
	return s.ForProxy("socks5", now)
}

func (t *task) probePath() (probePath, bool) {
	if t.cfg.ExitID == 0 {
		return probePath{}, true
	}
	if t.route == nil || t.cfg.RouteID == 0 {
		return probePath{}, false
	}
	p := probePath{route: t.cfg.RouteID, exit: t.cfg.ExitID}
	p.endpoint = t.route(p.route, p.exit)
	return p, p.endpoint != ""
}

type routeCheck struct {
	round   int64
	web     bool
	running bool
	cancel  context.CancelFunc
	result  *ServiceResults
}

// CheckServices is called after each sync. A shared path costs one set of
// requests regardless of the number of users, listeners or protocols.
func (m *Manager) CheckServices(round int64) {
	m.scheduleChecks(round, time.Now(), measurePath)
}

func (m *Manager) scheduleChecks(round int64, now time.Time, measure func(context.Context, probePath, bool) ServiceResults) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.checks == nil {
		m.checks = make(map[probePath]*routeCheck)
		m.probeSlots = make(chan struct{}, 4)
	}
	wanted := map[probePath]bool{}
	paths, _ := m.vpnPaths()
	for _, path := range paths {
		wanted[path] = true
	}
	for _, t := range m.tasks {
		if t.state != "running" || t.reason(now) != "" {
			continue
		}
		if path, ok := t.probePath(); ok {
			wanted[path] = wanted[path] || t.cfg.Kind != "mtproto"
		}
	}
	for path, c := range m.checks {
		if web, ok := wanted[path]; !ok || web != c.web || round != c.round {
			c.cancel()
			delete(m.checks, path)
		}
	}
	for path, web := range wanted {
		c := m.checks[path]
		if c != nil && (c.running || now.Sub(c.result.CheckedAt) < 2*time.Minute) {
			continue
		}
		ctx, cancel := context.WithCancel(m.ctx)
		check := &routeCheck{round: round, web: web, running: true, cancel: cancel}
		if c != nil {
			// Keep the last reading visible while a periodic check is in flight.
			check.result = c.result
		}
		m.checks[path] = check
		go func() {
			defer cancel()
			select {
			case <-ctx.Done():
				return
			case m.probeSlots <- struct{}{}:
				defer func() { <-m.probeSlots }()
			}
			if ctx.Err() != nil {
				return
			}
			result := measure(ctx, path, web)
			m.mu.Lock()
			if ctx.Err() != nil || m.checks[path] != check {
				m.mu.Unlock()
				return
			}
			previous := check.result
			check.result, check.running = &result, false
			m.mu.Unlock()
			// Record initial reachability and transitions, not every poll or access.
			if previous == nil || previous.availability() != result.availability() {
				result.logPath(path)
			}
		}()
	}
}

type serviceAvailability struct {
	telegram [telegramDCCount]bool
	web      [6]bool
}

func (s ServiceResults) availability() serviceAvailability {
	var a serviceAvailability
	a.telegram[1] = s.Telegram > 0
	if len(s.TelegramDCs) == telegramDCCount {
		for i, ms := range s.TelegramDCs {
			a.telegram[i] = ms > 0
		}
	}
	if s.WebResults != nil {
		a.web[0] = s.YouTube > 0
		if s.SiteResults != nil {
			a.web[1], a.web[2] = s.Lenta > 0, s.Rambler > 0
			a.web[3], a.web[4], a.web[5] = s.ChatGPT > 0, s.Gemini > 0, s.GitHub > 0
		}
	}
	return a
}

func (s ServiceResults) logPath(path probePath) {
	value := func(ms int) string {
		if ms == 0 {
			return "unavailable"
		}
		return strconv.Itoa(ms) + "ms"
	}
	telegram := ""
	for i, ms := range s.TelegramDCs {
		telegram += " dc" + strconv.Itoa(i+1) + "=" + value(ms)
	}
	if telegram == "" {
		telegram = " dc2=" + value(s.Telegram)
	}
	web := ""
	if s.WebResults != nil {
		web = " youtube=" + value(s.YouTube)
		if s.SiteResults != nil {
			web += " lenta=" + value(s.Lenta) + " rambler=" + value(s.Rambler) + " chatgpt=" + value(s.ChatGPT) +
				" gemini=" + value(s.Gemini) + " github=" + value(s.GitHub)
		}
	}
	log.Printf("proxy: route=%d exit=%d telegram%s%s", path.route, path.exit, telegram, web)
}

func measurePath(parent context.Context, path probePath, web bool) ServiceResults {
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()
	// Bind to the exact SOCKS endpoint at dispatch. A missing cascade must
	// never silently turn a failed check into a successful direct connection.
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		return dialPublic(ctx, network, addr, path.connect)
	}
	results := ServiceResults{TelegramDCs: make([]int, telegramDCCount)}
	var wg sync.WaitGroup
	// Each DC has its own connection. A silent DC cannot delay the others
	// or extend the shared deadline for this route.
	for i := range results.TelegramDCs {
		wg.Go(func() { results.TelegramDCs[i] = probeTelegram(ctx, i+1, dial) })
	}
	if web {
		w := &WebResults{SiteResults: &SiteResults{}}
		results.WebResults = w
		wg.Go(func() { w.Lenta = probeWeb(ctx, dial, "lenta") })
		wg.Go(func() { w.Rambler = probeWeb(ctx, dial, "rambler") })
		wg.Go(func() { w.YouTube = probeWeb(ctx, dial, "youtube") })
		wg.Go(func() { w.ChatGPT = probeWeb(ctx, dial, "chatgpt") })
		wg.Go(func() { w.Gemini = probeWeb(ctx, dial, "gemini") })
		wg.Go(func() { w.GitHub = probeWeb(ctx, dial, "github") })
	}
	wg.Wait()
	results.Telegram = results.TelegramDCs[1]
	results.CheckedAt = time.Now().UTC()
	return results
}

func probeTelegram(ctx context.Context, dc int, dial func(context.Context, string, string) (net.Conn, error)) int {
	// No customer secret or Telegram account is involved. These checks do
	// not generate per-key activity or consume the user's traffic budget.
	addresses := essentials.TelegramCoreAddresses[dc]
	if len(addresses) == 0 {
		return 0
	}
	start := time.Now()
	c, err := dial(ctx, "tcp", addresses[0])
	if err != nil {
		return 0
	}
	defer c.Close()
	if _, err := dcprobe.Probe(ctx, c, dc); err != nil {
		return 0
	}
	return int(min(10000, max(1, time.Since(start).Milliseconds())))
}
