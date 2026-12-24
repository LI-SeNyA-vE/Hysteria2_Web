package sub

import (
	"net/url"
	"testing"
)

func TestTrustedProfileUsesStandardTLS(t *testing.T) {
	config := URIConfig{PublicIP: "vpn.example.com", Hy2Port: 8443, CertSHA256: "test-pin", TrustedTLS: true}
	uri, err := url.Parse(BuildURI(config))
	if err != nil {
		t.Fatal(err)
	}
	if uri.Query().Has("insecure") || uri.Query().Has("pinSHA256") {
		t.Fatal("a trusted certificate profile should use standard TLS verification")
	}
	config.TrustedTLS = false
	uri, err = url.Parse(BuildURI(config))
	if err != nil {
		t.Fatal(err)
	}
	if uri.Query().Get("insecure") != "1" || uri.Query().Get("pinSHA256") != "test-pin" {
		t.Fatal("legacy self-signed profile lost its configured pin")
	}
}
