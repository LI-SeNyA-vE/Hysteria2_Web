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
	"gorm.io/gorm"
	"hysteria2-web/internal/models"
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
	mu         sync.Mutex
	ctx        context.Context
	status     ACMEStatus
	challenges *Challenges
	relay      func(context.Context, string) error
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

func (m *Manager) ShareChallenges(c *Challenges) { m.acme.challenges = c }

// StartNodeACME restores the last valid bundle synchronously, before YAML generation.
func (m *Manager) StartNodeACME(domain string, relay func(context.Context, string) error) error {
	if m.db != nil || relay == nil || !ValidDomain(domain) {
		return errors.New("invalid node TLS configuration")
	}
	if m.acme.relay == nil && m.HasExternalTLS() {
		return errors.New("на узле уже настроен внешний сертификат")
	}
	m.acme.relay = relay
	cert := m.acmePath(domain)
	if _, err := os.Stat(cert); err == nil {
		if err := m.UseTLSFiles(cert, cert); err != nil {
			return err
		}
		return m.startACME(domain, true)
	}
	return m.startACME(domain, false)
}

// ActivateNodeTLS runs on the agent loop so a new key and certificate
// cannot become visible halfway through writing the server configuration.
func (m *Manager) ActivateNodeTLS(domain string) error {
	if m.db != nil || domain == "" || m.HasExternalTLS() {
		return nil
	}
	m.acme.mu.Lock()
	status := m.acme.status
	m.acme.mu.Unlock()
	if status.State != "active" || status.Domain != domain {
		return nil
	}
	path := m.acmePath(domain)
	return m.UseTLSFiles(path, path)
}

func ValidDomain(domain string) bool {
	return len(domain) <= 253 && acmeHost.MatchString(domain) && net.ParseIP(domain) == nil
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
	if !ValidDomain(domain) {
		return errors.New("укажите полное доменное имя без схемы, порта или wildcard")
	}
	return m.startACME(domain, false)
}

func (m *Manager) startACME(domain string, restoring bool) error {
	m.acme.mu.Lock()
	defer m.acme.mu.Unlock()
	if (m.db == nil && m.acme.relay == nil) || m.acme.ctx == nil || m.acme.ctx.Err() != nil {
		return errors.New("служба выпуска сертификатов недоступна на этом сервере")
	}
	if m.acme.status.State == "issuing" || m.acme.status.State == "active" {
		return errors.New("выпуск или обновление сертификата уже настроены")
	}
	ctx := m.acme.ctx
	if m.db != nil {
		if m.acme.challenges == nil {
			m.acme.challenges = &Challenges{}
		}
		if err := m.acme.challenges.Start(ctx); err != nil {
			return err
		}
	}
	m.acme.status = ACMEStatus{Domain: domain, State: "issuing"}
	go m.runACME(ctx, domain, restoring)
	return nil
}

func (m *Manager) runACME(ctx context.Context, domain string, restoring bool) {
	dir := filepath.Join(m.dataDir, "panel-acme")
	issuer := autocert.Manager{
		Prompt: autocert.AcceptTOS, Cache: autocert.DirCache(filepath.Join(dir, "cache")),
		HostPolicy: autocert.HostWhitelist(domain),
	}
	if m.db != nil {
		handler := issuer.HTTPHandler(http.NotFoundHandler())
		c := m.acme.challenges
		c.mu.Lock()
		c.local = handler
		c.mu.Unlock()
	}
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
		var pair *tls.Certificate
		var err error
		if m.db == nil {
			pair, err = m.nodeCertificate(ctx, domain)
		} else {
			pair, err = issuer.GetCertificate(&tls.ClientHelloInfo{ServerName: domain, SupportedCurves: []tls.CurveID{tls.CurveP256}, SignatureSchemes: []tls.SignatureScheme{tls.ECDSAWithP256AndSHA256}})
		}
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
	if !restoring && m.db != nil {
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
		if err := m.saveACMEIdentity(domain); err != nil {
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

// Commit client identity only after certificate verification and successful reload.
func (m *Manager) saveACMEIdentity(domain string) error {
	return m.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.Server{}).Where("name = ? AND role = ?", "main", models.RoleMainNode1).Update("sni", domain).Error; err != nil {
			return err
		}
		for _, key := range []string{models.SettingSNI, acmeDomainSetting} {
			if err := tx.Save(&models.Setting{Key: key, Value: domain}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
