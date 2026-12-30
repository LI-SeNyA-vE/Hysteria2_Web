package cluster

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestMainRTTMillis(t *testing.T) {
	now := time.Now()
	for us, want := range map[uint32]int{0: 0, 1: 1, 150: 1, 23000: 23, 33499: 33, 33500: 34} {
		s := rttSample{at: now.Add(-10 * time.Second), micros: us}
		if got := s.millis(now); got != want {
			t.Errorf("%d µs: got %d ms, want %d", us, got, want)
		}
	}
	for _, age := range []time.Duration{-time.Second, 20 * time.Second, time.Minute} {
		s := rttSample{at: now.Add(-age), micros: 12300}
		if got := s.millis(now); got != 0 {
			t.Errorf("unexpected RTT %d for age %s", got, age)
		}
	}
}

func TestMainRTTResetOnFailedPost(t *testing.T) {
	a := NodeAgent{mainRTT: rttSample{at: time.Now(), micros: 10500}}
	// Fail before any network I/O.
	if _, err := a.post(context.Background(), "/api/node/heartbeat", make(chan int)); err == nil {
		t.Fatal("expected invalid body error")
	}
	if a.mainRTT != (rttSample{}) {
		t.Fatal("RTT leaked across a failed POST")
	}
}

func TestMainRTTWireFormat(t *testing.T) {
	for _, ms := range []int{0, 42} {
		data, err := json.Marshal(HeartbeatRequest{MainRTTMillis: ms})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), `"traffic"`) ||
			(ms == 0 && strings.Contains(string(data), `"mainRttMs"`)) ||
			(ms != 0 && !strings.Contains(string(data), `"mainRttMs":42`)) {
			t.Fatal(string(data))
		}
	}
}
