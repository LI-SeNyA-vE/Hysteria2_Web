package hysteria

import (
	"testing"
	"time"
)

func TestACMEStatusReportsCertificateMetadata(t *testing.T) {
	m := New(t.TempDir(), 8443, nil)
	if _, err := m.generateCert(); err != nil {
		t.Fatal(err)
	}
	status := m.ACMEStatus()
	if status.CertSource != "selfSigned" || status.CertIssuer != "hysteria2" {
		t.Fatalf("unexpected certificate metadata: %+v", status)
	}
	if status.CertExpiry == nil || !status.CertExpiry.After(time.Now()) {
		t.Fatalf("expected a future expiration, got %v", status.CertExpiry)
	}
	if err := m.UseTLSFiles(m.tlsCertPath(), m.tlsKeyPath()); err != nil {
		t.Fatal(err)
	}
	status = m.ACMEStatus()
	if status.CertSource != "external" || !status.ManagedTLS || status.CertExpiry == nil {
		t.Fatalf("unexpected metadata for external certificate: %+v", status)
	}
}

func TestIssueACMERejectsInvalidDomain(t *testing.T) {
	m := New(t.TempDir(), 8443, nil)
	for _, domain := range []string{"127.0.0.1", "*.example.com", "https://vpn.example.com", "vpn.example.com:443", "example", "../vpn.example.com"} {
		if err := m.IssueACME(domain); err == nil {
			t.Errorf("accepted invalid domain %q", domain)
		}
	}
	if status := m.ACMEStatus(); status.State != "idle" || status.ManagedTLS {
		t.Fatal("invalid input must not change issuer status or TLS mode")
	}
}
