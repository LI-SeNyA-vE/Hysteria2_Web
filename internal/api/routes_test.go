package api

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"hysteria2-web/internal/cluster"
	"hysteria2-web/internal/db"
	"hysteria2-web/internal/models"
)

func TestCascadeRoutes(t *testing.T) {
	d, err := db.Open("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reg := cluster.NewRegistry(d)
	panel := NewServer(nil, d, false, nil, reg, nil, "")
	h := chi.NewRouter()
	h.Put("/{id}", panel.handleRoute)
	for _, n := range []models.Server{
		{Name: "main", Role: "main_node1", CascadeTarget: "@direct"},
		{Name: "entry", Role: "node1", CascadeTarget: "@direct"},
		{Name: "exit1", Role: "node2", PublicIP: "192.0.2.1", Hy2Port: 443, CertSHA256: "pin1"},
		{Name: "exit2", Role: "node2", PublicIP: "192.0.2.2", Hy2Port: 443, CertSHA256: "pin2"},
	} {
		if err := d.Create(&n).Error; err != nil {
			t.Fatal(err)
		}
	}
	put := func(id int, target string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("PUT", fmt.Sprintf("/%d", id), strings.NewReader(fmt.Sprintf(`{"target":%q}`, target))))
		if w.Code != want {
			t.Fatalf("status %d for %d %q", w.Code, id, target)
		}
	}
	put(2, "entry", 400)
	put(3, "@direct", 404)
	put(2, "missing", 400)
	put(2, "exit2", 204)
	cfg, err := reg.Register(cluster.RegisterRequest{Name: "entry", Role: "node1", CascadeTarget: "@direct", Hy2Port: 443})
	if err != nil || cfg.CascadeClient == nil || cfg.CascadeClient.PinSHA256 != "pin2" {
		t.Fatal("route lost on agent restart", err)
	}
	if reg.BuildDesiredConfig("main_node1", "main").CascadeClient != nil {
		t.Fatal("changed unrelated route")
	}
	put(1, "exit1", 204)
	if c := reg.BuildDesiredConfig("main_node1", "main").CascadeClient; c == nil || c.PinSHA256 != "pin1" {
		t.Fatal("wrong Main exit")
	}
	if err := d.Delete(&models.Server{}, 4).Error; err != nil {
		t.Fatal(err)
	}
	if reg.BuildDesiredConfig("node1", "entry").Run {
		t.Fatal("missing explicit exit must stop entry")
	}
	put(2, "@direct", 204)
	if c := reg.BuildDesiredConfig("node1", "entry"); !c.Run || c.CascadeClient != nil {
		t.Fatal("direct route not restored")
	}
}
