package hysteria

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/crypto/acme"
)

// Keep the ACME account and certificate keys on the node. Only the
// HTTP-01 key authorization travels to Main, before Accept is called.
func nodeAccount(dir string) (*ecdsa.PrivateKey, error) {
	path := filepath.Join(dir, "account.der")
	if b, err := os.ReadFile(path); err == nil {
		return x509.ParseECPrivateKey(b)
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	b, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, err
	}
	return key, replaceACMEFile(path, b)
}

func (m *Manager) nodeCertificate(ctx context.Context, domain string) (*tls.Certificate, error) {
	path := m.acmePath(domain)
	if pair, err := tls.LoadX509KeyPair(path, path); err == nil {
		if leaf, err := x509.ParseCertificate(pair.Certificate[0]); err == nil && time.Until(leaf.NotAfter) > (leaf.NotAfter.Sub(leaf.NotBefore)/3) && m.VerifyTLSIdentity(domain) == nil {
			return &pair, nil
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	account, err := nodeAccount(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	client := &acme.Client{Key: account, DirectoryURL: acme.LetsEncryptURL}
	if _, err := client.Register(ctx, &acme.Account{}, acme.AcceptTOS); err != nil && !errors.Is(err, acme.ErrAccountAlreadyExists) {
		return nil, err
	}
	order, err := client.AuthorizeOrder(ctx, acme.DomainIDs(domain))
	if err != nil {
		return nil, err
	}
	for _, u := range order.AuthzURLs {
		auth, err := client.GetAuthorization(ctx, u)
		if err != nil {
			return nil, err
		}
		if auth.Status == acme.StatusValid {
			continue
		}
		if err := publishHTTP(ctx, client, auth, m.acme.relay); err != nil {
			return nil, err
		}
	}
	order, err = client.WaitOrder(ctx, order.URI)
	if err != nil {
		return nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{DNSNames: []string{domain}}, key)
	if err != nil {
		return nil, err
	}
	chain, _, err := client.CreateOrderCert(ctx, order.FinalizeURL, csr, true)
	if err != nil {
		return nil, err
	}
	return &tls.Certificate{Certificate: chain, PrivateKey: key}, nil
}

func publishHTTP(ctx context.Context, client *acme.Client, auth *acme.Authorization, relay func(context.Context, string) error) error {
	for _, ch := range auth.Challenges {
		if ch.Type != "http-01" {
			continue
		}
		value, err := client.HTTP01ChallengeResponse(ch.Token)
		if err != nil {
			return err
		}
		if err := relay(ctx, value); err != nil {
			return err
		}
		_, err = client.Accept(ctx, ch)
		return err
	}
	return errors.New("HTTP-01 недоступен")
}
