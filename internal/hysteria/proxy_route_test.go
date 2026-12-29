package hysteria

import (
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
	"hysteria2-web/internal/hyconfig"
)

// Stand in for a Hysteria client using only its generated loopback listener.
func TestProxyRouteChild(t *testing.T) {
	if os.Getenv("HY2_SOCKS_TEST_CHILD") == "" {
		return
	}
	data, err := os.ReadFile(os.Args[len(os.Args)-1])
	if err != nil {
		t.Fatal(err)
	}
	var cfg clientYAML
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp4", cfg.Socks5.Listen)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	for {
		c, err := ln.Accept()
		if err != nil {
			t.Fatal(err)
		}
		_ = c.SetDeadline(time.Now().Add(time.Second))
		var greeting [3]byte
		if _, err := io.ReadFull(c, greeting[:]); err == nil && greeting == [3]byte{5, 1, 0} {
			// Include a marker so the test can identify the actual client on a reused port.
			_, _ = c.Write(append([]byte{5, 0}, cfg.Server...))
		}
		c.Close()
	}
}

func TestProxyRouteClients(t *testing.T) {
	m := New(t.TempDir(), 0, nil)
	t.Cleanup(m.ShutdownClients)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HY2_SOCKS_TEST_CHILD", exe)
	if err := os.MkdirAll(filepath.Dir(m.binaryPath()), 0700); err != nil {
		t.Fatal(err)
	}
	const script = "#!/bin/sh\nexec \"$HY2_SOCKS_TEST_CHILD\" -test.run=^TestProxyRouteChild$ -- \"$@\"\n"
	if err := os.WriteFile(m.binaryPath(), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	busy, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	m.socksAddr = busy.Addr().String()
	s := newClientSupervisor(m.binaryPath(), m.clientYAMLPath(), m.socksAddr, m.logBuf)
	if err := s.startProcess(exec.Command(m.binaryPath())); !errors.Is(err, syscall.EADDRINUSE) || s.socksState.Load() == socksReady {
		t.Fatal("occupied port treated as available", err)
	}
	busy.Close()

	a := &NodeCascadeClient{ExitID: 2, ServerAddr: "a.example:443"}
	b := &NodeCascadeClient{ExitID: 3, ServerAddr: "b.example:443"}
	cfg := NodeConfig{Cascade: a, Routes: []hyconfig.Route{{ID: 10, Client: a}, {ID: 11, Client: b}}}
	check := func(id uint, want *NodeCascadeClient, shared bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		addr := m.RouteSOCKS(id, want.ExitID)
		for addr == "" && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
			addr = m.RouteSOCKS(id, want.ExitID)
		}
		if addr == "" || (addr == m.socksAddr) != shared {
			t.Fatalf("route %d, shared=%t: got %q", id, shared, addr)
		}
		c, err := net.DialTimeout("tcp4", addr, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(time.Second))
		_, _ = c.Write([]byte{5, 1, 0})
		data, err := io.ReadAll(c)
		if err != nil || string(data) != "\x05\x00"+want.ServerAddr {
			t.Fatalf("route %d returned the wrong exit: %q, %v", id, data, err)
		}
	}
	if err := m.ApplyNodeConfig(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	check(10, a, true)
	check(11, b, false)
	if m.IsRunning() || m.RouteSOCKS(10, b.ExitID) != "" || m.RouteSOCKS(11, a.ExitID) != "" {
		t.Fatal("unexpected VPN server or route")
	}

	cfg.Cascade = &NodeCascadeClient{ExitID: 3, ServerAddr: "b.example:0"}
	if err := m.ApplyNodeConfig(t.Context(), cfg); err == nil {
		t.Fatal("invalid destination was accepted")
	}
	check(10, a, true)
	check(11, b, false)

	cfg.Cascade = b
	old := m.clientYAMLPath() + ".old"
	if err := os.Rename(m.clientYAMLPath(), old); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(m.clientYAMLPath(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := m.ApplyNodeConfig(t.Context(), cfg); err == nil {
		t.Fatal("expected YAML preparation failure")
	}
	check(10, a, true)
	check(11, b, false)
	if err := os.Remove(m.clientYAMLPath()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(old, m.clientYAMLPath()); err != nil {
		t.Fatal(err)
	}
	if err := m.ApplyNodeConfig(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	check(11, b, true)
	check(10, a, false)
	m.clientSrv.stop()
	if m.RouteSOCKS(11, b.ExitID) != "" {
		t.Fatal("stopped shared client still advertised")
	}
	check(10, a, false)
	m.ShutdownClients()
	if m.RouteSOCKS(10, a.ExitID) != "" {
		t.Fatal("stopped dedicated client still advertised")
	}
}
