package appproxy

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/proxy"
)

var denied = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("168.63.129.16/32"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("2001::/32"),
}

func public(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" || ip.Is6() && ip.As16()[0]&0xe0 != 0x20 {
		return false
	}
	for _, prefix := range denied {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

// Resolve once, reject private, local and metadata destinations, then dial
// the checked numeric address. Never pass the hostname to a second resolver.
func (t *task) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	conn, err := dialPublic(ctx, network, addr, t.connect)
	if err != nil {
		return nil, err
	}
	return meter{conn, t}, nil
}

// Service probes use the same destination checks and route as users without
// charging the network check to one of the accounts sharing that route.
func dialPublic(ctx context.Context, network, addr string, connect func(context.Context, string, string) (net.Conn, error)) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 || p == 25 || host == "" {
		return nil, net.ErrClosed
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	local, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		if !public(ip) {
			return nil, net.ErrClosed
		}
		for _, a := range local {
			if prefix, e := netip.ParsePrefix(a.String()); e == nil && prefix.Addr().Unmap() == ip.Unmap() {
				return nil, net.ErrClosed
			}
		}
	}
	for _, ip := range ips {
		conn, err := connect(ctx, "tcp", net.JoinHostPort(ip.String(), strconv.Itoa(p)))
		if err == nil {
			return conn, nil
		}
	}
	return nil, errors.New("no public destination")
}

func (t *task) connect(ctx context.Context, network, addr string) (net.Conn, error) {
	path, ok := t.probePath()
	if !ok {
		return nil, net.ErrClosed
	}
	return path.connect(ctx, network, addr)
}

func (path probePath) connect(ctx context.Context, network, addr string) (net.Conn, error) {
	if path.exit == 0 {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	if path.endpoint == "" {
		return nil, net.ErrClosed
	}
	d, err := proxy.SOCKS5("tcp", path.endpoint, nil, proxy.Direct)
	if err != nil {
		return nil, err
	}
	return d.(proxy.ContextDialer).DialContext(ctx, "tcp", addr)
}

func serveAccounts(c net.Conn, accounts []*task) {
	_ = c.SetDeadline(time.Now().Add(12 * time.Second))
	if accounts[0].cfg.Kind == "mtproto" {
		dispatchTelegram(c, accounts)
		return
	}
	if accounts[0].cfg.Kind == "socks5" {
		socks(c, accounts)
		return
	}
	limit := &io.LimitedReader{R: c, N: 32 << 10}
	reader := bufio.NewReader(limit)
	req, err := http.ReadRequest(reader)
	if err != nil {
		return
	}
	var t *task
	for _, a := range accounts {
		expected := "Basic " + base64.StdEncoding.EncodeToString([]byte(a.cfg.Login+":"+a.cfg.Secret))
		if subtle.ConstantTimeCompare([]byte(req.Header.Get("Proxy-Authorization")), []byte(expected)) == 1 {
			t = a
		}
	}
	if t == nil || t.ctx.Err() != nil {
		io.WriteString(c, "HTTP/1.1 407 Proxy Authentication Required\r\nProxy-Authenticate: Basic realm=\"Proxy\"\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		return
	}
	defer context.AfterFunc(t.ctx, func() { c.Close() })()
	limit.N = 1 << 62
	_ = c.SetDeadline(time.Now().Add(15 * time.Minute))
	if req.Method == "CONNECT" {
		up, err := t.dial(t.ctx, "tcp", req.Host)
		if err != nil {
			io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\nConnection: close\r\n\r\n")
			return
		}
		io.WriteString(c, "HTTP/1.1 200 Connection Established\r\n\r\n")
		relay(c, reader, up)
		return
	}
	if req.URL.Scheme != "http" || req.URL.Host == "" || req.URL.User != nil {
		return
	}
	req.RequestURI = ""
	req.Host = req.URL.Host
	req.Close = true
	req.Trailer = nil
	for _, key := range []string{"Proxy-Authorization", "Proxy-Connection", "Connection", "Upgrade", "Keep-Alive", "TE", "Trailer"} {
		req.Header.Del(key)
	}
	transport := http.Transport{DialContext: t.dial, DisableKeepAlives: true, DisableCompression: true, ResponseHeaderTimeout: 30 * time.Second}
	ctx, cancel := context.WithTimeout(t.ctx, 15*time.Minute)
	defer cancel()
	resp, err := transport.RoundTrip(req.WithContext(ctx))
	if err != nil {
		io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\nConnection: close\r\n\r\n")
		return
	}
	defer resp.Body.Close()
	resp.Close = true
	resp.Header.Del("Proxy-Authenticate")
	_ = resp.Write(c)
}

func socks(c net.Conn, accounts []*task) {
	take := func(n int) []byte {
		b := make([]byte, n)
		if _, err := io.ReadFull(c, b); err != nil {
			return nil
		}
		return b
	}
	field := func() string {
		size := take(1)
		if size == nil {
			return ""
		}
		return string(take(int(size[0])))
	}
	hello := take(2)
	if hello == nil || hello[0] != 5 {
		return
	}
	if !strings.ContainsRune(string(take(int(hello[1]))), 2) {
		c.Write([]byte{5, 255})
		return
	}
	c.Write([]byte{5, 2})
	v := take(1)
	if v == nil || v[0] != 1 {
		return
	}
	login, password := field(), field()
	var t *task
	for _, a := range accounts {
		if subtle.ConstantTimeCompare([]byte(password), []byte(a.cfg.Secret)) == 1 && login == a.cfg.Login {
			t = a
		}
	}
	if t == nil || t.ctx.Err() != nil {
		c.Write([]byte{1, 1})
		return
	}
	defer context.AfterFunc(t.ctx, func() { c.Close() })()
	c.Write([]byte{1, 0})
	h := take(4)
	reply := func(code byte) { c.Write([]byte{5, code, 0, 1, 0, 0, 0, 0, 0, 0}) }
	if h == nil || h[0] != 5 || h[1] != 1 || h[2] != 0 {
		reply(7)
		return
	}
	var host string
	switch h[3] {
	case 1:
		host = net.IP(take(4)).String()
	case 4:
		host = net.IP(take(16)).String()
	case 3:
		host = field()
	default:
		reply(8)
		return
	}
	port := take(2)
	if port == nil {
		return
	}
	up, err := t.dial(t.ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(port)))))
	if err != nil {
		reply(2)
		return
	}
	reply(0)
	_ = c.SetDeadline(time.Now().Add(15 * time.Minute))
	relay(c, c, up)
}

// Keep active tunnels alive. Refresh both directions on traffic.
type tunnelWriter struct {
	io.Writer
	client, upstream net.Conn
}

func (w tunnelWriter) Write(b []byte) (int, error) {
	deadline := time.Now().Add(15 * time.Minute)
	w.client.SetDeadline(deadline)
	w.upstream.SetDeadline(deadline)
	return w.Writer.Write(b)
}

func relay(client net.Conn, reader io.Reader, up net.Conn) {
	defer up.Close()
	defer client.Close()
	up.SetDeadline(time.Now().Add(15 * time.Minute))
	go func() {
		_, err := io.Copy(tunnelWriter{up, client, up}, reader)
		if closer, ok := up.(interface{ CloseWrite() error }); ok && err == nil {
			closer.CloseWrite()
		} else {
			up.Close()
		}
	}()
	io.Copy(tunnelWriter{client, client, up}, up)
}
