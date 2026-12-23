package cluster

import (
	"testing"

	"hysteria2-web/internal/db"
	"hysteria2-web/internal/models"
)

func TestNode1DirectWithNode2Available(t *testing.T) {
	d, err := db.Open("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	exit := models.Server{Name: "exit", Role: models.RoleNode2, PublicIP: "192.0.2.2", Hy2Port: 443, CertSHA256: "test-pin"}
	if err := d.Create(&exit).Error; err != nil {
		t.Fatal(err)
	}
	registry := NewRegistry(d)
	for _, test := range []struct {
		target string
		direct bool
	}{
		{target: "@direct", direct: true},
		{target: ""},
		{target: "exit"},
	} {
		config, err := registry.Register(RegisterRequest{Name: "entry", Role: models.RoleNode1, CascadeTarget: test.target})
		if err != nil {
			t.Fatal(err)
		}
		if (config.CascadeClient == nil) != test.direct || !config.Run {
			t.Errorf("target %q: cascade enabled=%t, run=%t", test.target, config.CascadeClient != nil, config.Run)
		}
		if err := d.Where("name = ?", "entry").Delete(&models.Server{}).Error; err != nil {
			t.Fatal(err)
		}
	}
}
