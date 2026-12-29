package api

import (
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/publicsuffix"

	"hysteria2-web/internal/hysteria"
	"hysteria2-web/internal/models"
)

type domainSettings struct {
	MainID    uint                 `json:"mainId"`
	Domain    string               `json:"domain"`
	Main      *hysteria.ACMEStatus `json:"main,omitempty"`
	Zone      string               `json:"zone"`
	Suggested string               `json:"suggested"`
}

func suggestedZone(domain string) string {
	root, err := publicsuffix.EffectiveTLDPlusOne(domain)
	if err != nil || !hysteria.ValidDomain(domain) {
		return ""
	}
	zone := "vpn." + root
	if zone == domain {
		zone = "nodes." + root
	}
	return zone
}

func (s *Server) handleDomains(w http.ResponseWriter, r *http.Request) {
	var main models.Server
	if s.registry == nil || s.db.Where("name = ?", "main").First(&main).Error != nil {
		writeErr(w, 503, "Нет данных о Main")
		return
	}
	result := domainSettings{MainID: main.ID, Zone: s.registry.Zone()}
	if s.manager != nil && main.Role == models.RoleMainNode1 {
		st := s.manager.ACMEStatus()
		result.Main = &st
		if st.State == "active" || st.State == "issuing" {
			result.Domain = st.Domain
		}
	}
	origin, _ := url.Parse(s.subscriptionOrigin)
	host := ""
	if origin != nil {
		host = origin.Hostname()
	}
	for _, v := range []string{host, main.PublicIP, s.db.HysteriaConfig(main).SNI} {
		name := strings.TrimSuffix(strings.ToLower(v), ".")
		if result.Domain == "" && hysteria.ValidDomain(name) {
			result.Domain = name
		}
	}
	result.Suggested = suggestedZone(result.Domain)
	writeJSON(w, 200, result)
}

func zoneName(raw string) string {
	return strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(raw)), "*."), ".")
}

func (s *Server) handleZoneDNS(w http.ResponseWriter, r *http.Request) {
	if s.registry == nil {
		writeErr(w, 503, "Нет связи с Main")
		return
	}
	domain := zoneName(r.URL.Query().Get("domain"))
	check, err := s.registry.CertificateDNS(r.Context(), domain, true)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, check)
}

func (s *Server) handleEnableZone(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Domain string `json:"domain"`
	}
	if s.registry == nil || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&request) != nil {
		writeErr(w, 400, "Неверный запрос")
		return
	}
	if err := s.registry.EnableTLS(zoneName(request.Domain)); err != nil {
		writeErr(w, 409, err.Error())
		return
	}
	s.handleDomains(w, r)
}

// Keep an explicitly configured hostname. An IP-based URL needs the new
// certificate identity after the first successful issue.
func (s *Server) profileOrigin() string {
	if s.manager == nil {
		return s.subscriptionOrigin
	}
	origin, err := url.Parse(s.subscriptionOrigin)
	if err != nil || origin.Scheme != "https" || net.ParseIP(origin.Hostname()) == nil {
		return s.subscriptionOrigin
	}
	status := s.manager.ACMEStatus()
	if status.CertSource != "panel" || status.State != "active" {
		return s.subscriptionOrigin
	}
	port := origin.Port()
	origin.Host = status.Domain
	if port != "" {
		origin.Host = net.JoinHostPort(status.Domain, port)
	}
	return origin.String()
}
