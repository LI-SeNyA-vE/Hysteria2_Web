package cluster

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"testing"
)

func TestCertificateDNS(t *testing.T) {
	main := netip.MustParseAddr("192.0.2.1")
	stale := netip.MustParseAddr("2001:db8::1")
	for _, test := range []struct {
		name        string
		wildcard    bool
		answers     []netip.Addr
		failure     error
		ok, wantErr bool
	}{
		{"main", false, []netip.Addr{main}, nil, true, false},
		{"wildcard", true, []netip.Addr{main}, nil, true, false},
		{"stale AAAA", true, []netip.Addr{main, stale}, nil, false, false},
		{"wrong IP", false, []netip.Addr{stale}, nil, false, false},
		{"missing", true, nil, &net.DNSError{IsNotFound: true}, false, false},
		{"timeout", true, nil, context.DeadlineExceeded, false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			lookup := func(_ context.Context, network, host string) ([]netip.Addr, error) {
				if network != "ip" {
					t.Fatal(network)
				}
				if test.wildcard {
					if !strings.HasPrefix(host, "n-") || !strings.HasSuffix(host, ".vpn.example.org.") {
						t.Fatal(host)
					}
				} else if host != "vpn.example.org." {
					t.Fatal(host)
				}
				return test.answers, test.failure
			}
			result, err := inspectDNS(t.Context(), main.String(), "vpn.example.org", test.wildcard, lookup, nil)
			if (err != nil) != test.wantErr || result.OK != test.ok || len(result.Actual) != len(test.answers) || len(result.Expected) != 1 || result.Expected[0] != main {
				t.Fatalf("%+v %v", result, err)
			}
		})
	}
}

func TestDNSInstructionsAndIndependentMainAddress(t *testing.T) {
	interfaces := func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("192.0.2.7"), Mask: net.CIDRMask(24, 32)}, &net.IPNet{IP: net.ParseIP("10.0.0.1"), Mask: net.CIDRMask(8, 32)}}, nil
	}
	info, err := inspectDNS(t.Context(), "main.example.org", "", false, nil, interfaces)
	if err != nil || info.OK || len(info.Expected) != 1 || info.Expected[0].String() != "192.0.2.7" {
		t.Fatalf("%+v %v", info, err)
	}
	wrong := func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("192.0.2.8")}, nil
	}
	check, err := inspectDNS(t.Context(), "main.example.org", "main.example.org", false, wrong, interfaces)
	if err != nil || check.OK {
		t.Fatal("hostname was compared to itself")
	}
	if _, err := inspectDNS(t.Context(), "192.0.2.7", "*.example.org", true, nil, nil); err == nil {
		t.Fatal("invalid domain accepted")
	}
}
