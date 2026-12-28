package main

import (
	"crypto/tls"
	"errors"
	"log"
	"net"
	"net/http"
	"time"

	"hysteria2-web/internal/config"
	"hysteria2-web/internal/hysteria"
)

func startSubscriptionHTTPS(cfg *config.Config, manager *hysteria.Manager, handler http.Handler) *http.Server {
	addr := cfg.SubscriptionHTTPSAddr()
	if addr == "" || (manager == nil && cfg.Hy2.TLSCert == "") {
		return nil
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		log.Printf("HTTPS подписок: %v", err)
		return nil
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 << 10,
		TLSConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			GetCertificate: func(_ *tls.ClientHelloInfo) (*tls.Certificate, error) {
				if manager != nil {
					return manager.LoadManagedTLSCertificate()
				}
				pair, err := tls.LoadX509KeyPair(cfg.Hy2.TLSCert, cfg.Hy2.TLSKey)
				if err != nil {
					return nil, err
				}
				return &pair, nil
			},
		},
	}
	go func() {
		log.Printf("Публичный HTTPS на %s, админка: %t", listener.Addr(), cfg.PublicAdmin)
		if err := server.ServeTLS(listener, "", ""); !errors.Is(err, http.ErrServerClosed) {
			log.Printf("HTTPS подписок: %v", err)
		}
	}()
	return server
}
