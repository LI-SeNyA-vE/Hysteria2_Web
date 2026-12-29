package appproxy

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"io"
	"net"
	"sync/atomic"
	"time"

	"github.com/9seconds/mtg/v2/antireplay"
	"github.com/9seconds/mtg/v2/essentials"
	"github.com/9seconds/mtg/v2/logger"
	"github.com/9seconds/mtg/v2/mtglib"
	network "github.com/9seconds/mtg/v2/network/v2"
)

type addresses bool

func (a addresses) Contains(net.IP) bool { return bool(a) }
func (addresses) Run(time.Duration)      {}
func (addresses) Shutdown()              {}

const telegramDialTimeout = 8 * time.Second

// Each access has its own activity, even when many secrets share a port.
// Retain only timestamps, never the source IP, DC or contents of a stream.
type telegramActivity struct {
	hello, rejected, dialing, failed, connected, reply atomic.Int64
}

func (a *telegramActivity) Send(_ context.Context, event mtglib.Event) {
	switch e := event.(type) {
	case mtglib.EventStart:
		a.hello.Store(e.Timestamp().UnixNano())
	case mtglib.EventDomainFronting:
		a.rejected.Store(e.Timestamp().UnixNano())
	case mtglib.EventConnectedToDC:
		a.connected.Store(e.Timestamp().UnixNano())
	case mtglib.EventTraffic:
		if e.IsRead && e.Traffic > 0 {
			a.reply.Store(e.Timestamp().UnixNano())
		}
	}
}

func (a *telegramActivity) status(now time.Time) string {
	// Parallel media connections should not mask a recent real response.
	cutoff := now.Add(-2 * time.Minute).UnixNano()
	if a.reply.Load() > cutoff {
		return "answered"
	}
	hello, rejected := a.hello.Load(), a.rejected.Load()
	dialing, failed, connected := a.dialing.Load(), a.failed.Load(), a.connected.Load()
	last := max(hello, rejected, dialing, failed, connected)
	switch {
	case last <= cutoff:
		return "idle"
	case last == rejected:
		return "rejected"
	case last == failed:
		return "dial_failed"
	case last == connected && last < now.Add(-15*time.Second).UnixNano():
		return "silent"
	case last == hello && last < now.Add(-10*time.Second).UnixNano():
		return "incomplete"
	default:
		return "connecting"
	}
}

type telegramNet struct {
	mtglib.Network
	task *task
}

func (n telegramNet) Dial(network, addr string) (essentials.Conn, error) {
	return n.DialContext(n.task.ctx, network, addr)
}
func (n telegramNet) DialContext(ctx context.Context, network, addr string) (essentials.Conn, error) {
	n.task.telegramActivity.dialing.Store(time.Now().UnixNano())
	// mtg calls Dial with the access lifetime. Bound each SOCKS CONNECT so
	// an unreachable address cannot stall all subsequent DC addresses.
	ctx, cancel := context.WithTimeout(ctx, telegramDialTimeout)
	defer cancel()
	var c net.Conn
	var err error
	if n.task.cfg.ExitID != 0 {
		c, err = n.task.connect(ctx, network, addr)
	} else {
		c, err = n.Network.DialContext(ctx, network, addr)
	}
	if err != nil {
		n.task.telegramActivity.failed.Store(time.Now().UnixNano())
		return nil, err
	}
	return essentials.WrapNetConn(meter{c, n.task}), nil
}

// Invalid handshakes must never be forwarded to another service.
func (telegramNet) NativeDialer() *net.Dialer { return &net.Dialer{Deadline: time.Unix(1, 0)} }
func (t *task) telegram() (*mtglib.Proxy, error) {
	secret, err := mtglib.ParseSecret(t.cfg.Secret)
	if err != nil {
		return nil, err
	}
	base := network.New(net.DefaultResolver, "", telegramDialTimeout, 10*time.Second, 5*time.Minute, net.KeepAliveConfig{Enable: true})
	return mtglib.NewProxy(mtglib.ProxyOpts{
		Secret:               secret,
		Network:              telegramNet{base, t},
		AntiReplayCache:      antireplay.NewStableBloomFilter(128<<10, 0.001),
		IPAllowlist:          addresses(true),
		IPBlocklist:          addresses(false),
		EventStream:          &t.telegramActivity,
		PreferIP:             "prefer-ipv4",
		Logger:               logger.NewNoopLogger(),
		Concurrency:          128,
		TolerateTimeSkewness: time.Minute,
		HandshakeTimeout:     10 * time.Second,
	})
}
func serveTelegram(p *mtglib.Proxy, c net.Conn) { p.ServeConn(essentials.WrapNetConn(c)) }

type bufferedConn struct {
	net.Conn
	reader io.Reader
}

func (c bufferedConn) Read(p []byte) (int, error) { return c.reader.Read(p) }

// Select a known account by the MTG ClientHello MAC. mtglib still verifies the
// complete original record, including the host, timestamp and replay check.
func telegramAccount(record []byte, accounts []*task) *task {
	const offset = 11
	if len(record) < offset+32 || record[0] != 22 || record[5] != 1 {
		return nil
	}
	var zeros [32]byte
	for _, a := range accounts {
		key, err := mtglib.ParseSecret(a.cfg.Secret)
		if err != nil {
			continue
		}
		mac := hmac.New(sha256.New, key.Key[:])
		mac.Write(record[:offset])
		mac.Write(zeros[:])
		mac.Write(record[offset+32:])
		if hmac.Equal(mac.Sum(nil)[:28], record[offset:offset+28]) {
			return a
		}
	}
	return nil
}
func dispatchTelegram(c net.Conn, accounts []*task) {
	// Reassemble fragmented TLS records using the same normalized header as mtglib.
	var wire bytes.Buffer
	record := []byte{22, 3, 1, 0, 0}
	for len(wire.Bytes()) < 65536 {
		var h [5]byte
		if _, err := io.ReadFull(c, h[:]); err != nil || h[0] != 22 {
			return
		}
		size := int(binary.BigEndian.Uint16(h[3:]))
		if size == 0 || size > 16384 {
			return
		}
		wire.Write(h[:])
		part := make([]byte, size)
		if _, err := io.ReadFull(c, part); err != nil {
			return
		}
		wire.Write(part)
		record = append(record, part...)
		if len(record) < 9 {
			continue
		}
		length := int(binary.BigEndian.Uint32(record[5:9])&0xffffff) + 4
		if length > 65535 {
			return
		}
		if len(record) < length+5 {
			continue
		}
		binary.BigEndian.PutUint16(record[3:5], uint16(length))
		t := telegramAccount(record[:5+length], accounts)
		if t == nil {
			return
		}
		t.telegramMu.RLock()
		defer t.telegramMu.RUnlock()
		if t.ctx.Err() != nil {
			return
		}
		defer context.AfterFunc(t.ctx, func() { c.Close() })()
		c.SetDeadline(time.Time{})
		serveTelegram(t.telegramProxy, bufferedConn{c, io.MultiReader(&wire, c)})
		return
	}
}
