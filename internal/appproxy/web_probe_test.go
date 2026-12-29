package appproxy

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"
)

type webProbeTransport func(*http.Request) (*http.Response, error)

func (f webProbeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWebProbeLatency(t *testing.T) {
	for _, tc := range []struct {
		target, method, address string
		status                  int
		redirect                string
		available               bool
	}{
		{"yandex", "HEAD", "https://ya.ru/", 200, "", true},
		{"yandex", "HEAD", "https://ya.ru/", 302, "https://yandex.ru/", true},
		{"yandex", "HEAD", "https://ya.ru/", 301, "https://notyandex.ru/", false},
		{"mail", "HEAD", "https://mail.ru/", 200, "", true},
		{"mail", "HEAD", "https://mail.ru/", 307, "/ru", true},
		{"mail", "HEAD", "https://mail.ru/", 302, "http://mail.ru/", false},
		{"mail", "HEAD", "https://mail.ru/", 302, "https://mail.ru@other.example/", false},
		{"mail", "HEAD", "https://mail.ru/", 302, "", false},
		{"mail", "HEAD", "https://mail.ru/", 403, "", false},
		{"youtube", "GET", "https://www.youtube.com/generate_204", 204, "", true},
		{"youtube", "GET", "https://www.youtube.com/generate_204", 200, "", false},
		{"youtube", "GET", "https://www.youtube.com/generate_204", 302, "/", false},
		{"youtube", "GET", "https://www.youtube.com/generate_204", 503, "", false},
	} {
		calls := 0
		tr := webProbeTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Method != tc.method || r.URL.String() != tc.address || len(r.Header) > 0 {
				t.Fatalf("unexpected request %v", r)
			}
			return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": {tc.redirect}}, Body: http.NoBody}, nil
		})
		ms := webProbeLatency(t.Context(), tr, tc.target)
		if calls != 1 || (ms > 0) != tc.available || ms < 0 || ms > 10000 {
			t.Errorf("probe %+v returned %d ms after %d requests", tc, ms, calls)
		}
	}
}

func TestProbeWebUsesRoute(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1234")
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	type attempt struct {
		network, addr string
		bounded       bool
	}
	dials := make(chan attempt, 2)
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		_, bounded := ctx.Deadline()
		dials <- attempt{network, addr, bounded}
		return nil, net.ErrClosed
	}
	if probeWeb(ctx, dial, "https://other.example/") != 0 || len(dials) != 0 {
		t.Fatal("unknown target triggered a request")
	}
	if probeWeb(ctx, dial, "youtube") != 0 || len(dials) != 1 || <-dials != (attempt{"tcp", "www.youtube.com:443", true}) {
		t.Fatal("wrong dial target, missing deadline or failed request counted as success")
	}
}

func TestWebProbeDetectsCaptcha(t *testing.T) {
	tr := webProbeTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://ya.ru/showcaptcha?retpath=test"}}, Body: http.NoBody}, nil
	})
	if webProbeLatency(t.Context(), tr, "yandex") != captchaRequired {
		t.Fatal("human verification counted as ordinary access")
	}
}
