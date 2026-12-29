package hysteria

import (
	"hysteria2-web/internal/db"
	"hysteria2-web/internal/models"
	"testing"
)

func TestPersistMainCertificateIdentity(t *testing.T) {
	dir := t.TempDir()
	d, err := db.Open("", dir)
	if err != nil {
		t.Fatal(err)
	}
	main := models.Server{Name: "main", Role: models.RoleMainNode1, ConfigPort: 8443}
	if err = d.Create(&main).Error; err != nil {
		t.Fatal(err)
	}
	m := New(dir, 8443, d)
	if err = m.saveACMEIdentity("main.example.org"); err != nil {
		t.Fatal(err)
	}
	if err = d.First(&main, main.ID).Error; err != nil {
		t.Fatal(err)
	}
	for _, port := range []int{8443, 0} {
		main.ConfigPort = port
		if d.HysteriaConfig(main).SNI != "main.example.org" {
			t.Fatal("incorrect SNI")
		}
	}
	if v, _ := d.GetSetting(acmeDomainSetting); v != "main.example.org" {
		t.Fatal("missing renewal domain")
	}
}
