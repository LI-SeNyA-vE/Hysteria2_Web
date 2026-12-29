package db

import (
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"hysteria2-web/internal/models"
)

// AllowedUsers is shared by direct logins, subscription routes and profile pairs.
// Keep the administrator switch independent of temporary quota and expiry blocks.
func (d *DB) AllowedUsers() *gorm.DB {
	q := d.Model(&models.User{}).Where("is_active = ? AND (traffic_limit_bytes = 0 OR traffic_used_bytes < traffic_limit_bytes)", true)
	now := time.Now().UTC()
	if d.Dialector.Name() == "sqlite" {
		return q.Where("(expire_at IS NULL OR julianday(expire_at) > julianday(?))", now.Format(time.RFC3339Nano))
	}
	return q.Where("(expire_at IS NULL OR expire_at > ?)", now)
}

// Only load credentials for enabled accounts on this entry.
func (d *DB) ActivePairs(entry uint) ([]models.ProfilePair, error) {
	var pairs []models.ProfilePair
	err := d.Where("entry_id = ? AND user_id IN (?)", entry, d.AllowedUsers().Select("id")).Order("id").Find(&pairs).Error
	return pairs, err
}

func (d *DB) AddUsage(name string, delta int64) error {
	if delta <= 0 {
		return nil
	}
	if strings.HasPrefix(name, "vpnpath_") {
		var route, user uint
		if _, err := fmt.Sscanf(name, "vpnpath_%d_%d", &route, &user); err == nil && name == fmt.Sprintf("vpnpath_%d_%d", route, user) {
			return d.Exec("UPDATE users SET traffic_used_bytes = traffic_used_bytes + ? WHERE id = ?", delta, user).Error
		}
	}
	if strings.HasPrefix(name, "vpnroute_") {
		result := d.Exec("UPDATE users SET traffic_used_bytes = traffic_used_bytes + ? WHERE id IN (SELECT user_id FROM profile_pairs WHERE direct_id = ? OR cascade_id = ?)", delta, name, name)
		if result.Error != nil || result.RowsAffected > 0 {
			return result.Error
		}
	}
	return d.Exec("UPDATE users SET traffic_used_bytes = traffic_used_bytes + ? WHERE name = ?", delta, name).Error
}
