package cluster

import (
	"context"
	"time"

	"gorm.io/gorm"
	"hysteria2-web/internal/appproxy"
	"hysteria2-web/internal/models"
)

func (r *Registry) proxyList(id uint, shared bool) []models.AppProxy {
	var list []models.AppProxy
	if r.db.Where("server_id = ? AND enabled = ?", id, true).Find(&list).Error != nil {
		return nil
	}
	var result []models.AppProxy
	for _, p := range list {
		if p.RouteID != 0 {
			var v models.VPNRoute
			if !shared || r.db.First(&v, p.RouteID).Error != nil || v.EntryID != id || v.ExitID != p.ExitID {
				continue
			}
		}
		result = append(result, p)
	}
	return result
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
		case "route", "running", "busy", "linux", "error", "offline", "limit", "expired":
		default:
			continue
		}
		switch v.Firewall {
		case "ufw", "firewalld", "manual", "ambiguous", "existing", "inactive", "pending", "error":
		default:
			v.Firewall = ""
		}
		if v.Alternative < 1024 || v.Alternative > 65535 || v.State != "busy" {
			v.Alternative = 0
		}
		r.db.Model(&models.AppProxy{}).Where("id=? AND server_id=? AND port=?", v.ID, server, v.Port).Updates(map[string]any{
			"used":     gorm.Expr("CASE WHEN used < ? THEN ? ELSE used END", v.Used, v.Used),
			"firewall": v.Firewall, "state": v.State, "alternative": v.Alternative, "reported": time.Now(),
		})
	}
}

func (r *Registry) RunProxies(ctx context.Context, m *appproxy.Manager) {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		var main models.Server
		if r.db.Where("name = ?", "main").First(&main).Error == nil {
			r.saveReports(main.ID, m.Reports())
			m.Apply(r.proxyList(main.ID, true))
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
