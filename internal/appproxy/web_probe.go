package appproxy

import (
	"context"
	"net"
	"net/http"
	"strings"
	"time"
)

// Unlike a timeout, the site responded but requires human verification.
const captchaRequired = -1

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
		MaxResponseHeaderBytes: 64 << 10,
	}
	return webProbeLatency(ctx, tr, target)
}

func webProbeLatency(ctx context.Context, tr http.RoundTripper, target string) int {
	method := http.MethodHead
	var address string
	switch target {
	case "yandex":
		address = "https://ya.ru/"
	case "mail":
		address = "https://mail.ru/"
	case "youtube":
		method, address = http.MethodGet, "https://www.youtube.com/generate_204"
	default:
		return 0
	}
	req, err := http.NewRequestWithContext(ctx, method, address, nil)
	if err != nil {
		return 0
	}
	// RoundTrip never follows redirects or sends credentials to a second host.
	start := time.Now()
	resp, err := tr.RoundTrip(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	ms := int(min(10000, max(1, time.Since(start).Milliseconds())))
	if target == "youtube" {
		if resp.StatusCode == http.StatusNoContent {
			return ms
		}
		return 0
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return ms
	}
	switch resp.StatusCode {
	case 301, 302, 303, 307, 308:
		location := resp.Header.Get("Location")
		to, err := req.URL.Parse(location)
		if err != nil || location == "" || to.Scheme != "https" || to.User != nil || (to.Port() != "" && to.Port() != "443") {
			return 0
		}
		host := strings.ToLower(to.Hostname())
		if host == req.URL.Hostname() || (target == "yandex" && (host == "yandex.ru" || strings.HasSuffix(host, ".yandex.ru"))) ||
			(target == "mail" && strings.HasSuffix(host, ".mail.ru")) {
			if strings.Contains(strings.ToLower(to.Path), "captcha") || strings.HasPrefix(host, "captcha.") {
				return captchaRequired
			}
			return ms
		}
	}
	return 0
}
