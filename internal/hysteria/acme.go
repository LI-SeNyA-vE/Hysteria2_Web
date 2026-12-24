package hysteria

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/acme/autocert"
)

const acmeDomainSetting = "hy2_acme_domain"

type ACMEStatus struct {
	Domain     string     `json:"domain"`
	State      string     `json:"state"`
	Error      string     `json:"error,omitempty"`
	ManagedTLS bool       `json:"managedTls"`
	CertSource string     `json:"certSource"`
	CertIssuer string     `json:"certIssuer,omitempty"`
	CertExpiry *time.Time `json:"certExpiry,omitempty"`
}

type acmeControl struct {
	mu     sync.Mutex
	ctx    context.Context
	status ACMEStatus
}

var acmeHost = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)

// ACMEStatus returns the state of the panel's certificate issuer.
func (m *Manager) ACMEStatus() ACMEStatus {
	m.acme.mu.Lock()
	status := m.acme.status
	m.acme.mu.Unlock()
	if status.State == "" {
		status.State = "idle"
	}
	certPath, _ := m.externalTLSPaths()
	status.ManagedTLS = certPath != ""
	status.CertSource = "external"
	if certPath == "" {
		certPath = filepath.Join(m.dataDir, "cert.pem")
		status.CertSource = "selfSigned"
	} else if status.Domain != "" && certPath == m.acmePath(status.Domain) {
		status.CertSource = "panel"
	}
	if bundle, err := os.ReadFile(certPath); err == nil {
		if block, _ := pem.Decode(bundle); block != nil && block.Type == "CERTIFICATE" {
			if leaf, err := x509.ParseCertificate(block.Bytes); err == nil {
				status.CertIssuer = leaf.Issuer.CommonName
				status.CertExpiry = &leaf.NotAfter
			}
		}
	}
	return status
}

// RestoreACME starts automatic renewal for a previously issued certificate.
func (m *Manager) RestoreACME(ctx context.Context) error {
	m.acme.ctx = ctx
	if m.db == nil {
		return nil
	}
	domain, err := m.db.GetSetting(acmeDomainSetting)
	if err != nil || domain == "" {
		return err
	}
	cert := m.acmePath(domain)
	if err := m.UseTLSFiles(cert, cert); err != nil {
		return err
	}
	if err := m.startACME(domain, true); err != nil {
		m.acme.mu.Lock()
		m.acme.status = ACMEStatus{Domain: domain, State: "error", Error: err.Error()}
		m.acme.mu.Unlock()
		return err
	}
	return nil
}

// IssueACME starts a local HTTP-01 job. It leaves the active certificate unchanged until issuance succeeds.
func (m *Manager) IssueACME(domain string) error {
	domain = strings.ToLower(strings.TrimSpace(domain))
	if len(domain) > 253 || !acmeHost.MatchString(domain) || net.ParseIP(domain) != nil {
		return errors.New("укажите полное доменное имя без схемы, порта или wildcard")
	}
	return m.startACME(domain, false)
}

func (m *Manager) startACME(domain string, restoring bool) error {
	m.acme.mu.Lock()
	defer m.acme.mu.Unlock()
	if m.db == nil || m.acme.ctx == nil || m.acme.ctx.Err() != nil {
		return errors.New("служба выпуска сертификатов недоступна на этом сервере")
	}
	if m.acme.status.State == "issuing" || m.acme.status.State == "active" {
		return errors.New("выпуск или обновление сертификата уже настроены")
	}
	listener, err := net.Listen("tcp", ":80")
	if err != nil {
		return errors.New("HTTP-01 требует свободный TCP 80. Если его занимает Caddy, используйте его сертификат или DNS-01")
	}
	ctx := m.acme.ctx
	m.acme.status = ACMEStatus{Domain: domain, State: "issuing"}
	go m.runACME(ctx, domain, restoring, listener)
	return nil
}

func (m *Manager) runACME(ctx context.Context, domain string, restoring bool, listener net.Listener) {
	dir := filepath.Join(m.dataDir, "panel-acme")
	issuer := autocert.Manager{
		Prompt: autocert.AcceptTOS, Cache: autocert.DirCache(filepath.Join(dir, "cache")),
		HostPolicy: autocert.HostWhitelist(domain),
	}
	httpServer := &http.Server{Handler: issuer.HTTPHandler(http.NotFoundHandler()), ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = httpServer.Serve(listener) }()
	defer httpServer.Close()
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = httpServer.Close()
		case <-done:
		}
	}()

	report := func(state string, err error) {
		status := ACMEStatus{Domain: domain, State: state}
		if err != nil {
			status.Error = err.Error()
		}
		m.acme.mu.Lock()
		m.acme.status = status
		m.acme.mu.Unlock()
	}
	certPath := m.acmePath(domain)
	refresh := func() error {
		pair, err := issuer.GetCertificate(&tls.ClientHelloInfo{ServerName: domain, SupportedCurves: []tls.CurveID{tls.CurveP256}, SignatureSchemes: []tls.SignatureScheme{tls.ECDSAWithP256AndSHA256}})
		if err != nil {
			return err
		}
		var bundle []byte
		for _, der := range pair.Certificate {
			bundle = append(bundle, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...)
		}
		if err := verifyTLSBundle(bundle, domain, nil); err != nil {
			return err
		}
		return writeACMEPair(pair, bundle, certPath)
	}
	for {
		err := refresh()
		if err == nil {
			break
		}
		if !restoring {
			report("error", err)
			return
		}
		report("active", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(15 * time.Minute):
		}
	}
	if ctx.Err() != nil {
		return
	}
	if !restoring {
		oldCert, oldKey := m.externalTLSPaths()
		wasRunning := m.IsRunning()
		restore := func() {
			m.setExternalTLSPaths(oldCert, oldKey)
			if wasRunning && !m.IsRunning() {
				_ = m.Start()
				return
			}
			_ = m.ReloadConfig()
		}
		if err := m.UseTLSFiles(certPath, certPath); err != nil {
			report("error", err)
			return
		}
		if err := m.ReloadConfig(); err != nil {
			restore()
			report("error", err)
			return
		}
		if err := m.db.SetSetting(acmeDomainSetting, domain); err != nil {
			restore()
			report("error", err)
			return
		}
	}
	report("active", nil)
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			report("active", refresh())
		}
	}
}

func (m *Manager) acmePath(domain string) string {
	return filepath.Join(m.dataDir, "panel-acme", domain, "tls.pem")
}

func writeACMEPair(pair *tls.Certificate, bundle []byte, cert string) error {
	dir := filepath.Dir(cert)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	privateKey, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		return err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateKey})
	if _, err := tls.X509KeyPair(bundle, keyPEM); err != nil {
		return err
	}
	combined := append(bundle, keyPEM...)
	current, _ := os.ReadFile(cert)
	if bytes.Equal(combined, current) {
		return nil
	}
	return replaceACMEFile(cert, combined)
}

func replaceACMEFile(path string, value []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".acme-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(value); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
