// Package release installs verified binaries on the same filesystem as their destination.
package release

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const Repository = "LI-SeNyA-vE/Hysteria2_Web"

var tagPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+([-+][A-Za-z0-9.-]+)?$`)

func ValidTag(tag string) bool { return tagPattern.MatchString(tag) }

var client = &http.Client{Timeout: 5 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" || len(via) > 8 {
		return fmt.Errorf("недопустимое перенаправление при скачивании")
	}
	return nil
}}

func open(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("скачивание %s: HTTP %d", url, resp.StatusCode)
	}
	return resp.Body, nil
}

func UpdatePanel(ctx context.Context, tag string) error {
	if !ValidTag(tag) {
		return fmt.Errorf("неверная версия панели")
	}
	path, err := os.Executable()
	if err != nil {
		return err
	}
	url := fmt.Sprintf("https://github.com/%s/releases/download/%s/panel-%s-%s", Repository, tag, runtime.GOOS, runtime.GOARCH)
	body, err := open(ctx, url+".sha256")
	if err != nil {
		return err
	}
	defer body.Close()
	var digest string
	if _, err := fmt.Fscan(io.LimitReader(body, 256), &digest); err != nil {
		return err
	}
	return Download(ctx, url, path, digest)
}

func Download(ctx context.Context, url, path, digest string) error {
	if !strings.HasPrefix(url, "https://") || len(digest) != 64 {
		return fmt.Errorf("требуются HTTPS и SHA-256")
	}
	body, err := open(ctx, url)
	if err != nil {
		return err
	}
	defer body.Close()
	return install(body, path, digest)
}

func install(body io.Reader, path, digest string) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".download-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	const maxSize = 256 << 20
	n, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(body, maxSize+1))
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if n == 0 || n > maxSize || hex.EncodeToString(h.Sum(nil)) != digest {
		return fmt.Errorf("файл не прошёл проверку размера и SHA-256")
	}
	if err := os.Chmod(f.Name(), 0755); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
