package appproxy

import (
	"net"
	"testing"

	"github.com/9seconds/mtg/v2/mtglib"

	"hysteria2-web/internal/models"
)

func TestMTProtoSharedPortDirectAndCascade(t *testing.T) {
	for _, first := range []string{"cascade", "direct"} {
		t.Run(first+"-first", func(t *testing.T) {
			// Pre-bind on loopback. A second bind to this port is never needed.
			ln := loopbackListener(t)
			port := ln.Addr().(*net.TCPAddr).Port
			ready := true
			m := &Manager{ctx: t.Context(), tasks: map[uint]*task{}}
			m.route = func(route, exit uint) string {
				if ready && route == 2 && exit == 3 {
					return "127.0.0.1:1080"
				}
				return ""
			}
			e := &endpoint{Listener: ln, owner: m, kind: "mtproto", members: map[*task]bool{}}
			m.endpoints = map[int]*endpoint{port: e}
			defer m.Apply(nil)

			direct := models.AppProxy{ID: 1, ServerID: 1, RouteID: 1, Kind: e.kind, Port: port, Enabled: true, Secret: mtglib.GenerateSecret("example.org").Hex()}
			cascade := models.AppProxy{ID: 2, ServerID: 1, RouteID: 2, ExitID: 3, Kind: e.kind, Port: port, Enabled: true, Secret: mtglib.GenerateSecret("example.org").Hex()}
			apply := func(list ...models.AppProxy) {
				t.Helper()
				m.apply(list, func(a *task) error {
					if m.endpoints[port] != e {
						t.Fatal("lost the shared MTProto listener")
					}
					return m.start(a)
				})
				want := map[uint]string{}
				for _, p := range list {
					if p.Enabled {
						want[p.ID] = "running"
						if p.ExitID != 0 && !ready {
							want[p.ID] = "route"
						}
					}
				}
				if len(m.endpoints) != 1 || len(e.members) != len(want) {
					t.Fatalf("listeners=%d, members=%d, want 1 and %d", len(m.endpoints), len(e.members), len(want))
				}
				for _, r := range m.Reports() {
					if r.State != want[r.ID] || r.Port != port || r.Alternative != 0 {
						t.Fatalf("unexpected report %+v, want %q on TCP %d", r, want[r.ID], port)
					}
					delete(want, r.ID)
				}
				if len(want) > 0 {
					t.Fatalf("missing reports %v", want)
				}
			}
			if first == "cascade" {
				apply(cascade)
			} else {
				apply(direct)
			}
			apply(direct, cascade)
			ready = false
			apply(direct, cascade)
			ready = true
			direct.Enabled = false
			apply(direct, cascade)
			direct.Enabled = true
			direct.State = "busy" // A previous report must not prevent joining.
			apply(direct, cascade)
			cascade.RouteID, cascade.ExitID = direct.RouteID, 0
			cascade.Revision++
			apply(direct, cascade)
		})
	}
}
