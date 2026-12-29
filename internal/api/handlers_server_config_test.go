package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"hysteria2-web/internal/auth"
	"hysteria2-web/internal/cluster"
	"hysteria2-web/internal/db"
	"hysteria2-web/internal/models"
)

func TestServerSettingsAreIsolated(t *testing.T) {
	d, err := db.Open("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{
		models.SettingObfsPassword: "old-obfs", models.SettingBandwidthUp: "50 mbps",
	} {
		if err := d.SetSetting(key, value); err != nil {
			t.Fatal(err)
		}
	}
	one := models.Server{Name: "one", Role: models.RoleNode1, PublicIP: "192.0.2.1", Hy2Port: 8443, CertSHA256: "first-pin"}
	two := models.Server{Name: "two", Role: models.RoleNode1, PublicIP: "192.0.2.2", Hy2Port: 443, CertSHA256: "second-pin", BandwidthUp: "70 mbps"}
	user := models.User{Name: "alice", UUID: "test-alice", Password: "sample", IsActive: true}
	for _, record := range []any{&one, &two, &user} {
		if err := d.Create(record).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Model(&user).Update("server_id", one.ID).Error; err != nil {
		t.Fatal(err)
	}
	a, _, err := auth.Bootstrap(d, "")
	if err != nil {
		t.Fatal(err)
	}
	const password = "initial test password"
	if err := auth.ResetPassword(d, password, true); err != nil {
		t.Fatal(err)
	}

	token, err := a.Login(password)
	if err != nil {
		t.Fatal(err)
	}
	reg := cluster.NewRegistry(d)
	panel := NewServer(a, d, false, nil, reg, nil, "https://main.example.com")
	handler := panel.Handler()
	request := func(method, path, body string, authenticated bool, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if authenticated {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: got %d want %d", method, path, rec.Code, want)
		}
		return rec
	}
	configPath := fmt.Sprintf("/api/servers/%d/config", one.ID)
	request(http.MethodPut, configPath, `{"port":9443}`, false, http.StatusUnauthorized)
	request(http.MethodPut, configPath, `{"port":65536}`, true, http.StatusBadRequest)
	oldOne := reg.BuildDesiredConfig(one.Role, one.Name)
	oldTwo := reg.BuildDesiredConfig(two.Role, two.Name)
	request(http.MethodPut, configPath, `{"port":9443,"obfsPassword":"","masqueradeUrl":"","bandwidthUp":"","sni":"vpn.example.com"}`, true, http.StatusNoContent)
	nextOne := reg.BuildDesiredConfig(one.Role, one.Name)
	nextTwo := reg.BuildDesiredConfig(two.Role, two.Name)
	if nextOne.ServerConfig.Port != 9443 || nextOne.ServerConfig.ObfsPassword != "" ||
		nextOne.ServerConfig.BandwidthUp != "" || nextOne.ServerConfig.MasqueradeURL != "" || nextOne.Version == oldOne.Version {
		t.Fatal("edited server did not receive its own configuration")
	}
	if nextTwo.ServerConfig.Port != 443 || nextTwo.ServerConfig.ObfsPassword != "old-obfs" ||
		nextTwo.ServerConfig.BandwidthUp != "70 mbps" || nextTwo.Version != oldTwo.Version {
		t.Fatal("another server's settings changed")
	}
	request(http.MethodPut, configPath, `{"bandwidthDown":"100 mbps"}`, true, http.StatusNoContent)
	request(http.MethodPut, configPath, `{"transport":{"disableUDP":true,"udpIdleTimeout":"10s"}}`, true, http.StatusBadRequest)
	request(http.MethodPut, configPath, `{"transport":{"speedTest":true,"quic":{"maxIdleTimeout":"45s"}}}`, true, http.StatusNoContent)
	nextTransport := reg.BuildDesiredConfig(one.Role, one.Name).ServerConfig.Transport
	if nextTransport == nil || !nextTransport.SpeedTest || nextTransport.QUIC == nil || nextTransport.QUIC.MaxIdleTimeout != "45s" {
		t.Fatal("transport settings did not reach the edited node")
	}
	if reg.BuildDesiredConfig(two.Role, two.Name).ServerConfig.Transport != nil {
		t.Fatal("transport settings leaked to another node")
	}
	request(http.MethodPut, configPath, `{"transport":{}}`, true, http.StatusNoContent)
	if reg.BuildDesiredConfig(one.Role, one.Name).ServerConfig.Transport != nil {
		t.Fatal("cannot restore transport defaults")
	}
	if reg.BuildDesiredConfig(one.Role, one.Name).Version == nextOne.Version {
		t.Fatal("changing bandwidth alone must trigger a new revision")
	}
	rec := request(http.MethodGet, fmt.Sprintf("/api/users/%d/connection", user.ID), "", true, http.StatusOK)
	var profile struct{ URI string }
	if err := json.Unmarshal(rec.Body.Bytes(), &profile); err != nil {
		t.Fatal(err)
	}
	link, err := url.Parse(profile.URI)
	if err != nil || link.Host != "192.0.2.1:9443" || link.Query().Get("sni") != "vpn.example.com" ||
		link.Query().Get("pinSHA256") != "first-pin" || link.Query().Has("obfs") {
		t.Fatal("profile does not use the assigned server settings")
	}

	rec = request(http.MethodPost, "/api/subscriptions", fmt.Sprintf(`{"userId":%d,"name":"Подписка"}`, user.ID), true, http.StatusCreated)
	var subscription subscriptionDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &subscription); err != nil {
		t.Fatal(err)
	}
	route := "/sub/" + subscription.Token
	wantURL := "https://main.example.com" + route
	if subscription.Token == "" || subscription.URL != wantURL {
		t.Fatalf("created subscription URL = %q, want %q", subscription.URL, wantURL)
	}
	rec = request(http.MethodGet, "/api/subscriptions", "", true, http.StatusOK)
	var subscriptions []subscriptionDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &subscriptions); err != nil {
		t.Fatal(err)
	}
	if len(subscriptions) != 1 || subscriptions[0].URL != wantURL {
		t.Fatalf("listed subscriptions must use the same main URL")
	}
	rec = request(http.MethodGet, route, "", false, http.StatusOK)
	decoded, err := base64.StdEncoding.DecodeString(rec.Body.String())
	subscriptionProfile, profileErr := url.Parse(string(decoded))
	if err != nil || profileErr != nil || subscriptionProfile.Fragment != "Подписка" {
		t.Fatal("the main subscription must serve the profile of the assigned node")
	}
	subscriptionProfile.Fragment = link.Fragment
	subscriptionProfile.RawFragment = link.RawFragment
	if subscriptionProfile.String() != profile.URI {
		t.Fatal("the subscription must use the assigned VPN settings")
	}
	public := panel.SubscriptionHandler()
	response := httptest.NewRecorder()
	public.ServeHTTP(response, httptest.NewRequest(http.MethodGet, route, nil))
	if response.Code != http.StatusOK || response.Body.String() != rec.Body.String() ||
		response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("the public handler must serve the same subscription without caching")
	}
	if got := response.Header().Get("Subscription-Userinfo"); got != "upload=0; download=0; total=0; expire=0" {
		t.Fatalf("unlimited subscription metadata = %q", got)
	}
	title := "base64:" + base64.StdEncoding.EncodeToString([]byte("Подписка"))
	if got := response.Header().Get("Profile-Title"); got != title {
		t.Fatalf("profile title = %q, want %q", got, title)
	}

	expires := time.Date(2030, time.January, 1, 0, 0, 0, 0, time.UTC)
	if err := d.Model(&user).Updates(map[string]any{
		"traffic_used_bytes": 2048, "traffic_limit_bytes": 1 << 30, "expire_at": expires,
	}).Error; err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	public.ServeHTTP(response, httptest.NewRequest(http.MethodHead, route, nil))
	wantMetadata := fmt.Sprintf("upload=0; download=2048; total=1073741824; expire=%d", expires.Unix())
	if got := response.Header().Get("Subscription-Userinfo"); response.Code != http.StatusOK ||
		got != wantMetadata || response.Body.Len() != 0 {
		t.Fatalf("HEAD subscription = %d, metadata %q, body length %d", response.Code, got, response.Body.Len())
	}
	editURL := fmt.Sprintf("/api/users/%d", user.ID)
	request(http.MethodPut, editURL, `{"trafficLimitGb":-1}`, true, 400)
	request(http.MethodPut, editURL, `{"expireAt":"bad"}`, true, 400)
	request(http.MethodPut, editURL, `{"trafficLimitGb":2.5,"expireAt":"2000-01-01T10:00:00+03:00"}`, true, 200)
	allowed := func() bool {
		var n int64
		if err := d.AllowedUsers().Where("id=?", user.ID).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n > 0
	}
	if allowed() {
		t.Fatal("expired user still allowed")
	}
	request(http.MethodPut, editURL, `{"expireAt":"2099-01-01T10:00:00Z"}`, true, 200)
	if !allowed() {
		t.Fatal("future expiry blocked access")
	}
	request(http.MethodPut, editURL, `{"expireAt":null}`, true, 200)
	if !allowed() {
		t.Fatal("failed to restore access")
	}
	renewed := request(http.MethodGet, route, "", false, 200)
	if renewed.Body.String() != rec.Body.String() || renewed.Header().Get("Subscription-Userinfo") != "upload=0; download=2048; total=2684354560; expire=0" {
		t.Fatal("subscription or usage changed")
	}
	request(http.MethodPut, editURL, `{"trafficLimitGb":0.000001}`, true, 200)
	if allowed() {
		t.Fatal("quota exceeded")
	}
	request(http.MethodPut, editURL, `{"trafficLimitGb":0}`, true, 200)
	if !allowed() {
		t.Fatal("failed to restore unlimited access")
	}
	for _, path := range []string{"/", "/subscriptions", "/api/subscriptions", "/api/hysteria/status"} {
		response := httptest.NewRecorder()
		public.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusNotFound {
			t.Errorf("public handler exposed %s with status %d", path, response.Code)
		}
	}
}
