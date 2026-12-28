package api

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hysteria2-web/internal/auth"
	"hysteria2-web/internal/db"
	"hysteria2-web/internal/hysteria"
	"hysteria2-web/internal/models"
)

func TestOccupiedUDPRejectsWholeUpdate(t *testing.T) {
	dir := t.TempDir()
	d, err := db.Open("", dir)
	if err != nil {
		t.Fatal(err)
	}
	main := models.Server{Name: "main", Role: models.RoleMainNode1, Hy2Port: 443, ConfigPort: 443, SNI: "original.example.com"}
	if err := d.Create(&main).Error; err != nil {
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
	h := NewServer(a, d, false, hysteria.New(dir, 443, d), nil, nil, "").Handler()
	occupied, err := net.ListenPacket("udp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	port := occupied.LocalAddr().(*net.UDPAddr).Port
	for _, path := range []string{"/api/hysteria/config", fmt.Sprintf("/api/servers/%d/config", main.ID)} {
		body := fmt.Sprintf(`{"port":%d,"sni":"new.example.com"}`, port)
		req := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "например") {
			t.Fatalf("expected alternative for %s: %d %s", path, rec.Code, rec.Body.String())
		}
		var saved models.Server
		if err := d.First(&saved, main.ID).Error; err != nil {
			t.Fatal(err)
		}
		if saved.ConfigPort != 443 || saved.SNI != main.SNI {
			t.Fatal("partially saved a rejected update")
		}
	}
}

func TestAgentOnlyHasNoAdminRoutes(t *testing.T) {
	h := NewServer(auth.NewNodeAuth("test"), nil, false, nil, nil, nil, "").Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/settings", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unexpected status %d", rec.Code)
	}
}
