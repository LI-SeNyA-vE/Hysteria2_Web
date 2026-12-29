package appproxy

import (
	"context"
	"encoding/base64"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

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
			task := task{ctx: context.Background(), cfg: models.AppProxy{Kind: tc.kind, Login: "u", Secret: "p"}}
			go func() { defer b.Close(); task.serve(b) }()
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
	task := task{ctx: context.Background(), cfg: models.AppProxy{Secret: mtglib.GenerateSecret("example.org").Hex()}}
	proxy, err := task.telegram()
	if err != nil {
		t.Fatal(err)
	}
	proxy.Shutdown()
}
