package main

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"hysteria2-web/internal/config"
	"hysteria2-web/internal/models"
)

func TestFirewallPorts(t *testing.T) {
	for _, tc := range []struct {
		role             string
		http01, disabled bool
		want             string
	}{
		{models.RoleNode1, true, false, "8443/udp"},
		{models.RoleNode2, true, false, "8443/udp"},
		{models.RoleMain, true, false, ""},
		{models.RoleMainNode1, true, false, "8443/udp 9443/tcp 80/tcp"},
		{models.RoleMainNode1, false, true, "8443/udp"},
	} {
		c := config.Config{Role: tc.role, HTTPAddr: "127.0.0.1:8080", PublicURL: "https://vpn.example:9443", DisableSubscriptionHTTPS: tc.disabled}
		c.Hy2.Port = 8443
		c.Hy2.StatsPort = 9999
		c.Hy2.SocksPort = 1080
		if got := strings.Join(firewallPorts(&c, tc.http01), " "); got != tc.want {
			t.Errorf("%+v: %s", tc, got)
		}
	}
}

func TestFirewallRules(t *testing.T) {
	for _, tc := range []struct {
		name, ufw, state, zones, want string
		fail                          bool
	}{
		{"off", "Status: inactive", "", "", "", false},
		{"ufw", "Status: active\n1444/udp ALLOW Anywhere", "", "", "ufw allow 443/udp", false},
		{"restricted", "Status: active\n443/udp ALLOW 192.0.2.1", "", "", "", false},
		{"both", "Status: active", "running", "", "", true},
		{"zones", "", "running", "public\n  interfaces: eth0\ninternal\n  interfaces: eth1", "", true},
		{"firewalld", "", "running", "public\n  interfaces: eth0", "firewall-cmd --zone=public --add-port=443/udp|firewall-cmd --permanent --zone=public --add-port=443/udp", false},
		{"error", "Status: active", "", "", "ufw allow 443/udp", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var changes []string
			run := func(name string, args ...string) (string, error) {
				cmd := name + " " + strings.Join(args, " ")
				switch cmd {
				case "ufw status":
					if tc.ufw == "" {
						return "", exec.ErrNotFound
					}
					return tc.ufw, nil
				case "firewall-cmd --state":
					if tc.state == "" {
						return "", exec.ErrNotFound
					}
					return tc.state, nil
				case "firewall-cmd --get-active-zones":
					return tc.zones, nil
				}
				if strings.HasSuffix(cmd, "--list-rich-rules") {
					return "", nil
				}
				if strings.HasSuffix(cmd, "--list-ports") {
					return "1444/udp", nil
				}
				changes = append(changes, cmd)
				if tc.name == "error" {
					return "", errors.New("denied")
				}
				return "", nil
			}
			err := allowPorts([]string{"443/udp"}, run)
			if (err != nil) != tc.fail || strings.Join(changes, "|") != tc.want {
				t.Fatalf("changes=%v err=%v", changes, err)
			}
		})
	}
}
