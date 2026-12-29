package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gorm.io/gorm"

	"hysteria2-web/internal/api"
	"hysteria2-web/internal/appproxy"
	"hysteria2-web/internal/auth"
	"hysteria2-web/internal/cluster"
	"hysteria2-web/internal/config"
	"hysteria2-web/internal/db"
	"hysteria2-web/internal/hysteria"
	"hysteria2-web/internal/logbuf"
	"hysteria2-web/internal/models"
)

func main() {
	cfgPath := flag.String("config", "panel.yaml", "путь к файлу конфигурации")
	firewall := flag.Bool("configure-firewall", false, "разрешить публичные порты новой установки")
	prepare := flag.Bool("prepare-install", false, "проверить порты и вывести YAML для новой установки")
	installVPN := flag.Bool("install-hysteria", false, "установить Hysteria без запуска служб")
	resetPassword := flag.Bool("reset-admin-password", false, "сменить пароль администратора в терминале")
	initPassword := flag.Bool("init-admin-password", false, "задать первый пароль администратора")
	flag.Parse()

	// Перехватываем log.Default() в кольцевой буфер (параллельно с os.Stderr).
	panelBuf := logbuf.New()
	log.SetOutput(io.MultiWriter(os.Stderr, panelBuf))

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("конфигурация: %v", err)
	}

	if *firewall {
		if flag.NArg() != 0 || *installVPN || *prepare || *resetPassword || *initPassword {
			log.Fatal("укажите только режим настройки фаервола")
		}
		if err := configureFirewall(cfg); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *resetPassword || *initPassword {
		if flag.NArg() != 0 || *installVPN || *prepare || (*resetPassword && *initPassword) {
			log.Fatal("укажите только режим смены пароля и конфигурацию")
		}
		if err := resetAdminPassword(cfg, *initPassword); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *installVPN {
		if cfg.RunsHysteria() {
			if err := hysteria.New(cfg.DataDir, cfg.Hy2.Port, nil).Install(context.Background()); err != nil {
				log.Fatal(err)
			}
		}
		return
	}
	if *prepare {
		if err := prepareInstall(cfg); err != nil {
			log.Fatal(err)
		}
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var (
		d   *db.DB
		a   *auth.Auth
		mgr *hysteria.Manager
		reg *cluster.Registry
	)

	if cfg.HasDatabase() {
		d, err = db.Open(cfg.DB.DSN, cfg.DataDir)
		if err != nil {
			log.Fatalf("база данных: %v", err)
		}
		var needsPassword bool
		a, needsPassword, err = auth.Bootstrap(d, cfg.BootstrapNodeToken)
		if err != nil {
			log.Fatalf("auth bootstrap: %v", err)
		}
		if needsPassword {
			log.Print("Задайте пароль администратора командой panel -init-admin-password с конфигурацией Main")
		}
		reg = cluster.NewRegistry(d)
		if err := reg.InitTLS(ctx); err != nil {
			log.Printf("ACME узлов: %v", err)
		}
	} else {
		a = auth.NewNodeAuth(cfg.Main.Token)
		log.Printf("Нода запущена (роль: %s, main: %s)", cfg.Role, cfg.Main.URL)
	}

	if cfg.RunsHysteria() {
		mgr = hysteria.NewWithPorts(cfg.DataDir, cfg.Hy2.Port, cfg.Hy2.StatsPort, cfg.Hy2.SocksPort, d)
		if reg != nil {
			mgr.ShareChallenges(&reg.Challenges)
		}
		if err := mgr.RestoreACME(ctx); err != nil {
			log.Printf("не удалось запустить продление ACME: %v", err)
		}
		if !mgr.HasExternalTLS() && cfg.Hy2.TLSCert != "" {
			if err := mgr.UseTLSFiles(cfg.Hy2.TLSCert, cfg.Hy2.TLSKey); err != nil {
				log.Fatalf("сертификат Hysteria2: %v", err)
			}
		}

		if d != nil {
			// Авто-старт: запускаем если не было явной остановки пользователем ("0").
			// Пустая строка = первый запуск / переустановка → тоже пробуем стартовать.
			manualStop, _ := d.GetSetting(models.SettingHy2ManualStop)
			if stopped, _ := d.GetSetting(models.SettingHy2Running); stopped != "0" && manualStop != "1" {
				if err := mgr.Start(); err != nil {
					log.Printf("авто-старт hysteria2 пропущен: %v", err)
				}
			}
			go mgr.PollTrafficForever(ctx)
		}
	}

	if d != nil {
		registerSelf(d, cfg, mgr)
	}

	// Для нод (без БД): NodeAgent регистрируется на main и применяет DesiredNodeConfig.
	var proxyCert func() (*tls.Certificate, error)
	if reg != nil && mgr != nil {
		proxyCert = mgr.LoadManagedTLSCertificate
	}
	var routeSOCKS func(uint, uint) string
	if mgr != nil {
		routeSOCKS = mgr.RouteSOCKS
	}
	proxies := appproxy.New(ctx, proxyCert, routeSOCKS)
	if mgr != nil && (cfg.Role == models.RoleMainNode1 || cfg.Role == models.RoleNode1) {
		proxies.SetServiceRoutes(mgr.ServiceRoutes)
	}
	// Reserve before the first sync: the panel and cascade listeners can start later.
	proxies.ReserveTCP(proxyServicePorts(cfg)...)
	firewallDone := make(chan struct{})
	go func() { defer close(firewallDone); proxies.RunFirewall(cfg.DataDir, cfg.Firewall == "off") }()
	if cfg.IsNode() && mgr != nil {
		agent := cluster.NewNodeAgent(cfg, mgr, proxies)
		go agent.Run(ctx)
	}

	// Для main_node1: self-apply каскадного конфига (NodeAgent не запускается т.к. нет remote main).
	if cfg.Role == models.RoleMainNode1 && mgr != nil && reg != nil {
		go func() {
			var lastVer int64
			apply := func() {
				desired := reg.BuildDesiredConfig(models.RoleMainNode1, "main")
				if desired.Version == lastVer {
					return
				}
				nc := hysteria.NodeConfig{
					Routes:        desired.ServerConfig.Routes,
					Port:          desired.ServerConfig.Port,
					Transport:     desired.ServerConfig.Transport,
					Users:         desired.ServerConfig.Users,
					ObfsPassword:  desired.ServerConfig.ObfsPassword,
					MasqueradeURL: desired.ServerConfig.MasqueradeURL,
					StatsSecret:   desired.ServerConfig.StatsSecret,
					BandwidthUp:   desired.ServerConfig.BandwidthUp,
					BandwidthDown: desired.ServerConfig.BandwidthDown,
					Run:           desired.Run,
				}
				nc.Cascade = desired.CascadeClient
				if err := mgr.ApplyNodeConfig(ctx, nc); err != nil {
					log.Printf("main_node1: применение каскадного конфига: %v", err)
					return
				}
				lastVer = desired.Version
			}
			t := time.NewTicker(15 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					apply()
				}
			}
		}()
	}

	if reg != nil {
		go reg.RunProxies(ctx, proxies)
	}
	panel := api.NewServer(a, d, cfg.Dev, mgr, reg, panelBuf, cfg.SubscriptionOrigin())
	srv := &http.Server{
		Addr:         cfg.HTTPAddr,
		Handler:      panel.Handler(),
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  120 * time.Second,
	}
	adminListener, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		log.Fatalf("HTTP сервер: %v", err)
	}
	publicHandler := panel.SubscriptionHandler()
	if cfg.PublicAdmin {
		publicHandler = panel.PublicAdminHandler()
	}
	publicHTTPS := startSubscriptionHTTPS(cfg, mgr, publicHandler)

	go func() {
		log.Printf("HTTP сервер запущен на %s (роль: %s)", adminListener.Addr(), cfg.Role)
		if err := srv.Serve(adminListener); err != nil && err != http.ErrServerClosed {
			log.Fatalf("HTTP сервер: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("Завершение работы...")

	if mgr != nil && mgr.IsRunning() {
		_ = mgr.Stop()
	}

	if mgr != nil {
		mgr.ShutdownClients()
	}
	shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if publicHTTPS != nil {
		if err := publicHTTPS.Shutdown(shutCtx); err != nil {
			log.Printf("завершение публичного HTTPS: %v", err)
		}
	}
	if err := srv.Shutdown(shutCtx); err != nil {
		log.Printf("принудительное завершение: %v", err)
	}
	select {
	case <-firewallDone:
	case <-time.After(25 * time.Second):
		log.Print("Очистка правил прокси продолжится при следующем запуске")
	}
}

func proxyServicePorts(cfg *config.Config) []int {
	var ports []int
	addListener := func(addr string) {
		if _, service, err := net.SplitHostPort(addr); err == nil {
			if p, err := net.LookupPort("tcp", service); err == nil {
				ports = append(ports, p)
			}
		}
	}
	addListener(cfg.HTTPAddr)
	if cfg.RunsHysteria() || cfg.Hy2.TLSCert != "" {
		addListener(cfg.SubscriptionHTTPSAddr())
	}
	if cfg.RunsHysteria() {
		ports = append(ports, cfg.Hy2.StatsPort)
		if cfg.Role != models.RoleNode2 {
			ports = append(ports, cfg.Hy2.SocksPort)
		}
	}
	return ports
}

func registerSelf(d *db.DB, cfg *config.Config, mgr *hysteria.Manager) {
	host, port, _ := net.SplitHostPort(cfg.HTTPAddr)
	if host == "" {
		host = "localhost"
	}
	panelURL := "http://" + net.JoinHostPort(host, port)
	now := time.Now()
	hy2Ver := ""
	if mgr != nil {
		hy2Ver = mgr.Status().Version
	}
	var s models.Server
	err := d.Where("name = ?", "main").First(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		s = models.Server{
			Name:       "main",
			Role:       cfg.Role,
			PublicIP:   cfg.PublicIP,
			PanelURL:   panelURL,
			Hy2Port:    cfg.Hy2.Port,
			Hy2Version: hy2Ver,
			LastSeenAt: &now,
		}
		if err := d.Create(&s).Error; err != nil {
			log.Printf("предупреждение: не удалось создать запись сервера: %v", err)
		}
		return
	}
	updates := map[string]any{
		"role":         cfg.Role,
		"public_ip":    cfg.PublicIP,
		"panel_url":    panelURL,
		"hy2_port":     cfg.Hy2.Port,
		"last_seen_at": &now,
	}
	if hy2Ver != "" {
		updates["hy2_version"] = hy2Ver
	}
	d.Model(&s).Updates(updates)
}
