package appproxy

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

type webProbeTransport func(*http.Request) (*http.Response, error)

func (f webProbeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWebProbeLatency(t *testing.T) {
	for _, tc := range []struct {
		target, address, body string
	}{
		{"lenta", "https://lenta.ru/", "<html><title>Lenta.ru</title>"},
		{"rambler", "https://www.rambler.ru/", "<html lang=ru><title>Rambler</title>"},
		{"chatgpt", "https://chatgpt.com/", "<html><title>ChatGPT</title>"},
		{"gemini", "https://gemini.google.com/app", "<html><base href='https://gemini.google.com/'>"},
		{"github", "https://github.com/", "<HTML><title>GitHub</title>"},
		{"youtube", "https://www.youtube.com/generate_204", ""},
	} {
		t.Run(tc.target, func(t *testing.T) {
			status := http.StatusOK
			if tc.target == "youtube" {
				status = http.StatusNoContent
			}
			body := strings.NewReader(tc.body + strings.Repeat("x", 8192))
			tr := webProbeTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodGet || r.URL.String() != tc.address || len(r.Header) > 0 {
					t.Fatalf("unexpected request %v", r)
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}}, Body: io.NopCloser(body)}, nil
			})
			if ms := webProbeLatency(t.Context(), tr, tc.target); ms < 1 || ms > 10000 || int(body.Size())-body.Len() > 4096 {
				t.Fatalf("latency %d or oversized read", ms)
			}
		})
	}
}

func TestWebProbeRejectsBlockedOrUnexpectedResponses(t *testing.T) {
	for _, tc := range []struct {
		target               string
		status               int
		typ, body, mitigated string
	}{
		{"chatgpt", 200, "text/html", "<html>ChatGPT<title>Just a moment...</title>", ""},
		{"chatgpt", 200, "text/html", "<html>ChatGPT", "challenge"},
		{"chatgpt", 200, "text/html", "<html>ChatGPT unsupported_country", ""},
		{"gemini", 200, "text/html", "<html>Gemini not available in your country", ""},
		{"github", 200, "text/html", "<html>Account validation required", ""},
		{"github", 403, "text/html", "<html>GitHub", ""},
		{"github", 200, "application/json", "<html>GitHub", ""},
		{"lenta", 302, "text/html", "<html>Lenta.ru", ""},
		{"rambler", 200, "text/html", "<html>Rambler. Доступ ограничен", ""},
		{"rambler", 200, "text/html", "", ""},
		{"youtube", 200, "text/html", "<html>YouTube", ""},
		{"youtube", 302, "", "", ""},
		{"youtube", 503, "", "", ""},
	} {
		calls := 0
		tr := webProbeTransport(func(*http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: tc.status, Header: http.Header{
				"Content-Type": {tc.typ}, "Cf-Mitigated": {tc.mitigated}, "Location": {"https://elsewhere.example/"},
			}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})
		if webProbeLatency(t.Context(), tr, tc.target) != 0 || calls != 1 {
			t.Fatalf("unexpected success or redirect: %+v", tc)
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
