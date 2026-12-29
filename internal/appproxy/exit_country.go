package appproxy

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"

	"golang.org/x/text/language"
)

func validCountry(code string) bool {
	if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
		return false
	}
	// CLDR retains historical territories that have no single successor.
	switch code {
	case "XK":
		return true
	case "AN", "CS", "NT", "SU", "YU":
		return false
	}
	region, err := language.ParseRegion(code)
	return err == nil && region.IsCountry() && region.M49() != 0 && region.Canonicalize().String() == code
}

// Use the very same dialer as the web probes, even if the cascade is down.
// Neither the exit IP nor the rest of the trace belongs in a report or log.
func probeCountry(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error)) string {
	if dial == nil {
		return ""
	}
	return exitCountry(ctx, probeTransport(ctx, dial))
}

func exitCountry(ctx context.Context, tr http.RoundTripper) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.cloudflare.com/cdn-cgi/trace", nil)
	if err != nil {
		return ""
	}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	mime, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
	if resp.StatusCode != http.StatusOK || !strings.EqualFold(strings.TrimSpace(mime), "text/plain") || resp.Header.Get("Cf-Mitigated") != "" {
		return ""
	}
	const limit = 2048
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(body) > limit {
		return ""
	}
	var country string
	for line := range strings.SplitSeq(string(body), "\n") {
		if code, ok := strings.CutPrefix(strings.TrimSuffix(line, "\r"), "loc="); ok {
			if country != "" || !validCountry(code) {
				return ""
			}
			country = code
		}
	}
	return country
}
