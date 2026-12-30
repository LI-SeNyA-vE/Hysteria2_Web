package hysteria

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestReadExitTraffic(t *testing.T) {
	m := trafficManager()
	m.currentCascade = nil // an exit has no outbound cascade
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	body := `{"relay":{"tx":100,"rx":200}}`
	status := http.StatusOK
	calls := 0
	swap := false
	http.DefaultTransport = trafficTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != "GET" || req.URL.String() != "http://127.0.0.1:9999/traffic" || req.Header.Get("Authorization") != "demo" {
			t.Fatal("expected a single non-destructive local stats request")
		}
		if deadline, ok := req.Context().Deadline(); !ok || time.Until(deadline) > 500*time.Millisecond {
			t.Fatal("missing short timeout")
		}
		if swap {
			m.srv.child.Store(&os.Process{Pid: 7})
			swap = false
		}
		header := http.Header{"Location": []string{"http://127.0.0.1:9999/other"}}
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	const unknown = -1
	read := func(seconds, want int) {
		t.Helper()
		last := time.Now().Add(-time.Duration(seconds)*time.Second - 375*time.Millisecond)
		m.exitTraffic.at = last
		before := calls
		got := m.ReadExitTraffic("demo")
		if calls != before+1 {
			t.Fatalf("expected one GET, got %d", calls-before)
		}
		if want == unknown {
			if got != nil {
				t.Fatalf("expected missing exit sample, got %+v", got)
			}
			return
		}
		if got == nil || got.Bytes != int64(want) || got.CheckedAt.IsZero() {
			t.Fatalf("expected %d bytes, got %+v", want, got)
		}
		if ms := m.exitTraffic.at.Sub(last).Milliseconds(); got.IntervalMS != ms {
			t.Fatalf("expected %d ms in exit sample, got %d", ms, got.IntervalMS)
		}
		data, err := json.Marshal(got)
		if err != nil || strings.Contains(string(data), "relay") || !strings.Contains(string(data), `"intervalMs"`) {
			t.Fatal("unexpected data in exit sample")
		}
	}
	read(10, unknown)
	body = `{"relay":{"tx":110,"rx":215}}`
	read(7, 25)
	read(13, 0)
	body = `{"relay":{"tx":99,"rx":300}}` // aggregate grows despite TX reset
	read(10, unknown)
	read(20, unknown)
	read(2, unknown)
	read(10, 0)
	swap = true
	read(10, unknown)
	read(10, unknown)
	read(10, 0)
	for _, bad := range []string{"null", "invalid", `{"relay":null}`, `{"relay":{"tx":2}}`, `{"relay":{"tx":-1,"rx":1}}`} {
		body = bad
		read(10, unknown)
		body = "{}"
		read(10, unknown)
		read(10, 0)
	}
	body = `{"relay":{"tx":9223372036854775807,"rx":1}}`
	read(10, unknown)
	status = http.StatusFound
	read(10, unknown)
	status = http.StatusOK
	body = "{}"
	read(10, unknown)
	read(10, 0)

	before := calls
	if m.ReadExitTraffic("") != nil {
		t.Fatal("sample despite missing secret")
	}
	m.statsAddr = "192.0.2.1:9999"
	if m.ReadExitTraffic("demo") != nil {
		t.Fatal("sample from nonlocal address")
	}
	m.statsAddr = "127.0.0.1:9999"
	m.srv.child.Store(nil)
	if m.ReadExitTraffic("demo") != nil || calls != before {
		t.Fatal("unexpected stats request")
	}
}
