package cluster

import (
	"context"
	"log"
	"os"
	"time"

	"hysteria2-web/internal/release"
)

// selfUpdate скачивает бинарь нужной версии, заменяет текущий и завершает процесс.
// systemd перезапустит его автоматически с новым бинарём.
func selfUpdate(ctx context.Context, targetVersion string) error {
	if err := release.UpdatePanel(ctx, targetVersion); err != nil {
		return err
	}
	log.Printf("nodeagent: обновление до %s установлено, перезапуск...", targetVersion)
	go func() {
		time.Sleep(200 * time.Millisecond)
		os.Exit(0)
	}()
	return nil
}
