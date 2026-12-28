package db

import (
	"crypto/rand"
	"errors"
	"strings"

	"gorm.io/gorm"
	"hysteria2-web/internal/models"
)

func (d *DB) RenameServer(id uint, name string) error {
	return d.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&models.Server{}).Where("id = ?", id).Update("display_name", name)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return syncRouteNames(tx, id)
	})
}

// ResetRouteNames releases the unique labels first so that even swapped names work.
func (d *DB) ResetRouteNames() error {
	return d.Transaction(func(tx *gorm.DB) error {
		var routes []models.VPNRoute
		if err := tx.Find(&routes).Error; err != nil {
			return err
		}
		for _, r := range routes {
			if err := tx.Model(&r).Update("name", rand.Text()).Error; err != nil {
				return err
			}
		}
		return applyRouteNames(tx, routes, false)
	})
}

// A zero ID marks the one-time classification of routes saved before autoName.
func syncRouteNames(tx *gorm.DB, id uint) error {
	var routes []models.VPNRoute
	q := tx.Where("auto_name IS NULL")
	if id != 0 {
		q = tx.Where("auto_name = ? AND (entry_id = ? OR exit_id = ?)", true, id, id)
	}
	if err := q.Find(&routes).Error; err != nil || len(routes) == 0 {
		return err
	}
	return applyRouteNames(tx, routes, id == 0)
}

func applyRouteNames(tx *gorm.DB, routes []models.VPNRoute, legacy bool) error {
	var servers []models.Server
	if err := tx.Select("id", "name", "display_name").Find(&servers).Error; err != nil {
		return err
	}
	byID := map[uint]models.Server{}
	for _, s := range servers {
		byID[s.ID] = s
	}
	for _, r := range routes {
		entry, exit := byID[r.EntryID], byID[r.ExitID]
		if !legacy && (entry.ID == 0 || exit.ID != r.ExitID) {
			return errors.New("missing route server")
		}
		name := models.RouteName(entry, exit)
		auto := true
		if legacy {
			// Only infer a name if it matches an exact combination of known labels.
			auto = false
			if entry.ID != 0 && exit.ID == r.ExitID {
				for _, e := range []string{entry.DisplayName, ""} {
					for _, x := range []string{exit.DisplayName, ""} {
						a, b := entry, exit
						a.DisplayName, b.DisplayName = e, x
						if models.RouteName(a, b) == r.Name {
							auto = true
						}
					}
				}
			}
		}
		if !auto {
			name = r.Name
		} else if len(name) > 200 || strings.ContainsAny(name, "\r\n") {
			if !legacy {
				return errors.New("invalid generated name")
			}
			name = r.Name
		}
		if legacy && name != r.Name {
			// Never block startup or replace a custom label on a naming collision.
			var count int64
			if err := tx.Model(&models.VPNRoute{}).Where("name = ?", name).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				name = r.Name
			}
		}
		if err := tx.Model(&r).Updates(map[string]any{"auto_name": auto, "name": name}).Error; err != nil {
			return err
		}
	}
	return nil
}
