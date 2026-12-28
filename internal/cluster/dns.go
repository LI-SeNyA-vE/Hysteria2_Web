package cluster

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"hysteria2-web/internal/hysteria"
	"hysteria2-web/internal/models"
)

type DNSResult struct {
	Expected []netip.Addr `json:"expected"`
	Actual   []netip.Addr `json:"actual"`
	OK       bool         `json:"ok"`
	Message  string       `json:"message"`
}

type lookupIP func(context.Context, string, string) ([]netip.Addr, error)

func (r *Registry) CertificateDNS(ctx context.Context, domain string, wildcard bool) (DNSResult, error) {
	var main models.Server
	if r.db.Where("name = ?", "main").First(&main).Error != nil || main.PublicIP == "" {
		return DNSResult{}, errors.New("Сначала укажи публичный адрес Main.")
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	return inspectDNS(ctx, main.PublicIP, domain, wildcard, net.DefaultResolver.LookupNetIP, net.InterfaceAddrs)
}

func publicAddresses(ips []netip.Addr) []netip.Addr {
	out := []netip.Addr{}
	for _, ip := range ips {
		ip = ip.Unmap()
		if ip.IsGlobalUnicast() && !ip.IsPrivate() && !slices.Contains(out, ip) {
			out = append(out, ip)
		}
	}
	slices.SortFunc(out, netip.Addr.Compare)
	return out
}

// Empty domain returns instructions only. For a wildcard, query a fresh
// hostname, just as a newly enrolled node would use.
func inspectDNS(ctx context.Context, main, domain string, wildcard bool, lookup lookupIP, interfaces func() ([]net.Addr, error)) (DNSResult, error) {
	result := DNSResult{Expected: []netip.Addr{}, Actual: []netip.Addr{}}
	if domain != "" && (!hysteria.ValidDomain(domain) || (wildcard && len(domain) > 231)) {
		return result, errors.New("Укажи доменное имя без схемы, порта и звёздочки.")
	}
	main = strings.Trim(strings.ToLower(strings.TrimSpace(main)), "[]")
	if ip, err := netip.ParseAddr(main); err == nil {
		result.Expected = publicAddresses([]netip.Addr{ip})
	} else if wildcard {
		// Preserve the configured Main target even on hosts with multiple interfaces.
		ips, err := lookup(ctx, "ip", main)
		if err == nil {
			result.Expected = publicAddresses(ips)
		}
	} else {
		// Never use the DNS record being tested as its own proof.
		if addrs, err := interfaces(); err == nil {
			for _, a := range addrs {
				if p, err := netip.ParsePrefix(a.String()); err == nil {
					result.Expected = append(result.Expected, p.Addr())
				}
			}
			result.Expected = publicAddresses(result.Expected)
		}
		if len(result.Expected) == 0 && domain != "" && !strings.EqualFold(strings.TrimSuffix(main, "."), domain) {
			ips, err := lookup(ctx, "ip", main)
			if err == nil {
				result.Expected = publicAddresses(ips)
			}
		}
	}
	if len(result.Expected) == 0 {
		return result, errors.New("Не удалось определить публичный IP Main. Укажи IP сервера в настройках Main и домен в SNI.")
	}
	if domain == "" {
		return result, nil
	}
	query := domain + "."
	if wildcard {
		var id [9]byte
		rand.Read(id[:])
		query = fmt.Sprintf("n-%x.%s.", id, domain)
	}
	ips, err := lookup(ctx, "ip", query)
	if err != nil {
		var dnsErr *net.DNSError
		if !errors.As(err, &dnsErr) || !dnsErr.IsNotFound {
			return result, errors.New("DNS-сервер не ответил или вернул ошибку. Повтори проверку позже.")
		}
	}
	if len(ips) == 0 {
		result.Message = "Запись не найдена. Проверь имя и подожди обновления DNS."
		return result, nil
	}
	for _, ip := range ips {
		ip = ip.Unmap()
		if !slices.Contains(result.Actual, ip) {
			result.Actual = append(result.Actual, ip)
		}
	}
	for _, ip := range result.Actual {
		if !slices.Contains(result.Expected, ip) {
			result.Message = "Есть адреса, которые не принадлежат Main. Проверь записи A и AAAA."
			return result, nil
		}
	}
	result.OK = true
	result.Message = "DNS ведёт на Main."
	return result, nil
}
