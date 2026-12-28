package api

import (
	"net"
	"net/http"
	"sync"
	"time"
)

func publicHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com; img-src 'self' data: blob:; frame-ancestors 'none'; base-uri 'none'; object-src 'none'")
		next.ServeHTTP(w, r)
	})
}

// Count requests before bcrypt. The global cap also bounds the per-IP map.
func limitLogin(next http.HandlerFunc) http.HandlerFunc {
	var mu sync.Mutex
	var reset time.Time
	var total int
	counts := make(map[string]int)
	return func(w http.ResponseWriter, r *http.Request) {
		ip, _, _ := net.SplitHostPort(r.RemoteAddr)
		mu.Lock()
		now := time.Now()
		if !now.Before(reset) {
			clear(counts)
			total = 0
			reset = now.Add(time.Minute)
		}
		if counts[ip] >= 6 || total >= 60 {
			mu.Unlock()
			w.Header().Set("Retry-After", "60")
			writeErr(w, http.StatusTooManyRequests, "Слишком много попыток входа. Повторите через минуту.")
			return
		}
		total++
		counts[ip]++
		mu.Unlock()
		next(w, r)
	}
}
