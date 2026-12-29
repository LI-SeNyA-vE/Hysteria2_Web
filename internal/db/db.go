// Package db открывает соединение с БД и предоставляет KV-хелперы.
// По умолчанию используется SQLite (dsn пустой); при непустом dsn — PostgreSQL.
package db

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"sync"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"hysteria2-web/internal/models"
)

// silentNotFoundLogger — GORM-логгер, который молчит о "record not found"
// (это нормальная ветка кода, не ошибка).
type silentNotFoundLogger struct{ logger.Interface }

func (l silentNotFoundLogger) Trace(_ context.Context, _ time.Time, fc func() (string, int64), err error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return
	}
	l.Interface.Trace(context.Background(), time.Now(), fc, err)
}

// DB оборачивает *gorm.DB с удобными хелперами для таблицы Setting.
type DB struct {
	*gorm.DB
	// Serialize route edits, port allocation and bind reports on this Main.
	ProxyMu sync.Mutex
}

// Open подключается к БД и выполняет AutoMigrate.
// Если dsn пустой — используется SQLite в dataDir/panel.db.
// Если dsn непустой — используется PostgreSQL.
func Open(dsn, dataDir string) (*DB, error) {
	g, err := connect(dsn, filepath.Join(dataDir, "panel.db"))
	if err != nil {
		return nil, err
	}
	if err := g.AutoMigrate(
		&models.Server{},
		&models.ProfilePair{},
		&models.VPNRoute{},
		&models.NodeInvite{},
		&models.User{},
		&models.Subscription{},
		&models.AppProxy{},
		&models.ProxyPort{},
		&models.Setting{},
	); err != nil {
		return nil, fmt.Errorf("миграция: %w", err)
	}

	if g.Migrator().HasIndex(&models.AppProxy{}, "proxy_listener") {
		if err := g.Migrator().DropIndex(&models.AppProxy{}, "proxy_listener"); err != nil {
			return nil, err
		}
	}
	if err := g.Transaction(func(tx *gorm.DB) error { return syncRouteNames(tx, 0) }); err != nil {
		return nil, fmt.Errorf("названия маршрутов: %w", err)
	}
	d := &DB{DB: g}
	d.seedDefaultUser()
	return d, nil
}

// seedDefaultUser создаёт неактивного пользователя "default" при первом старте,
// если в БД нет ни одного пользователя.
func (d *DB) seedDefaultUser() {
	var count int64
	d.Model(&models.User{}).Count(&count)
	if count > 0 {
		return
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	_ = d.Create(&models.User{
		Name:     "default",
		UUID:     newUUID(),
		Password: hex.EncodeToString(b),
		IsActive: true,
	}).Error
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// GetSetting возвращает значение настройки; ("", nil) если ключа нет.
func (d *DB) GetSetting(key string) (string, error) {
	var s models.Setting
	err := d.Where("key = ?", key).First(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return s.Value, nil
}

// SetSetting создаёт или обновляет настройку.
func (d *DB) SetSetting(key, value string) error {
	return d.Save(&models.Setting{Key: key, Value: value}).Error
}

// GetSettingOrDefault возвращает значение либо def, если ключ пуст/отсутствует.
func (d *DB) GetSettingOrDefault(key, def string) (string, error) {
	v, err := d.GetSetting(key)
	if err != nil {
		return "", err
	}
	if v == "" {
		return def, nil
	}
	return v, nil
}

// OpenExisting skips migrations and seeding during an administrative reset.
func OpenExisting(dsn, dataDir string) (*DB, error) {
	path, err := filepath.Abs(filepath.Join(dataDir, "panel.db"))
	if err != nil {
		return nil, err
	}
	g, err := connect(dsn, (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=rw"}).String())
	if err != nil {
		return nil, err
	}
	return &DB{DB: g}, nil
}

func connect(dsn, sqlitePath string) (*gorm.DB, error) {
	var dialector gorm.Dialector
	if dsn == "" {
		dialector = sqlite.Open(sqlitePath)
	} else {
		dialector = postgres.Open(dsn)
	}
	g, err := gorm.Open(dialector, &gorm.Config{
		Logger: silentNotFoundLogger{logger.Default.LogMode(logger.Error)},
	})
	if err != nil {
		return nil, fmt.Errorf("подключение к БД: %w", err)
	}
	return g, nil
}
