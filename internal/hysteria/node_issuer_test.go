package hysteria

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/acme"
)

func TestNodeAccountAndChallenge(t *testing.T) {
	dir := t.TempDir()
	key, err := nodeAccount(dir)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "account.der"))
	if err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatal("account file permissions")
	}
	again, err := nodeAccount(dir)
	if err != nil || !key.Equal(again) {
		t.Fatal("account changed after restart")
	}
	other, err := nodeAccount(t.TempDir())
	if err != nil || key.Equal(other) {
		t.Fatal("shared key")
	}
	token := strings.Repeat("x", 43)
	auth := acme.Authorization{Challenges: []*acme.Challenge{{Type: "tls-alpn-01"}, {Type: "http-01", Token: token}}}
	stop := errors.New("relay unavailable")
	err = publishHTTP(context.Background(), &acme.Client{Key: key}, &auth, func(_ context.Context, value string) error {
		if !keyAuth.MatchString(value) || !strings.HasPrefix(value, token+".") {
			t.Fatal("invalid HTTP challenge")
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatal("accepted before Main acknowledgement")
	}
}
