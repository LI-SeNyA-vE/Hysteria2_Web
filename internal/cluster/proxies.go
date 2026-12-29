package cluster

import (
	"context"
	"crypto/tls"
	"time"

	"gorm.io/gorm"
	"hysteria2-web/internal/appproxy"
	"hysteria2-web/internal/hysteria"
	"hysteria2-web/internal/models"
)

func (r *Registry) proxyList(id uint) []models.AppProxy {
	var list []models.AppProxy
	if r.db.Where("server_id = ? AND enabled = ?", id, true).Find(&list).Error != nil {
		return nil
	}
	return list
}

// Reports are cumulative. Retries and late packets must not double-count usage.
func (r *Registry) saveReports(server uint, reports []appproxy.Report) {
	if len(reports) > 64 {
		return
	}
	for _, v := range reports {
		if v.Used < 0 || v.ID == 0 {
			continue
		}
		switch v.State {
		case "running", "busy", "linux", "error", "offline", "limit", "expired":
		default:
			continue
		}
		if v.Alternative < 1024 || v.Alternative > 65535 || v.State != "busy" {
			v.Alternative = 0
		}
		r.db.Model(&models.AppProxy{}).Where("id=? AND server_id=? AND port=?", v.ID, server, v.Port).Updates(map[string]any{
			"used":  gorm.Expr("CASE WHEN used < ? THEN ? ELSE used END", v.Used, v.Used),
			"state": v.State, "alternative": v.Alternative, "reported": time.Now(),
		})
	}
}

func (r *Registry) RunProxies(ctx context.Context, mgr *hysteria.Manager) {
	var cert func() (*tls.Certificate, error)
	if mgr != nil {
		cert = mgr.LoadManagedTLSCertificate
	}
	m := appproxy.New(ctx, cert)
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		var main models.Server
		if r.db.Where("name = ?", "main").First(&main).Error == nil {
			r.saveReports(main.ID, m.Reports())
			m.Apply(r.proxyList(main.ID))
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
