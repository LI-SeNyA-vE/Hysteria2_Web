package main

import (
	"bufio"
	"bytes"
	"net"
	"strconv"
	"strings"
	"testing"

	"hysteria2-web/internal/config"
	"hysteria2-web/internal/models"
)

func TestChoosePorts(t *testing.T) {
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcp.Close()
	udp, err := net.ListenPacket("udp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	c := &config.Config{HTTPAddr: tcp.Addr().String(), Role: models.RoleMainNode1, PublicIP: "vpn.example.com"}
	c.Hy2.Port = udp.LocalAddr().(*net.UDPAddr).Port
	busy := tcp.Addr().(*net.TCPAddr).Port
	c.Hy2.StatsPort = busy
	c.Hy2.SocksPort = busy
	c.PublicURL = "https://vpn.example.com:" + strconv.Itoa(busy)
	var out bytes.Buffer
	if err := choosePorts(c, nil, &out); err == nil || !strings.Contains(err.Error(), "PANEL_HTTP_ADDR") {
		t.Fatalf("expected noninteractive refusal, got %v", err)
	}
	input := bufio.NewScanner(strings.NewReader("65536\n\n\n\n\n\n"))
	if err := choosePorts(c, input, &out); err != nil {
		t.Fatal(err, out.String())
	}
	if c.Hy2.Port == udp.LocalAddr().(*net.UDPAddr).Port || c.HTTPAddr == tcp.Addr().String() {
		t.Fatal("busy port selected")
	}
	if !strings.HasPrefix(c.HTTPAddr, "127.0.0.1:") {
		t.Fatal("changed admin interface")
	}
	seen := map[int]bool{busy: true}
	_, httpPort, _ := net.SplitHostPort(c.HTTPAddr)
	for _, raw := range []string{httpPort, strconv.Itoa(c.Hy2.StatsPort), strconv.Itoa(c.Hy2.SocksPort), strings.TrimPrefix(c.SubscriptionHTTPSAddr(), ":")} {
		n, err := strconv.Atoi(raw)
		if err != nil || seen[n] {
			t.Fatalf("conflicting port %q", raw)
		}
		seen[n] = true
	}
}

func TestMainDoesNotReserveVPNPorts(t *testing.T) {
	c := &config.Config{Role: models.RoleMain, HTTPAddr: "127.0.0.1:19991"}
	var out bytes.Buffer
	if err := choosePorts(c, bufio.NewScanner(strings.NewReader("\n")), &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "Hysteria") {
		t.Fatal("unexpected VPN check")
	}
}
