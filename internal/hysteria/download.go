package hysteria

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func (m *Manager) binaryPath() string {
	return filepath.Join(m.dataDir, "bin", "hysteria")
}

func (m *Manager) isBinaryInstalled() bool {
	_, err := os.Stat(m.binaryPath())
	return err == nil
}

// InstalledVersion читает версию установленного бинарника Hysteria.
func (m *Manager) InstalledVersion() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, m.binaryPath(), "version").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(output), "\n") {
		if version, ok := strings.CutPrefix(line, "Version:"); ok {
			return strings.TrimSpace(version)
		}
	}
	return ""
}

func (m *Manager) downloadBinary(ctx context.Context) error {
	arch := runtime.GOARCH // amd64, arm64, ...
	goos := runtime.GOOS   // linux, darwin

	filename := fmt.Sprintf("hysteria-%s-%s", goos, arch)
	url := fmt.Sprintf(
		"https://github.com/HyNetworks/hysteria/releases/download/app%%2F%s/%s",
		hysteriaDownloadVersion, filename,
	)

	binDir := filepath.Join(m.dataDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return fmt.Errorf("создание bin директории: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("скачивание hysteria2: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub вернул HTTP %d (url: %s)", resp.StatusCode, url)
	}

	tmpPath := m.binaryPath() + ".tmp"
	f, err := os.Create(tmpPath)
	if err != nil {
		return fmt.Errorf("создание временного файла: %w", err)
	}

	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		os.Remove(tmpPath)
		return fmt.Errorf("запись бинаря: %w", err)
	}
	f.Close()

	if err := os.Chmod(tmpPath, 0o755); err != nil {
		os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, m.binaryPath())
}
