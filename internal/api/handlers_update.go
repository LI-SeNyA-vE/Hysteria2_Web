package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"hysteria2-web/internal/release"
	"hysteria2-web/internal/version"
)

const githubRepo = release.Repository

type githubRelease struct {
	TagName string `json:"tag_name"`
	HTMLURL string `json:"html_url"`
}

const releasesURL = "https://github.com/" + githubRepo + "/releases/"

func fetchLatestRelease(ctx context.Context) (*githubRelease, error) {
	return lookupRelease(ctx, http.DefaultTransport)
}

func lookupRelease(ctx context.Context, transport http.RoundTripper) (*githubRelease, error) {
	client := &http.Client{Transport: transport, Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// GitHub normally redirects /latest directly to the release tag. Only
	// accept this repository's canonical URL; never follow arbitrary redirects.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releasesURL+"latest", nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err == nil {
		resp.Body.Close()
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			if loc, err := resp.Location(); err == nil {
				if tag, ok := strings.CutPrefix(loc.String(), releasesURL+"tag/"); ok && release.ValidTag(tag) {
					return &githubRelease{TagName: tag, HTMLURL: loc.String()}, nil
				}
			}
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	req, err = http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+githubRepo+"/releases/latest", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err = client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GitHub недоступен. Повторите попытку позже")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || (resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0") {
		return nil, fmt.Errorf("исчерпан лимит запросов GitHub. Повторите попытку позже")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub вернул HTTP %d", resp.StatusCode)
	}
	var rel githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil || !release.ValidTag(rel.TagName) {
		return nil, fmt.Errorf("GitHub не сообщил корректную версию релиза")
	}
	rel.HTMLURL = releasesURL + "tag/" + rel.TagName
	return &rel, nil
}

func (s *Server) handlePanelVersion(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"currentVersion": version.Version})
}

func (s *Server) handleCheckUpdate(w http.ResponseWriter, r *http.Request) {
	rel, err := fetchLatestRelease(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, "не удалось проверить обновления: "+err.Error())
		return
	}
	current := version.Version
	baseVersion, _, _ := strings.Cut(current, "+")
	writeJSON(w, http.StatusOK, map[string]any{
		"currentVersion":  current,
		"latestVersion":   rel.TagName,
		"updateAvailable": rel.TagName != baseVersion && current != "dev",
		"releaseUrl":      rel.HTMLURL,
	})
}

func (s *Server) handleApplyUpdate(w http.ResponseWriter, r *http.Request) {
	rel, err := fetchLatestRelease(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, "не удалось получить версию: "+err.Error())
		return
	}

	if err := release.UpdatePanel(r.Context(), rel.TagName); err != nil {
		writeErr(w, http.StatusBadGateway, "обновление отменено: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"message": "обновление установлено, перезапуск...",
		"version": rel.TagName,
	})

	// Graceful exit — systemd/supervisor перезапустит с новым бинарём
	go func() {
		time.Sleep(300 * time.Millisecond)
		os.Exit(0)
	}()
}

// handlePushNodeUpdate устанавливает желаемую версию для всех нод.
// Ноды получат её в следующем heartbeat и обновятся сами.
func (s *Server) handlePushNodeUpdate(w http.ResponseWriter, r *http.Request) {
	rel, err := fetchLatestRelease(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, "не удалось получить версию: "+err.Error())
		return
	}
	if err := s.db.SetSetting("desired_node_version", rel.TagName); err != nil {
		writeErr(w, http.StatusInternalServerError, "ошибка сохранения: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"version": rel.TagName,
		"message": "ноды обновятся в течение 10 секунд",
	})
}
