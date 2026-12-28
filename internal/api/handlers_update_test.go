package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hysteria2-web/internal/version"
)

type releaseTransport func(*http.Request) (*http.Response, error)

func (f releaseTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestReleaseLookup(t *testing.T) {
	for _, tc := range []struct {
		name, location string
		status         int
		body, want     string
	}{
		{"redirect", releasesURL + "tag/v2.1.38", 403, "", "v2.1.38"},
		{"relative", "/" + githubRepo + "/releases/tag/v2.1.38", 403, "", "v2.1.38"},
		{"fallback", "https://example.org/tag/v9.9.9", 200, `{"tag_name":"v2.1.39","html_url":"https://example.org"}`, "v2.1.39"},
		{"invalid tag", releasesURL + "tag/invalid", 200, `{"tag_name":"bad"}`, ""},
		{"rate limit", "", 403, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			rel, err := lookupRelease(context.Background(), releaseTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				resp := &http.Response{Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tc.body)), StatusCode: tc.status, Request: r}
				if calls == 1 {
					resp.StatusCode = 302
					resp.Header.Set("Location", tc.location)
				} else if calls > 2 || r.URL.Host != "api.github.com" {
					t.Fatal("unexpected request", r.URL)
				}
				resp.Header.Set("X-RateLimit-Remaining", "0")
				return resp, nil
			}))
			if tc.want == "" {
				if err == nil || tc.status == 403 && !strings.Contains(err.Error(), "лимит") {
					t.Fatal(err)
				}
				return
			}
			if err != nil || rel.TagName != tc.want || rel.HTMLURL != releasesURL+"tag/"+tc.want {
				t.Fatal(rel, err)
			}
			if tc.status == 403 && calls != 1 {
				t.Fatal("unnecessary API request")
			}
		})
	}
}

func TestInstalledVersionIsLocal(t *testing.T) {
	w := httptest.NewRecorder()
	(&Server{}).handlePanelVersion(w, httptest.NewRequest("GET", "/api/update/version", nil))
	var body map[string]string
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil || body["currentVersion"] != version.Version {
		t.Fatal(w.Body.String())
	}
}
