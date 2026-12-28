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

func TestAdminPasswordLifecycle(t *testing.T) {
	dir := t.TempDir()
	d, err := db.Open("", dir)
	if err != nil {
		t.Fatal(err)
	}
	a, needsPassword, err := auth.Bootstrap(d, "")
	if err != nil || !needsPassword {
		t.Fatal("expected a locked fresh installation", err)
	}
	if _, err := a.Login(""); err == nil {
		t.Fatal("accepted empty password")
	}
	const first = "first test password"
	const second = "second test password"
	const third = "third test password"
	if err := auth.ResetPassword(d, first, true); err != nil {
		t.Fatal(err)
	}
	a, needsPassword, err = auth.Bootstrap(d, "")
	if err != nil || needsPassword {
		t.Fatal("lost existing credentials", err)
	}
	token, err := a.Login(first)
	if err != nil {
		t.Fatal(err)
	}
	h := NewServer(a, d, false, nil, nil, nil, "").PublicAdminHandler()
	change := func(bearer, old, next string, want int) {
		t.Helper()
		data, _ := json.Marshal(map[string]string{"currentPassword": old, "newPassword": next})
		req := httptest.NewRequest(http.MethodPut, "/api/password", strings.NewReader(string(data)))
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("got %d want %d", rec.Code, want)
		}
	}
	change("", first, second, 401)
	change(token, "incorrect", second, 403)
	change(token, first, "short", 400)
	change(token, first, strings.Repeat("я", 37), 400)
	change(token, first, first, 400)
	change(token, first, second, 204)
	change(token, second, third, 401)
	if _, err := a.Login(first); err == nil {
		t.Fatal("accepted previous password")
	}
	token, err = a.Login(second)
	if err != nil {
		t.Fatal(err)
	}
	cli, err := db.OpenExisting("", dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.ResetPassword(cli, third, true); err != auth.ErrChanged {
		t.Fatal("first run overwrote password", err)
	}
	if err := auth.ResetPassword(cli, third, false); err != nil {
		t.Fatal(err)
	}
	if a.Verify(token) == nil {
		t.Fatal("reset did not revoke session")
	}
	if _, err := a.Login(second); err == nil {
		t.Fatal("accepted password after reset")
	}
	if _, err := a.Login(third); err != nil {
		t.Fatal(err)
	}
}
