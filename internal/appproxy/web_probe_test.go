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
		{"gemini", "https://gemini.google.com/app", `<html><base href='https://gemini.google.com/'><script>let messages=["unsupported_country","not available in your country","checking your browser","challenge"]</script><p>Choose your country</p>`},
		{"chatgpt", "https://chatgpt.com/", `<html><title>ChatGPT</title><!-- unsupported_country --><script src="/cdn-cgi/challenge-platform/scripts/jsd/main.js"></script>`},
		{"gemini", "https://gemini.google.com/app", "<html>Gemini isn't currently available in your browser."},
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
			if ms, issue := webProbeLatency(t.Context(), tr, tc.target); ms < 1 || ms > 10000 || issue != "" || int(body.Size())-body.Len() > 4096 {
				t.Fatalf("latency %d, issue %q or oversized read", ms, issue)
			}
		})
	}
}

func TestWebProbeRejectsBlockedOrUnexpectedResponses(t *testing.T) {
	for _, tc := range []struct {
		target                     string
		status                     int
		typ, body, mitigated, want string
	}{
		{"chatgpt", 200, "text/html", "<html>ChatGPT<title>Just a moment...</title>", "", "challenge"},
		{"chatgpt", 200, "text/html", "<html>ChatGPT", "challenge", "challenge"},
		{"chatgpt", 403, "text/html", "<html>ChatGPT", "challenge", "challenge"},
		{"chatgpt", 403, "text/html", `<html>ChatGPT<form id="challenge-form">`, "", "challenge"},
		{"chatgpt", 200, "text/html", `<html>ChatGPT<script src="/cdn-cgi/challenge-platform/h/g/orchestrate/foo"></script>`, "", "challenge"},
		{"chatgpt", 200, "text/html", "<html>ChatGPT unsupported_country", "", "region"},
		{"chatgpt", 403, "application/json", `{"error":{"code":"unsupported_country_region_territory"}}`, "", "region"},
		{"chatgpt", 403, "text/html", "<title>Access denied</title>Unsupported country, region, or territory", "", "region"},
		{"chatgpt", 403, "text/html", "<html><script>let error='unsupported_country'</script>ChatGPT", "", "denied"},
		{"gemini", 200, "text/html", "<html>Gemini not available in your country", "", "region"},
		{"gemini", 200, "text/html", "<html>Gemini isn’t currently available in <b>your region</b>", "", "region"},
		{"gemini", 200, "text/html", "<html>Gemini isn&#39;t available in your country yet", "", "region"},
		{"gemini", 200, "text/html", "<html>Gemini пока не поддерживается в вашей стране.", "", "region"},
		{"gemini", 451, "text/plain", "Gemini недоступен в вашем регионе", "", "region"},
		{"gemini", 451, "text/plain", "Unavailable", "", "denied"},
		{"github", 200, "text/html", "<html>Account validation required", "", "unexpected"},
		{"github", 403, "text/html", "<html>GitHub", "", "denied"},
		{"github", 429, "text/html", "<html>GitHub", "", "rate_limit"},
		{"github", 200, "application/json", "<html>GitHub", "", "unexpected"},
		{"lenta", 302, "text/html", "<html>Lenta.ru", "", "redirect"},
		{"rambler", 200, "text/html", "<html>Rambler. Доступ ограничен", "", "denied"},
		{"rambler", 200, "text/html", "<html>Rambler. Подтвердите, что вы не робот", "", "challenge"},
		{"rambler", 200, "text/html", "", "", "unexpected"},
		{"youtube", 200, "text/html", "<html>YouTube", "", "unexpected"},
		{"youtube", 302, "", "", "", "redirect"},
		{"youtube", 503, "", "", "", "unexpected"},
	} {
		calls := 0
		body := strings.NewReader(tc.body)
		tr := webProbeTransport(func(*http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: tc.status, Header: http.Header{
				"Content-Type": {tc.typ}, "Cf-Mitigated": {tc.mitigated}, "Location": {"https://elsewhere.example/"},
			}, Body: io.NopCloser(body)}, nil
		})
		if ms, issue := webProbeLatency(t.Context(), tr, tc.target); ms != 0 || issue != tc.want || !validWebIssue(issue) || calls != 1 || int(body.Size())-body.Len() > 4096 {
			t.Errorf("probe %+v returned %d ms, issue %q, calls %d", tc, ms, issue, calls)
		}
	}
}

func TestValidWebIssue(t *testing.T) {
	if !validWebIssue("") {
		t.Fatal("empty issue rejected")
	}
	for _, issue := range []string{"403", "Denied", "region ", "timeout", "unknown", "challenge\n", "user-supplied message"} {
		if validWebIssue(issue) {
			t.Errorf("accepted untrusted issue %q", issue)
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
	if ms, issue := probeWeb(ctx, dial, "https://other.example/"); ms != 0 || issue != "" || len(dials) != 0 {
		t.Fatal("unknown target triggered a request")
	}
	if ms, issue := probeWeb(ctx, dial, "youtube"); ms != 0 || issue != "" || len(dials) != 1 || <-dials != (attempt{"tcp", "www.youtube.com:443", true}) {
		t.Fatal("wrong dial target, missing deadline or failed request counted as success")
	}
}
