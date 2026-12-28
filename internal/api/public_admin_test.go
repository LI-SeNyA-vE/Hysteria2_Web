package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hysteria2-web/internal/auth"
	"hysteria2-web/internal/cluster"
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

	panel := NewServer(a, d, true, nil, cluster.NewRegistry(d), nil, "https://vpn.example.com")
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
	request("POST", "/api/node/register", "", "", 401)
	request("POST", "/api/node/heartbeat", "", "", 401)
	request("GET", "/api/servers", "", "", 401)
	body, _ := json.Marshal(map[string]string{"password": password})
	login := request("POST", "/api/login", string(body), "", 200)
	var result struct{ Token string }
	if err := json.Unmarshal(login.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	request("GET", "/api/servers", "", result.Token, 200)
	request("POST", "/api/servers/invites", "", "", 401)
	issue := func(installed bool) string {
		b, _ := json.Marshal(map[string]any{"role": "node1", "installed": installed})
		resp := request("POST", "/api/servers/invites", string(b), result.Token, 200)
		var v struct{ Token string }
		if json.Unmarshal(resp.Body.Bytes(), &v) != nil || v.Token == "" {
			t.Fatal("missing invitation")
		}
		return v.Token
	}
	node := func(path, key, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/node/"+path, strings.NewReader(body))
		r.Header.Set("X-Node-Invite", key)
		r.Header.Set("X-Node-Token", key)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d want %d", path, w.Code, want)
		}
		return w.Body.String()
	}
	const reg = `{"name":"entry","role":"node1","hy2Port":443}`
	shared, _ := a.NodeToken()
	node("register", shared, reg, 403)
	invite := issue(false)
	key := node("exchange", invite, "", 200)
	node("exchange", invite, "", 403)
	node("register", key, strings.Replace(reg, "node1", "node2", 1), 403)
	node("register", key, reg, 200)
	node("register", key, reg, 200)
	node("heartbeat", key, reg, 200)
	other := strings.Replace(reg, "entry", "other", 1)
	node("register", key, other, 403)
	manual := issue(true)
	node("register", manual, reg, 403)
	node("register", manual, other, 200)
	node("heartbeat", key, other, 403)
	node("heartbeat", manual, other, 200)
	public := handler
	handler = panel.Handler()
	node("register", shared, reg, 403)
	node("heartbeat", shared, reg, 403)
	handler = public
	for i := 0; i < 5; i++ {
		request("POST", "/api/login", "bad json", "", 400)
	}
	request("POST", "/api/login", string(body), "", http.StatusTooManyRequests)
	request("GET", "/api/servers", "", result.Token, 200)
	handler = panel.SubscriptionHandler()
	request("GET", "/servers", "", "", 404)
}
