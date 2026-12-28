package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"

	"golang.org/x/term"

	"hysteria2-web/internal/auth"
	"hysteria2-web/internal/config"
	"hysteria2-web/internal/db"
	"hysteria2-web/internal/models"
)

func resetAdminPassword(cfg *config.Config, initialOnly bool) error {
	if !cfg.HasDatabase() {
		return errors.New("смена пароля доступна только на Main")
	}
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return errors.New("откройте интерактивный терминал SSH с параметром -t")
	}
	d, err := db.OpenExisting(cfg.DB.DSN, cfg.DataDir)
	if err != nil {
		return errors.New("не удалось открыть базу панели, проверьте -config и права доступа")
	}
	if initialOnly {
		hash, err := d.GetSetting(models.SettingAdminPasswordHash)
		if err != nil {
			return errors.New("проверьте базу панели")
		}
		if hash != "" {
			fmt.Fprintln(os.Stderr, "Пароль администратора уже задан.")
			return nil
		}
	}
	fmt.Fprintln(os.Stderr, "Минимум 15 символов, максимум 72 байта UTF-8. Ввод скрыт.")
	fmt.Fprint(os.Stderr, "Новый пароль администратора: ")
	password, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return errors.New("ввод отменён")
	}
	defer clear(password)
	fmt.Fprint(os.Stderr, "Повторите пароль: ")
	confirm, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return errors.New("ввод отменён")
	}
	defer clear(confirm)
	if !bytes.Equal(password, confirm) {
		return errors.New("пароли не совпадают")
	}
	if err := auth.ResetPassword(d, string(password), initialOnly); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Пароль сохранён. Войдите в панель заново.")
	return nil
}
