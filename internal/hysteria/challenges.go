package hysteria

import (
	"context"
	"errors"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Challenges shares Main's HTTP-01 listener. Remote nodes can publish only
// one short-lived key authorization for their assigned hostname.
type Challenges struct {
	mu      sync.Mutex
	started bool
	local   http.Handler
	tokens  map[string]authorization
}
type authorization struct {
	value string
	until time.Time
}

func (c *Challenges) Start(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.started {
		return nil
	}
	ln, err := net.Listen("tcp", ":80")
	if err != nil {
		return errors.New("для проверки Let's Encrypt нужен свободный TCP 80 на Main")
	}
	srv := &http.Server{Handler: c, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second}
	c.started = true
	go func() { <-ctx.Done(); _ = srv.Close() }()
	go func() { _ = srv.Serve(ln) }()
	return nil
}

var keyAuth = regexp.MustCompile(`^[A-Za-z0-9_-]{22,128}\.[A-Za-z0-9_-]{43}$`)

func (c *Challenges) Publish(host, value string) error {
	if host == "" || !keyAuth.MatchString(value) {
		return errors.New("invalid HTTP-01 authorization")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.tokens == nil {
		c.tokens = make(map[string]authorization)
	}
	for k, v := range c.tokens {
		if time.Now().After(v.until) {
			delete(c.tokens, k)
		}
	}
	c.tokens[host] = authorization{value, time.Now().Add(10 * time.Minute)}
	return nil
}
func (c *Challenges) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host := strings.ToLower(r.Host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	c.mu.Lock()
	a, local := c.tokens[host], c.local
	c.mu.Unlock()
	token, _, _ := strings.Cut(a.value, ".")
	if r.Method == "GET" && time.Now().Before(a.until) && r.URL.Path == "/.well-known/acme-challenge/"+token {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(a.value))
		return
	}
	if local != nil {
		local.ServeHTTP(w, r)
		return
	}
	http.NotFound(w, r)
}
