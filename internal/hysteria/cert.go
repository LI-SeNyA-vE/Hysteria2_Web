package hysteria

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (m *Manager) certExists() bool {
	_, certErr := os.Stat(m.tlsCertPath())
	_, keyErr := os.Stat(m.tlsKeyPath())
	return certErr == nil && keyErr == nil
}

// generateCert создаёт self-signed ECDSA P-256 сертификат на 10 лет.
// Возвращает SHA-256 pin в формате "AA:BB:..." (uppercase colon-hex).
func (m *Manager) generateCert() (string, error) {
	if m.HasExternalTLS() {
		return "", fmt.Errorf("сертификат управляется внешним сервисом")
	}
	if err := os.MkdirAll(m.dataDir, 0o755); err != nil {
		return "", err
	}

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", fmt.Errorf("генерация ключа: %w", err)
	}

	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "hysteria2"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(10 * 365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return "", fmt.Errorf("создание сертификата: %w", err)
	}

	// SHA-256 пин — верхний регистр через двоеточие
	hash := sha256.Sum256(derBytes)
	parts := make([]string, 32)
	for i, b := range hash {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	pin := strings.Join(parts, ":")

	// Записываем cert.pem
	certFile, err := os.Create(filepath.Join(m.dataDir, "cert.pem"))
	if err != nil {
		return "", fmt.Errorf("запись cert.pem: %w", err)
	}
	defer certFile.Close()
	if err := pem.Encode(certFile, &pem.Block{Type: "CERTIFICATE", Bytes: derBytes}); err != nil {
		return "", err
	}

	// Записываем key.pem
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return "", fmt.Errorf("сериализация ключа: %w", err)
	}
	keyFile, err := os.Create(filepath.Join(m.dataDir, "key.pem"))
	if err != nil {
		return "", fmt.Errorf("запись key.pem: %w", err)
	}
	defer keyFile.Close()
	if err := pem.Encode(keyFile, &pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}); err != nil {
		return "", err
	}

	return pin, nil
}

// UseTLSFiles configures a certificate and key managed outside the panel.
func (m *Manager) UseTLSFiles(certPath, keyPath string) error {
	if _, err := tls.LoadX509KeyPair(certPath, keyPath); err != nil {
		return fmt.Errorf("не удалось загрузить пару сертификат/ключ: %w", err)
	}
	m.setExternalTLSPaths(certPath, keyPath)
	return nil
}

func (m *Manager) setExternalTLSPaths(cert, key string) {
	m.tlsMu.Lock()
	defer m.tlsMu.Unlock()
	m.managedCertPath, m.managedKeyPath = cert, key
}

func (m *Manager) externalTLSPaths() (string, string) {
	m.tlsMu.RLock()
	defer m.tlsMu.RUnlock()
	return m.managedCertPath, m.managedKeyPath
}

// HasExternalTLS reports whether certificate renewal is managed outside the self-signed generator.
func (m *Manager) HasExternalTLS() bool {
	cert, _ := m.externalTLSPaths()
	return cert != ""
}

// LoadManagedTLSCertificate reads the current trusted-mode certificate and key.
// The files may have been replaced by ACME since the last handshake.
func (m *Manager) LoadManagedTLSCertificate() (*tls.Certificate, error) {
	certPath, keyPath := m.externalTLSPaths()
	if certPath == "" {
		return nil, fmt.Errorf("доверенный сертификат ещё не настроен")
	}
	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return nil, err
	}
	return &pair, nil
}

func (m *Manager) tlsCertPath() string {
	if cert, _ := m.externalTLSPaths(); cert != "" {
		return cert
	}
	return filepath.Join(m.dataDir, "cert.pem")
}

func (m *Manager) tlsKeyPath() string {
	if _, key := m.externalTLSPaths(); key != "" {
		return key
	}
	return filepath.Join(m.dataDir, "key.pem")
}

// VerifyTLSIdentity verifies the current certificate using system trust and the client's expected name.
func (m *Manager) VerifyTLSIdentity(serverName string) error {
	bundle, err := os.ReadFile(m.tlsCertPath())
	if err != nil {
		return err
	}
	return verifyTLSBundle(bundle, serverName, nil)
}

func verifyTLSBundle(bundle []byte, serverName string, roots *x509.CertPool) error {
	if serverName == "" {
		return fmt.Errorf("не указано имя сервера для проверки сертификата")
	}
	cert, rest := pem.Decode(bundle)
	if cert == nil || cert.Type != "CERTIFICATE" {
		return fmt.Errorf("в файле нет сертификата")
	}
	leaf, err := x509.ParseCertificate(cert.Bytes)
	if err != nil {
		return err
	}
	intermediates := x509.NewCertPool()
	intermediates.AppendCertsFromPEM(rest)
	_, err = leaf.Verify(x509.VerifyOptions{DNSName: serverName, Roots: roots, Intermediates: intermediates})
	return err
}
