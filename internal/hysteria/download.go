package hysteria

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"hysteria2-web/internal/release"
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
		"https://github.com/apernet/hysteria/releases/download/app%%2F%s/%s",
		hysteriaDownloadVersion, filename,
	)

	binDir := filepath.Join(m.dataDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return fmt.Errorf("создание bin директории: %w", err)
	}

	// GitHub release asset digests for app/v2.14.1.
	digests := map[string]string{
		"hysteria-linux-amd64":  "365d2ad2c8c3c5318930ed85f9ed2c204154af4159da327d44253f66fc200115",
		"hysteria-linux-arm64":  "01dc94b66fbe0b59e8ccfcc9884bf86436f705aa85d5ad91b41e4392edc2ac18",
		"hysteria-darwin-amd64": "564abf867d35259e59d4101909973927ea2b1d5f9e7a64463a8f03f839eb574b",
		"hysteria-darwin-arm64": "d2f91dcd20f87a18b7747c80b916cc43574ce8c3ac924ba80ecd104638208ddb",
	}
	digest, ok := digests[filename]
	if !ok {
		return fmt.Errorf("нет контрольной суммы для %s", filename)
	}
	return release.Download(ctx, url, m.binaryPath(), digest)
}
