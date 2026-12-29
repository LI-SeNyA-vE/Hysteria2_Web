package appproxy

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"golang.org/x/net/html"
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

func validWebIssue(issue string) bool {
	switch issue {
	case "", "denied", "region", "challenge", "redirect", "rate_limit", "unexpected":
		return true
	}
	return false
}

func probeWeb(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), target string) (int, string) {
	if dial == nil {
		return 0, ""
	}
	return webProbeLatency(ctx, probeTransport(ctx, dial), target)
}

func probeTransport(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error)) *http.Transport {
	// A fresh transport measures the entire route, including DNS and TLS.
	// Transport can detach a dial from its request. Keep the probe's deadline.
	return &http.Transport{
		DialContext: func(_ context.Context, network, addr string) (net.Conn, error) {
			return dial(ctx, network, addr)
		},
		DisableKeepAlives:      true,
		DisableCompression:     true,
		TLSHandshakeTimeout:    10 * time.Second,
		MaxResponseHeaderBytes: 128 << 10,
	}
}

func webProbeLatency(ctx context.Context, tr http.RoundTripper, target string) (int, string) {
	site, ok := webTargets[target]
	if !ok {
		return 0, ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, site.url, nil)
	if err != nil {
		return 0, ""
	}
	// GET is intentional: several sites return an unconditional 200 for HEAD.
	// RoundTrip never follows redirects and we do not send cookies or API keys.
	start := time.Now()
	resp, err := tr.RoundTrip(req)
	if err != nil {
		return 0, ""
	}
	defer resp.Body.Close()
	ms := int(min(10000, max(1, time.Since(start).Milliseconds())))
	switch resp.StatusCode {
	case http.StatusTooManyRequests:
		return 0, "rate_limit"
	case 301, 302, 303, 307, 308:
		return 0, "redirect"
	}
	if resp.Header.Get("Cf-Mitigated") != "" {
		return 0, "challenge"
	}
	if target == "youtube" && resp.StatusCode == http.StatusNoContent {
		return ms, ""
	}
	// A site can return a block page with 200 or an explicit reason with
	// 403/451. Sample at most 4 KiB and never forward body text to the panel.
	head, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if issue := webBlockReason(head); issue != "" {
		return 0, issue
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnavailableForLegalReasons {
		return 0, "denied"
	}
	contentType, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
	if err != nil || target == "youtube" || resp.StatusCode != http.StatusOK ||
		!strings.EqualFold(strings.TrimSpace(contentType), "text/html") {
		return 0, "unexpected"
	}
	page := strings.ToLower(string(head))
	if !strings.Contains(page, "<html") || !strings.Contains(page, site.marker) {
		return 0, "unexpected"
	}
	return ms, ""
}

// Inspect displayed messages, not JavaScript strings, translation bundles,
// CSS or metadata shipped on normal pages. Plain text and JSON errors are
// also emitted as text tokens.
func webBlockReason(head []byte) string {
	z := html.NewTokenizer(bytes.NewReader(head))
	var visible strings.Builder
	var tag string
	var fallback string
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			break
		}
		switch kind {
		case html.StartTagToken:
			name, more := z.TagName()
			tag = string(name)
			for more && (tag == "form" || tag == "script") {
				var key, value []byte
				key, value, more = z.TagAttr()
				if tag == "form" && string(key) == "id" && string(value) == "challenge-form" ||
					tag == "script" && string(key) == "src" && strings.Contains(string(value), "/cdn-cgi/challenge-platform/") && strings.Contains(string(value), "/orchestrate/") {
					return "challenge"
				}
			}
		case html.EndTagToken:
			tag = ""
		case html.TextToken:
			if tag == "script" || tag == "style" {
				continue
			}
			text := strings.ToLower(string(z.Text()))
			if tag == "title" {
				title := strings.TrimSpace(text)
				switch {
				case strings.HasPrefix(title, "just a moment"), strings.HasPrefix(title, "captcha"):
					return "challenge"
				case strings.HasPrefix(title, "access denied"):
					fallback = "denied"
				}
			}
			visible.WriteString(text)
			visible.WriteByte(' ')
		}
	}
	text := strings.Join(strings.Fields(visible.String()), " ")
	text = strings.NewReplacer("isn't", "is not", "isn’t", "is not", "currently ", "", "yet ", "").Replace(text)
	for _, phrase := range []string{
		"unsupported_country", "unsupported country, region", "not available in your country",
		"not available in your region", "not supported in your country", "not supported in your region",
		"недоступен в вашей стране", "недоступен в вашем регионе", "недоступно в вашей стране", "недоступно в вашем регионе",
		"не поддерживается в вашей стране", "не поддерживается в вашем регионе",
	} {
		if strings.Contains(text, phrase) {
			return "region"
		}
	}
	for _, phrase := range []string{"verify you are human", "checking your browser", "подтвердите, что вы не робот"} {
		if strings.Contains(text, phrase) {
			return "challenge"
		}
	}
	if strings.Contains(text, "доступ ограничен") {
		return "denied"
	}
	return fallback
}
