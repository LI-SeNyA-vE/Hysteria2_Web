package appproxy

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"golang.org/x/net/proxy"

	"hysteria2-web/internal/models"
)

func loopbackListener(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return ln
}

// Each fake exit identifies itself, then echoes payloads without dialing the target.
func socksTestExit(t *testing.T, id byte) string {
	ln := loopbackListener(t)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(5 * time.Second))
				var greeting [3]byte
				if _, err := io.ReadFull(c, greeting[:]); err != nil || greeting != [3]byte{5, 1, 0} {
					return
				}
				c.Write([]byte{5, 0})
				var request [10]byte
				if _, err := io.ReadFull(c, request[:]); err != nil || request != [10]byte{5, 1, 0, 1, 192, 0, 2, 1, 1, 187} {
					return
				}
				c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0, id})
				io.Copy(c, c)
			}()
		}
	}()
	return ln.Addr().String()
}

func TestSharedListenerRevocation(t *testing.T) {
	exits := map[[2]uint]string{
		{10, 1}: socksTestExit(t, 1),
		{11, 2}: socksTestExit(t, 2),
	}
	route := func(routeID, exitID uint) string { return exits[[2]uint{routeID, exitID}] }
	// Pre-bind on loopback only. Exercise start and Apply on non-Linux hosts too.
	ln := loopbackListener(t)
	port := ln.Addr().(*net.TCPAddr).Port
	m := &Manager{ctx: t.Context(), route: route, tasks: make(map[uint]*task)}
	e := &endpoint{Listener: ln, owner: m, kind: "socks5", members: make(map[*task]bool)}
	m.endpoints = map[int]*endpoint{port: e}
	defer m.Apply(nil)
	accounts := make([]models.AppProxy, 50)
	for i := range accounts {
		p := models.AppProxy{
			ID: uint(i + 1), Enabled: true, Port: port, Kind: e.kind,
			Login: fmt.Sprintf("user%d", i), Secret: fmt.Sprintf("pass%d", i),
			RouteID: 10 + uint(i%2), ExitID: 1 + uint(i%2),
		}
		accounts[i] = p
		ctx, cancel := context.WithCancel(m.ctx)
		a := &task{cfg: p, route: route, ctx: ctx, cancel: cancel}
		m.tasks[p.ID] = a
		if err := m.start(a); err != nil {
			t.Fatalf("start account %d: %v", p.ID, err)
		}
	}
	go e.run()

	dial := func(p models.AppProxy) (net.Conn, error) {
		auth := &proxy.Auth{User: p.Login, Password: p.Secret}
		d, err := proxy.SOCKS5("tcp", ln.Addr().String(), auth, proxy.Direct)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		return d.(proxy.ContextDialer).DialContext(ctx, "tcp", "192.0.2.1:443")
	}
	want := make(map[uint]int64)
	connect := func(p models.AppProxy) net.Conn {
		t.Helper()
		c, err := dial(p)
		if err != nil {
			t.Fatalf("account %d: %v", p.ID, err)
		}
		t.Cleanup(func() { c.Close() })
		c.SetDeadline(time.Now().Add(5 * time.Second))
		var id [1]byte
		if _, err := io.ReadFull(c, id[:]); err != nil || uint(id[0]) != p.ExitID {
			t.Fatalf("account %d: exit %d, want %d: %v", p.ID, id[0], p.ExitID, err)
		}
		want[p.ID]++
		return c
	}
	echo := func(c net.Conn, p models.AppProxy) {
		t.Helper()
		data := bytes.Repeat([]byte{byte(p.ID)}, int(p.ID))
		if _, err := c.Write(data); err != nil {
			t.Fatal(err)
		}
		reply := make([]byte, len(data))
		if _, err := io.ReadFull(c, reply); err != nil || !bytes.Equal(reply, data) {
			t.Fatalf("account %d: echo %x: %v", p.ID, reply, err)
		}
		want[p.ID] += int64(2 * len(data))
	}

	revoked, active := connect(accounts[0]), connect(accounts[1])
	mixed := accounts[0]
	mixed.Secret = accounts[1].Secret
	if c, err := dial(mixed); err == nil {
		c.Close()
		t.Fatal("login accepted with another account's password")
	}
	accounts[0].Enabled = false
	m.Apply(accounts)
	if _, err := revoked.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("revoked tunnel should close, got %v", err)
	}
	if c, err := dial(accounts[0]); err == nil {
		c.Close()
		t.Fatal("revoked account reconnected")
	}
	echo(active, accounts[1])
	for _, p := range accounts[1:] {
		c := connect(p)
		echo(c, p)
		c.Close()
	}
	reports := m.Reports()
	if len(reports) != len(accounts)-1 {
		t.Fatalf("got %d reports, want 49", len(reports))
	}
	for _, r := range reports {
		if r.ID == accounts[0].ID || r.Port != port || r.State != "running" || want[r.ID] == 0 || r.Used != want[r.ID] {
			t.Errorf("unexpected report %+v, want %d bytes on port %d", r, want[r.ID], port)
		}
		delete(want, r.ID)
	}
}
