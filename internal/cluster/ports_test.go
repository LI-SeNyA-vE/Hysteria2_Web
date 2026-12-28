package cluster

import (
	"context"
	"testing"
	"time"
)

func TestPortProbeCorrelation(t *testing.T) {
	r := NewRegistry(nil)
	request := HeartbeatRequest{Name: "remote", SupportsPortCheck: true}
	r.portProbe(request)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- r.CheckNodePort(ctx, "remote", 8443) }()
	var probe *PortProbe
	for probe == nil {
		if ctx.Err() != nil {
			t.Fatal("missing probe")
		}
		probe = r.portProbe(request)
		time.Sleep(time.Millisecond)
	}
	request.PortResult = &PortProbe{ID: probe.ID + 1, Port: 8443}
	if r.portProbe(request) == nil {
		t.Fatal("accepted stale response")
	}
	request.PortResult = &PortProbe{ID: probe.ID, Port: 8443, Error: "busy"}
	r.portProbe(request)
	if err := <-result; err == nil || err.Error() != "busy" {
		t.Fatalf("unexpected result %v", err)
	}
	if r.portProbe(request) != nil {
		t.Fatal("pending probe left behind")
	}
}
