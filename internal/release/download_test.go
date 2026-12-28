package release

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifiedReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "panel")
	if err := os.WriteFile(path, []byte("existing"), 0700); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("next")))
	if err := install(strings.NewReader("incomplete"), path, digest); err == nil {
		t.Fatal("accepted incorrect checksum")
	}
	if content, err := os.ReadFile(path); err != nil || string(content) != "existing" {
		t.Fatal("current executable changed")
	}
	if err := install(strings.NewReader("next"), path, digest); err != nil {
		t.Fatal(err)
	}
	if content, err := os.ReadFile(path); err != nil || string(content) != "next" {
		t.Fatal("missing replacement")
	}
}
