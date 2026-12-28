package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hysteria2-web/internal/auth"
	"hysteria2-web/internal/db"
)

func TestPublicAdmin(t *testing.T) {
	d, err := db.Open("", t.TempDir())
	if err != nil {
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

	panel := NewServer(a, d, true, nil, nil, nil, "https://vpn.example.com")
	handler := panel.PublicAdminHandler()
	request := func(method, path, body, token string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		if rec.Code != want {
			t.Fatalf("%s %s got %d want %d", method, path, rec.Code, want)
		}
		return rec
	}
	request("GET", "/servers", "", "", 200)
	request("POST", "/api/node/register", "", "", 404)
	request("POST", "/api/node/heartbeat", "", "", 404)
	request("GET", "/api/servers", "", "", 401)
	body, _ := json.Marshal(map[string]string{"password": password})
	login := request("POST", "/api/login", string(body), "", 200)
	var result struct{ Token string }
	if err := json.Unmarshal(login.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	request("GET", "/api/servers", "", result.Token, 200)
	for i := 0; i < 5; i++ {
		request("POST", "/api/login", "bad json", "", 400)
	}
	request("POST", "/api/login", string(body), "", http.StatusTooManyRequests)
	request("GET", "/api/servers", "", result.Token, 200)
	handler = panel.SubscriptionHandler()
	request("GET", "/servers", "", "", 404)
}
