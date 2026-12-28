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

func fetchLatestRelease(ctx context.Context) (*githubRelease, error) {
	url := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", githubRepo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github вернул %d", resp.StatusCode)
	}
	var rel githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, err
	}
	return &rel, nil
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
