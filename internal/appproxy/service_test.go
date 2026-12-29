package appproxy

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/9seconds/mtg/v2/essentials"
	"github.com/9seconds/mtg/v2/mtglib"
	"hysteria2-web/internal/models"
)

func TestAuthenticationAndRestrictedTargets(t *testing.T) {
	basic := base64.StdEncoding.EncodeToString([]byte("u:p"))
	for _, tc := range []struct {
		kind              string
		requests, replies []string
	}{
		{"http", []string{"CONNECT 127.0.0.1:8080 HTTP/1.1\r\n\r\n"}, []string{"HTTP/1.1 407"}},
		{"http", []string{"CONNECT 127.0.0.1:8080 HTTP/1.1\r\nProxy-Authorization: Basic " + basic + "\r\n\r\n"}, []string{"HTTP/1.1 502"}},
		{"socks5", []string{"\x05\x01\x00"}, []string{"\x05\xff"}},
		{"socks5", []string{"\x05\x01\x02", "\x01\x01u\x01x"}, []string{"\x05\x02", "\x01\x01"}},
		{"socks5", []string{"\x05\x01\x02", "\x01\x01u\x01p", "\x05\x01\x00\x01\x7f\x00\x00\x01\x01\xbb"}, []string{"\x05\x02", "\x01\x00", "\x05\x02"}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			a, b := net.Pipe()
			defer a.Close()
			a.SetDeadline(time.Now().Add(2 * time.Second))
			account := task{ctx: context.Background(), cfg: models.AppProxy{Kind: tc.kind, Login: "u", Secret: "p"}}
			go func() { defer b.Close(); serveAccounts(b, []*task{&account}) }()
			for i, request := range tc.requests {
				if _, err := io.WriteString(a, request); err != nil {
					t.Fatal(err)
				}
				buf := make([]byte, len(tc.replies[i]))
				if _, err := io.ReadFull(a, buf); err != nil || string(buf) != tc.replies[i] {
					t.Fatalf("%x: %v", buf, err)
				}
			}
		})
	}
	for _, raw := range strings.Fields("::1 ::ffff:127.0.0.1 10.1.1.1 100.64.1.1 169.254.169.254 fc00::1 168.63.129.16 64:ff9b::a00:1") {
		if public(netip.MustParseAddr(raw)) {
			t.Fatal(raw)
		}
	}
}
func TestBudget(t *testing.T) {
	m := meter{t: &task{cfg: models.AppProxy{Enabled: true, Limit: 100}}}
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() { m.claim(13) })
	}
	wg.Wait()
	if m.t.used.Load() != 100 || m.t.reason(time.Now()) != "limit" {
		t.Fatal("quota")
	}
	now := time.Now()
	m.t.cfg.Expires = &now
	if m.t.reason(now) != "expired" {
		t.Fatal("expiry")
	}
}
func TestTelegramConfig(t *testing.T) {
	task := task{ctx: context.Background(), cfg: models.AppProxy{Kind: "mtproto", Secret: mtglib.GenerateSecret("example.org").Hex()}}
	proxy, err := task.telegram()
	if err != nil {
		t.Fatal(err)
	}
	proxy.Shutdown()
}

type deadlineNetwork struct {
	mtglib.Network
	deadline time.Time
}

func (n *deadlineNetwork) DialContext(ctx context.Context, _, _ string) (essentials.Conn, error) {
	n.deadline, _ = ctx.Deadline()
	return nil, net.ErrClosed
}

func TestTelegramActivity(t *testing.T) {
	a := &task{ctx: t.Context()}
	activity := &a.telegramActivity
	check := func(at time.Time, want string) {
		t.Helper()
		if got := activity.status(at); got != want {
			t.Fatalf("telegram status = %s, want %s", got, want)
		}
	}
	now := time.Now()
	check(now, "idle")
	activity.Send(t.Context(), mtglib.NewEventStart("a", nil))
	check(time.Now(), "connecting")
	check(now.Add(time.Minute), "incomplete")
	activity.Send(t.Context(), mtglib.NewEventDomainFronting("a"))
	check(time.Now(), "rejected")

	base := &deadlineNetwork{}
	n := telegramNet{base, a}
	if _, err := n.Dial("tcp4", "test"); err == nil || base.deadline.IsZero() || time.Until(base.deadline) > telegramDialTimeout {
		t.Fatal("expected a bounded DC dial")
	}
	check(time.Now(), "dial_failed")
	activity.Send(t.Context(), mtglib.NewEventConnectedToDC("b", nil, 2))
	activity.Send(t.Context(), mtglib.NewEventTraffic("b", 128, false))
	check(now.Add(time.Minute), "silent")
	activity.Send(t.Context(), mtglib.NewEventTraffic("b", 128, true))
	activity.Send(t.Context(), mtglib.NewEventStart("c", nil))
	check(time.Now(), "answered")
	check(now.Add(3*time.Minute), "idle")
}

func TestTelegramSOCKSDeadline(t *testing.T) {
	ln := loopbackListener(t)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		// Accept the greeting but never confirm CONNECT.
		if _, err := io.ReadFull(c, make([]byte, 3)); err == nil {
			c.Write([]byte{5, 0})
			io.Copy(io.Discard, c)
		}
	}()
	a := &task{cfg: models.AppProxy{RouteID: 2, ExitID: 3}, route: func(uint, uint) string { return ln.Addr().String() }}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := (telegramNet{task: a}).DialContext(ctx, "tcp4", "192.0.2.1:443")
	if err == nil || time.Since(start) > 2*time.Second || a.telegramActivity.status(time.Now()) != "dial_failed" {
		t.Fatal("SOCKS did not respect caller deadline")
	}
}

type testPeer struct{ net.Conn }

func (testPeer) RemoteAddr() net.Addr { return &net.TCPAddr{IP: net.IPv4(192, 0, 2, 2), Port: 443} }

func TestSharedTelegram(t *testing.T) {
	var accounts []*task
	for range 2 {
		a := &task{ctx: t.Context(), cfg: models.AppProxy{Kind: "mtproto", Secret: mtglib.GenerateSecret("example.org").Hex()}}
		p, err := a.telegram()
		if err != nil {
			t.Fatal(err)
		}
		defer p.Shutdown()
		a.telegramProxy = p
		accounts = append(accounts, a)
	}
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	client.SetDeadline(time.Now().Add(3 * time.Second))
	go tls.Client(client, &tls.Config{ServerName: "example.org"}).Handshake()
	header := make([]byte, 5)
	if _, err := io.ReadFull(server, header); err != nil {
		t.Fatal(err)
	}
	data := append(header, make([]byte, int(binary.BigEndian.Uint16(header[3:])))...)
	if _, err := io.ReadFull(server, data[5:]); err != nil {
		t.Fatal(err)
	}
	server.Close()
	secret, _ := mtglib.ParseSecret(accounts[1].cfg.Secret)
	clear(data[11:43])
	mac := hmac.New(sha256.New, secret.Key[:])
	mac.Write(data)
	copy(data[11:43], mac.Sum(nil))
	binary.LittleEndian.PutUint32(data[39:43], binary.LittleEndian.Uint32(data[39:43])^uint32(time.Now().Add(19*time.Second).Unix()))
	if telegramAccount(data, accounts) != accounts[1] {
		t.Fatal("wrong account")
	}
	for _, want := range []bool{true, false} {
		a, b := net.Pipe()
		a.SetDeadline(time.Now().Add(3 * time.Second))
		go func() { defer b.Close(); serveAccounts(testPeer{b}, accounts) }()
		if _, err := a.Write(data); err != nil {
			t.Fatal(err)
		}
		var response [6]byte
		_, err := io.ReadFull(a, response[:])
		a.Close()
		if ok := err == nil && response[0] == 22 && response[5] == 2; ok != want {
			t.Fatalf("expected welcome %t got %x %v", want, response, err)
		}
	}
}

func TestUnavailableRoute(t *testing.T) {
	a := task{cfg: models.AppProxy{RouteID: 4, ExitID: 5}, route: func(id, exit uint) string {
		if id != 4 || exit != 5 {
			t.Fatal("wrong path")
		}
		return ""
	}}
	if _, err := a.connect(t.Context(), "tcp", "127.0.0.1:1"); err != net.ErrClosed {
		t.Fatal("unexpected fallback", err)
	}
}
