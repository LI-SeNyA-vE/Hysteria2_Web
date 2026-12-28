package cluster

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"

	"hysteria2-web/internal/hysteria"
	"hysteria2-web/internal/models"
)

const nodeZone = "node_tls_zone"

type Challenge struct {
	Name   string `json:"name"`
	Domain string `json:"domain"`
	Value  string `json:"value"`
}

func (r *Registry) InitTLS(ctx context.Context) error {
	r.tlsContext = ctx
	if r.Zone() != "" {
		return r.Challenges.Start(ctx)
	}
	return nil
}

func (r *Registry) Zone() string {
	v, _ := r.db.GetSetting(nodeZone)
	return v
}

// Resolve a fresh label before committing the zone. Reject stale AAAA records too.
func (r *Registry) checkZone(zone string) error {
	var main models.Server
	if r.db.Where("name = ?", "main").First(&main).Error != nil || main.PublicIP == "" {
		return errors.New("сначала укажи публичный адрес Main")
	}
	ctx, cancel := context.WithTimeout(r.tlsContext, 6*time.Second)
	defer cancel()
	expected, err := net.DefaultResolver.LookupNetIP(ctx, "ip", main.PublicIP)
	if err != nil {
		return errors.New("не удалось определить IP Main")
	}
	var id [9]byte
	rand.Read(id[:])
	targets, err := net.DefaultResolver.LookupNetIP(ctx, "ip", fmt.Sprintf("n-%x.%s.", id, zone))
	if err != nil || len(targets) == 0 {
		return errors.New("не найдена DNS-запись *." + zone)
	}
	for _, ip := range targets {
		if !slices.Contains(expected, ip) {
			return errors.New("проверь A и AAAA для *." + zone + " — все адреса должны вести на Main")
		}
	}
	return nil
}

func (r *Registry) EnableTLS(zone string) error {
	zone = strings.ToLower(strings.TrimSpace(zone))
	if !hysteria.ValidDomain(zone) || len(zone) > 231 {
		return errors.New("укажи отдельный поддомен без * и порта")
	}
	if r.tlsContext == nil {
		return errors.New("служба ACME недоступна")
	}
	if err := r.checkZone(zone); err != nil {
		return err
	}
	if err := r.Challenges.Start(r.tlsContext); err != nil {
		return err
	}
	if zone == r.Zone() {
		return nil
	}
	if err := r.db.Create(&models.Setting{Key: nodeZone, Value: zone}).Error; err != nil {
		return errors.New("не удалось сохранить зону или она уже настроена")
	}
	return nil
}

func (r *Registry) NodeDomain(s models.Server) string {
	if s.Role != models.RoleNode1 || s.NodeKeyHash == "" {
		return ""
	}
	zone := r.Zone()
	if zone == "" {
		return ""
	}
	// Bind the name to the enrollment, independent of display name and IP.
	id := sha256.Sum256([]byte(fmt.Sprintf("node-tls/%d/%s", s.ID, s.NodeKeyHash)))
	return fmt.Sprintf("n-%x.%s", id[:9], zone)
}

func (r *Registry) Authorize(key string, c Challenge) error {
	var s models.Server
	if key == "" || r.db.Where("name = ? AND node_key_hash = ?", c.Name, key).First(&s).Error != nil || c.Domain == "" || c.Domain != r.NodeDomain(s) {
		return ErrNodeKey
	}
	return r.Challenges.Publish(c.Domain, c.Value)
}

func (r *Registry) TLSStatus(s models.Server) hysteria.ACMEStatus {
	domain := r.NodeDomain(s)
	status := hysteria.ACMEStatus{Domain: domain, State: "idle", CertSource: "selfSigned"}
	if s.NodeKeyHash == "" {
		status.Error = "Для автоматического выпуска привяжи узел с индивидуальным ключом."
		return status
	}
	if domain == "" {
		return status
	}
	status.State = "issuing"
	if s.NodeTLSStatus == "" {
		status.Error = "Ожидаем данные от узла. Если он не отвечает, обнови панель на узле."
		return status
	}
	var saved hysteria.ACMEStatus
	if json.Unmarshal([]byte(s.NodeTLSStatus), &saved) == nil && saved.Domain == domain {
		if saved.State == "active" && (saved.CertExpiry == nil || !saved.CertExpiry.After(time.Now())) {
			saved.State = "error"
			saved.Error = "Срок действия сертификата истёк"
		}
		return saved
	}
	return status
}

func (r *Registry) recordTLS(s models.Server, req HeartbeatRequest, updates map[string]any) {
	st := req.TLS
	if st == nil || st.Domain == "" || st.Domain != r.NodeDomain(s) {
		return
	}
	if len(st.Error) > 512 || len(st.CertIssuer) > 256 {
		return
	}
	if st.State == "active" {
		if !req.Running || req.CertSHA256 == "" || !st.ManagedTLS || st.CertSource != "panel" || st.CertExpiry == nil || !st.CertExpiry.After(time.Now()) {
			return
		}
		updates["node_tls_name"] = st.Domain
	}

	b, err := json.Marshal(st)
	if err == nil && string(b) != s.NodeTLSStatus {
		updates["node_tls_status"] = string(b)
	}
}

func (a *NodeAgent) ensureTLS(domain string) {
	if domain == "" || a.cfg.Role != models.RoleNode1 || time.Now().Before(a.nextTLS) {
		return
	}
	st := a.mgr.ACMEStatus()
	if st.State == "active" || st.State == "issuing" {
		return
	}
	a.nextTLS = time.Now().Add(time.Hour)
	a.tlsError = ""
	if !strings.HasPrefix(a.cfg.Main.URL, "https://") {
		a.tlsError = "Для выпуска требуется HTTPS на Main"
		return
	}
	err := a.mgr.StartNodeACME(domain, func(ctx context.Context, value string) error {
		_, err := a.post(ctx, "/api/node/acme", Challenge{Name: nodeName(a.cfg), Domain: domain, Value: value})
		return err
	})
	if err != nil {
		a.tlsError = err.Error()
	}
}

func (a *NodeAgent) tlsReport() *hysteria.ACMEStatus {
	if a.tlsDomain == "" {
		return nil
	}
	st := a.mgr.ACMEStatus()
	if a.tlsError != "" {
		st.Domain = a.tlsDomain
		st.State = "error"
		st.Error = a.tlsError
	}
	if st.State == "active" {
		if !st.ManagedTLS || a.lastCertSHA256 == "" || a.lastCertSHA256 != a.mgr.CertSHA256() {
			return nil
		}
		if st.Error != "" {
			st.Error = "Не удалось продлить сертификат. Проверь DNS и TCP 80 на Main."
		}
		if a.mgr.VerifyTLSIdentity(st.Domain) != nil {
			st.State = "error"
			st.Error = "Сертификат не прошёл проверку имени или срока действия"
		}
	}
	if st.State == "error" && !st.ManagedTLS && a.tlsError == "" {
		st.Error = "Проверка не прошла. Проверь DNS и TCP 80 на Main. Повтор в течение часа."
	}
	return &st
}
