package appproxy

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestExitCountryTrace(t *testing.T) {
	const trace = "h=www.cloudflare.com\nip=192.0.2.1\nloc=RU\ntls=TLSv1.3\n"
	for _, tc := range []struct {
		status           int
		mime, body, want string
	}{
		{200, "text/plain", trace, "RU"},
		{200, "text/plain; charset=UTF-8", "loc=NL\r\n", "NL"},
		{200, "text/plain", "loc=XK", "XK"},
		{302, "text/plain", trace, ""},
		{403, "text/plain", trace, ""},
		{200, "text/html", trace, ""},
		{200, "text/plain", trace + "loc=NL", ""},
		{200, "text/plain", "otherloc=NL", ""},
		{200, "text/plain", trace + strings.Repeat("x", 2048), ""},
	} {
		body := strings.NewReader(tc.body)
		tr := webProbeTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != "https://www.cloudflare.com/cdn-cgi/trace" || r.Method != "GET" || len(r.Header) != 0 {
				t.Fatalf("unexpected request %v", r)
			}
			return &http.Response{StatusCode: tc.status, Header: http.Header{"Content-Type": {tc.mime}}, Body: io.NopCloser(body)}, nil
		})
		if got := exitCountry(t.Context(), tr); got != tc.want || len(tc.body)-body.Len() > 2049 {
			t.Errorf("country = %q, want %q (status %d)", got, tc.want, tc.status)
		}
	}
	for _, code := range []string{"", "ru", "RU ", "R1", "XX", "T1", "ZZ", "EU", "AA", "SU", "192.0.2.1", "RU\n"} {
		if validCountry(code) {
			t.Errorf("invalid country accepted: %q", code)
		}
	}
}

func TestExitCountryUsesOnlyBoundPath(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	var calls atomic.Int32
	dial := func(c context.Context, network, addr string) (net.Conn, error) {
		calls.Add(1)
		if c != ctx || network != "tcp" || addr != "www.cloudflare.com:443" {
			t.Errorf("unexpected dial: %s %s", network, addr)
		}
		return nil, errors.New("tunnel offline")
	}
	if probeCountry(ctx, nil) != "" || probeCountry(ctx, dial) != "" || calls.Load() != 1 {
		t.Fatal("broken tunnel should leave the country unknown without a direct fallback")
	}
}

func TestServiceRegionMetadata(t *testing.T) {
	now := time.Now()
	s := ServiceResults{CheckedAt: now, TelegramDCs: make([]int, 5), WebResults: &WebResults{
		ExitCountry: "ip=192.0.2.1", YouTube: 28, SiteResults: &SiteResults{GitHub: 6},
		WebIssues: &WebIssues{YouTube: "region", Gemini: "region", ChatGPT: "arbitrary", GitHub: "denied"},
	}}
	clean := s.ForRoute(now)
	if clean == nil || clean.ExitCountry != "" || clean.WebIssues == nil || *clean.WebIssues != (WebIssues{Gemini: "region"}) || clean.YouTube != 28 {
		t.Fatal("a valid measurement or issue was lost, or invalid agent data was accepted")
	}
	if s.WebIssues.ChatGPT != "arbitrary" || s.ExitCountry == "" {
		t.Fatal("validation mutated cached measurements")
	}
	s.ExitCountry = "NL"
	if got := s.ForProxy("mtproto", now); got == nil || got.WebResults != nil {
		t.Fatal("MTProto must not include website results")
	}
	before := s.availability()
	s.ExitCountry = "RU"
	if before == s.availability() {
		t.Fatal("country transition missed")
	}
	before = s.availability()
	s.WebIssues.Gemini = "challenge"
	if before == s.availability() {
		t.Fatal("issue transition missed")
	}
	s.SiteResults = nil
	if got := s.ForProxy("https", now); got == nil || got.ExitCountry != "RU" || got.WebIssues != nil {
		t.Fatal("unexpected issue on unmeasured sites")
	}
}
