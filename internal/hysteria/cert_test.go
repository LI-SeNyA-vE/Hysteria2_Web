package hysteria

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"net"
	"testing"
	"time"
)

func TestVerifyTLSBundleChecksTrustAndIdentity(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("192.0.2.1")}, IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	bundle := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	address := cert.IPAddresses[0].String()
	if err := verifyTLSBundle(bundle, address, roots); err != nil {
		t.Fatal(err)
	}
	if err := verifyTLSBundle(bundle, "wrong.invalid", roots); err == nil {
		t.Fatal("accepted the wrong certificate identity")
	}
	if err := verifyTLSBundle(bundle, address, x509.NewCertPool()); err == nil {
		t.Fatal("accepted an untrusted certificate")
	}
}
