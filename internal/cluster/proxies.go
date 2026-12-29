package cluster

import (
	"context"
	"log"
	"time"

	"gorm.io/gorm"
	"hysteria2-web/internal/appproxy"
	"hysteria2-web/internal/models"
)

func (r *Registry) proxyList(id uint, shared bool) []models.AppProxy {
	var list []models.AppProxy
	q := r.db.Where("server_id = ? AND enabled = ?", id, true)
	if shared {
		// Check all bindings in one query, including the proxy-only routes.
		q = q.Where("COALESCE(route_id, 0) = 0 OR EXISTS (SELECT 1 FROM vpn_routes v WHERE v.id = app_proxies.route_id AND v.entry_id = app_proxies.server_id AND v.exit_id = app_proxies.exit_id)")
	} else {
		q = q.Where("COALESCE(route_id, 0) = 0")
	}
	if q.Find(&list).Error != nil {
		return nil
	}
	return list
}

// Reports are cumulative. Retries and late packets must not double-count usage.
func (r *Registry) saveReports(server uint, reports []appproxy.Report) {
	if len(reports) == 0 || len(reports) > 64 {
		return
	}
	r.db.ProxyMu.Lock()
	defer r.db.ProxyMu.Unlock()
	err := r.db.Transaction(func(tx *gorm.DB) error {
		return applyReports(tx, server, reports)
	})
	if err != nil {
		log.Printf("cluster: ошибка записи состояния прокси сервера %d: %v", server, err)
		return
	}
	r.services.store(server, reports)
}

// Only known codes can reach the admin UI. Older agents omit both fields.
func proxyDetail(kind string, report appproxy.Report) string {
	if report.State == "busy" {
		switch report.BusyReason {
		case "reserved", "in_use", "protocol":
			return report.BusyReason
		}
	}
	if report.State == "running" && kind == "mtproto" {
		switch report.TelegramStatus {
		case "answered", "idle", "connecting", "rejected", "incomplete", "dial_failed", "silent":
			return report.TelegramStatus
		}
	}
	return ""
}

func applyReports(tx *gorm.DB, server uint, reports []appproxy.Report) error {
	var rows []models.AppProxy
	if err := tx.Select("id", "kind", "port", "enabled", "revision", "port_retries").Where("server_id=?", server).Find(&rows).Error; err != nil {
		return err
	}
	byID := map[uint]models.AppProxy{}
	reserved, pinned := map[int]bool{}, map[int]bool{}
	for _, p := range rows {
		byID[p.ID] = p
		reserved[p.Port] = true
		if p.PortRetries == 0 {
			pinned[p.Port] = true
		}
	}
	var manual []int
	if err := tx.Model(&models.ProxyPort{}).Where("server_id=? AND port>0", server).Pluck("port", &manual).Error; err != nil {
		return err
	}
	for _, port := range manual {
		reserved[port], pinned[port] = true, true
	}
	busy := map[int]int{}
	now := time.Now()
	for _, v := range reports {
		p, ok := byID[v.ID]
		if !ok || p.Port != v.Port || v.Revision > p.Revision {
			continue
		}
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
		updates := map[string]any{"used": gorm.Expr("CASE WHEN used < ? THEN ? ELSE used END", v.Used, v.Used)}
		// The last sample of an old route is valid usage, but cannot acknowledge an edit.
		if p.Enabled && v.Revision == p.Revision {
			if v.Alternative < 1024 || v.Alternative > 65535 || v.State != "busy" || v.Alternative == v.Port {
				v.Alternative = 0
			}
			if v.State == "running" || v.State == "route" {
				pinned[v.Port] = true
				updates["port_retries"] = 0
			}
			if v.State == "busy" && p.PortRetries > 0 && v.Alternative != 0 {
				busy[v.Port] = v.Alternative
			}
			if reserved[v.Alternative] {
				v.Alternative = 0
			}
			updates["firewall"], updates["state"], updates["alternative"], updates["reported"] = v.Firewall, v.State, v.Alternative, now
			updates["detail"] = proxyDetail(p.Kind, v)
		}
		if err := tx.Model(&models.AppProxy{}).Where("id=? AND server_id=? AND port=?", v.ID, server, v.Port).Updates(updates).Error; err != nil {
			return err
		}
	}
	// Only newly allocated groups can move. A single manual or already
	// published member pins the entire group, including disabled accesses.
	for port, alternative := range busy {
		if pinned[port] {
			continue
		}
		// The agent only sees enabled accesses. Skip additional reservations
		// (disabled groups and manual presets), then require a new bind report.
		for reserved[alternative] {
			alternative++
			if alternative > 65535 {
				alternative = 1024
			}
		}
		updates := map[string]any{"port": alternative, "port_retries": gorm.Expr("port_retries - 1"),
			"state": "pending", "detail": "", "alternative": 0, "reported": nil, "checked": nil, "reachable": false, "firewall": ""}
		if err := tx.Model(&models.AppProxy{}).Where("server_id=? AND port=?", server, port).Updates(updates).Error; err != nil {
			return err
		}
		reserved[alternative] = true
	}
	return nil
}

func (r *Registry) RunProxies(ctx context.Context, m *appproxy.Manager) {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		var main models.Server
		if r.db.Where("name = ?", "main").First(&main).Error == nil {
			r.saveReports(main.ID, m.Reports())
			r.services.storeRoutes(main.ID, m.RouteReports(), time.Now())
			m.Apply(r.proxyList(main.ID, true))
			m.CheckServices(r.services.round.Load())
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
