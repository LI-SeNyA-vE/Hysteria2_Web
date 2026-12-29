package appproxy

import (
	"context"
	"net"
	"time"

	"github.com/9seconds/mtg/v2/antireplay"
	"github.com/9seconds/mtg/v2/essentials"
	"github.com/9seconds/mtg/v2/events"
	"github.com/9seconds/mtg/v2/logger"
	"github.com/9seconds/mtg/v2/mtglib"
	network "github.com/9seconds/mtg/v2/network/v2"
)

type addresses bool

func (a addresses) Contains(net.IP) bool { return bool(a) }
func (addresses) Run(time.Duration)      {}
func (addresses) Shutdown()              {}

type telegramNet struct {
	mtglib.Network
	task *task
}

func (n telegramNet) Dial(network, addr string) (essentials.Conn, error) {
	return n.DialContext(n.task.ctx, network, addr)
}
func (n telegramNet) DialContext(ctx context.Context, network, addr string) (essentials.Conn, error) {
	c, err := n.Network.DialContext(ctx, network, addr)
	if err != nil {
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
	base := network.New(net.DefaultResolver, "", 8*time.Second, 10*time.Second, 5*time.Minute, net.KeepAliveConfig{Enable: true})
	return mtglib.NewProxy(mtglib.ProxyOpts{
		Secret:           secret,
		Network:          telegramNet{base, t},
		AntiReplayCache:  antireplay.NewStableBloomFilter(128<<10, 0.001),
		IPAllowlist:      addresses(true),
		IPBlocklist:      addresses(false),
		EventStream:      events.NewNoopStream(),
		Logger:           logger.NewNoopLogger(),
		Concurrency:      128,
		HandshakeTimeout: 10 * time.Second,
	})
}
func serveTelegram(p *mtglib.Proxy, c net.Conn) { p.ServeConn(essentials.WrapNetConn(c)) }
