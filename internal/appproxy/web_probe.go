package appproxy

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// Only these public pages can be requested. Neither agents nor the admin API
// can pass an arbitrary URL or a redirect destination to the route dialer.
var webTargets = map[string]struct{ url, marker string }{
	"lenta":   {"https://lenta.ru/", "lenta.ru"},
	"rambler": {"https://www.rambler.ru/", "rambler"},
	"youtube": {"https://www.youtube.com/generate_204", ""},
	"chatgpt": {"https://chatgpt.com/", "chatgpt"},
	"gemini":  {"https://gemini.google.com/app", "gemini"},
	"github":  {"https://github.com/", "github"},
}

func probeWeb(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), target string) int {
	if dial == nil {
		return 0
	}
	// A fresh transport measures the entire route, including DNS and TLS.
	// Transport can detach a dial from its request. Keep the probe's deadline.
	tr := &http.Transport{
		DialContext: func(_ context.Context, network, addr string) (net.Conn, error) {
			return dial(ctx, network, addr)
		},
		DisableKeepAlives:      true,
		DisableCompression:     true,
		TLSHandshakeTimeout:    10 * time.Second,
		MaxResponseHeaderBytes: 128 << 10,
	}
	return webProbeLatency(ctx, tr, target)
}

func webProbeLatency(ctx context.Context, tr http.RoundTripper, target string) int {
	site, ok := webTargets[target]
	if !ok {
		return 0
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, site.url, nil)
	if err != nil {
		return 0
	}
	// GET is intentional: several sites return an unconditional 200 for HEAD.
	// RoundTrip never follows redirects and we do not send cookies or API keys.
	start := time.Now()
	resp, err := tr.RoundTrip(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	ms := int(min(10000, max(1, time.Since(start).Milliseconds())))
	if resp.Header.Get("Cf-Mitigated") != "" {
		return 0
	}
	if target == "youtube" {
		if resp.StatusCode == http.StatusNoContent {
			return ms
		}
		return 0
	}
	contentType, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
	if resp.StatusCode != http.StatusOK || !strings.EqualFold(strings.TrimSpace(contentType), "text/html") {
		return 0
	}
	// Sample only the page head. Don't fetch full pages or their resources.
	head, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return 0
	}
	html := strings.ToLower(string(head))
	if !strings.Contains(html, "<html") || !strings.Contains(html, site.marker) {
		return 0
	}
	for _, blocked := range []string{
		"<title>just a moment", "<title>access denied", "<title>captcha",
		"/cdn-cgi/challenge-platform/", "unsupported_country", "not available in your country",
		"доступ ограничен", "подтвердите, что вы не робот",
	} {
		if strings.Contains(html, blocked) {
			return 0
		}
	}
	return ms
}
