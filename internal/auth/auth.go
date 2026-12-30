// Package auth отвечает за bcrypt-пароль админа, JWT-сессии и first-run bootstrap.
package auth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"hysteria2-web/internal/db"
	"hysteria2-web/internal/models"
)

const tokenTTL = 7 * 24 * time.Hour

// Auth читает данные входа из БД Main, чтобы сброс по SSH вступал в силу сразу.
type Auth struct {
	db        *db.DB
	nodeToken string // для роли node: токен берётся из конфига, не из БД
}

// NewNodeAuth создаёт Auth для ноды — без БД, только с токеном для связи с main.
func NewNodeAuth(nodeToken string) *Auth {
	return &Auth{nodeToken: nodeToken}
}

// Bootstrap загружает (или при первом запуске генерирует) секреты панели.
// fixedNodeToken — если не пустой, используется вместо случайно сгенерированного
// (удобно для Docker Compose, чтобы ноды знали токен заранее).
// Второй результат сообщает, требуется ли первичная настройка через терминал.
func Bootstrap(d *db.DB, fixedNodeToken string) (*Auth, bool, error) {
	a := &Auth{db: d}

	secret, err := d.GetSetting(models.SettingJWTSecret)
	if err != nil {
		return nil, false, err
	}
	if secret == "" {
		secret = randomHex(32)
		if err := d.SetSetting(models.SettingJWTSecret, secret); err != nil {
			return nil, false, err
		}
	}

	// A standalone Main never starts Hysteria, but both remote node roles
	// still need the local stats API secret in their desired configuration.
	statsSecret, err := d.GetSetting(models.SettingStatsSecret)
	if err != nil {
		return nil, false, err
	}
	if statsSecret == "" {
		if err := d.SetSetting(models.SettingStatsSecret, randomHex(16)); err != nil {
			return nil, false, err
		}
	}

	nodeToken, err := d.GetSetting(models.SettingNodeToken)
	if err != nil {
		return nil, false, err
	}
	// fixedNodeToken (из PANEL_BOOTSTRAP_NODE_TOKEN) всегда имеет приоритет —
	// нужно для Docker Compose, где ноды знают токен заранее.
	if fixedNodeToken != "" {
		nodeToken = fixedNodeToken
	}
	if nodeToken == "" {
		nodeToken = randomHex(24)
	}
	if err := d.SetSetting(models.SettingNodeToken, nodeToken); err != nil {
		return nil, false, err
	}

	hash, err := d.GetSetting(models.SettingAdminPasswordHash)
	if err != nil {
		return nil, false, err
	}

	return a, hash == "", nil
}

// NodeToken возвращает токен для аутентификации нод.
// Для main — из БД; для node — из конфига.
func (a *Auth) NodeToken() (string, error) {
	if a.nodeToken != "" {
		return a.nodeToken, nil
	}
	return a.db.GetSetting(models.SettingNodeToken)
}

var (
	ErrPassword = errors.New("неверный текущий пароль")
	ErrLength   = errors.New("используйте минимум 15 символов и максимум 72 байта UTF-8")
	ErrSame     = errors.New("новый пароль совпадает с текущим")
	ErrChanged  = errors.New("пароль уже изменён, повторите вход")
)

// Read the signing key before checking the password. A concurrent reset then
// invalidates even a login that started before the reset and finished after it.
func (a *Auth) Login(password string) (string, error) {
	secret, err := a.db.GetSetting(models.SettingJWTSecret)
	if err != nil || secret == "" {
		return "", errors.New("сессии недоступны")
	}
	hash, err := a.db.GetSetting(models.SettingAdminPasswordHash)
	if err != nil {
		return "", err
	}
	if hash == "" || len(password) > 72 || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return "", ErrPassword
	}
	claims := jwt.RegisteredClaims{
		Subject:   "admin",
		IssuedAt:  jwt.NewNumericDate(time.Now()),
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(tokenTTL)),
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
}

// Verify проверяет подпись и срок токена.
func (a *Auth) Verify(token string) error {
	if a.db == nil {
		return errors.New("сессии отключены для этой роли")
	}
	secret, err := a.db.GetSetting(models.SettingJWTSecret)
	if err != nil || secret == "" {
		return errors.New("сессии недоступны")
	}
	_, err = jwt.Parse(token, func(*jwt.Token) (any, error) { return []byte(secret), nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired(), jwt.WithSubject("admin"))
	if err != nil {
		return errors.New("невалидный токен")
	}
	return nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (a *Auth) ChangePassword(current, next string) error {
	return setPassword(a.db, &current, next, false)
}

// ResetPassword is only for the local terminal command.
func ResetPassword(d *db.DB, next string, initialOnly bool) error {
	return setPassword(d, nil, next, initialOnly)
}

func setPassword(d *db.DB, current *string, next string, initialOnly bool) error {
	if utf8.RuneCountInString(next) < 15 || len(next) > 72 || !utf8.ValidString(next) {
		return ErrLength
	}
	secret, err := d.GetSetting(models.SettingJWTSecret)
	if err != nil || secret == "" {
		return errors.New("база панели ещё не инициализирована")
	}
	hash, err := d.GetSetting(models.SettingAdminPasswordHash)
	if err != nil {
		return err
	}
	if initialOnly && hash != "" {
		return ErrChanged
	}
	if current != nil {
		if len(*current) > 72 || bcrypt.CompareHashAndPassword([]byte(hash), []byte(*current)) != nil {
			return ErrPassword
		}
		if *current == next {
			return ErrSame
		}
	} else if hash != "" && bcrypt.CompareHashAndPassword([]byte(hash), []byte(next)) == nil {
		return ErrSame
	}
	encoded, err := bcrypt.GenerateFromPassword([]byte(next), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	// Compare-and-swap also serializes password changes across CLI and web processes.
	return d.Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&models.Setting{}).Where("key = ? AND value = ?", models.SettingJWTSecret, secret).Update("value", randomHex(32))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrChanged
		}
		return tx.Save(&models.Setting{Key: models.SettingAdminPasswordHash, Value: string(encoded)}).Error
	})
}
