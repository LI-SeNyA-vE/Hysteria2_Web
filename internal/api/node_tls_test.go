package api

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"hysteria2-web/internal/cluster"
	"hysteria2-web/internal/db"
	"hysteria2-web/internal/hysteria"
	"hysteria2-web/internal/models"
)

func TestEntryTLSLifecycle(t *testing.T) {
	d, err := db.Open("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reg := cluster.NewRegistry(d)
	s := Server{db: d, registry: reg}
	node := models.Server{Role: models.RoleNode1, Name: "entry", NodeKeyHash: "first", PublicIP: "192.0.2.10", CertSHA256: "old", Hy2Port: 443}
	if err = d.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	if reg.NodeDomain(node) != "" {
		t.Fatal("enabled without consent")
	}
	if err = d.SetSetting("node_tls_zone", "vpn.example.com"); err != nil {
		t.Fatal(err)
	}
	name := reg.BuildDesiredConfig(node.Role, node.Name).TLSDomain
	other := node
	other.NodeKeyHash = "second"
	otherName := reg.NodeDomain(other)
	if !strings.HasSuffix(name, ".vpn.example.com") || name == otherName {
		t.Fatal("missing unique names")
	}
	other.Role = models.RoleNode2
	if reg.NodeDomain(other) != "" {
		t.Fatal("issued for exit")
	}
	token := strings.Repeat("a", 43)
	ch := cluster.Challenge{Name: node.Name, Domain: name, Value: token + "." + strings.Repeat("b", 43)}
	if reg.Authorize("second", ch) == nil {
		t.Fatal("wrong node accepted")
	}
	if err = reg.Authorize("first", ch); err != nil {
		t.Fatal(err)
	}
	ch.Domain = otherName
	if reg.Authorize("first", ch) == nil {
		t.Fatal("wrong domain accepted")
	}
	for _, host := range []string{name, otherName} {
		w := httptest.NewRecorder()
		reg.Challenges.ServeHTTP(w, httptest.NewRequest("GET", "http://"+host+"/.well-known/acme-challenge/"+token, nil))
		if (w.Body.String() == ch.Value) != (host == name) {
			t.Fatalf("challenge routing %s: %d", host, w.Code)
		}
	}
	check := func(strict bool) {
		t.Helper()
		link, err := s.userConnection(httptest.NewRequest("GET", "/", nil), models.User{ServerID: node.ID, Name: "test"}, "entry")
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(link)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if u.Hostname() != node.PublicIP || q.Has("insecure") == strict || q.Has("pinSHA256") == strict || (q.Get("sni") == name) != strict {
			t.Fatalf("wrong TLS mode strict=%v", strict)
		}
	}
	check(false)
	expiry := time.Now().Add(-time.Hour)
	st := hysteria.ACMEStatus{Domain: name, State: "active", ManagedTLS: true, CertSource: "panel", CertExpiry: &expiry}
	hb := cluster.HeartbeatRequest{Name: node.Name, KeyHash: "first", Running: true, CertSHA256: "new", TLS: &st}
	send := func() {
		t.Helper()
		if _, err := reg.Heartbeat(hb); err != nil {
			t.Fatal(err)
		}
	}
	send()
	check(false)
	expiry = time.Now().Add(24 * time.Hour)
	st.Domain = otherName
	send()
	check(false)
	st.Domain = name
	send()
	check(true)
	st.State = "error"
	send()
	check(true)
}
