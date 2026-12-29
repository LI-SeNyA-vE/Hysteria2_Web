package appproxy

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type fakeFW struct {
	ufw, zone, ports, rules string
	writes                  []string
	fail                    bool
}

func (x *fakeFW) run(cmd string, args ...string) (string, error) {
	line := cmd + " " + strings.Join(args, " ")
	switch line {
	case "ufw status":
		return x.ufw, nil
	case "firewall-cmd --state":
		if x.zone == "" {
			return "", exec.ErrNotFound
		}
		return "running", nil
	case "firewall-cmd --get-active-zones":
		return x.zone, nil
	case "firewall-cmd --zone=public --list-rich-rules":
		return x.rules, nil
	case "firewall-cmd --zone=public --list-ports":
		return x.ports, nil
	}
	x.writes = append(x.writes, line)
	if x.fail {
		return "", errors.New("denied")
	}
	switch {
	case strings.HasPrefix(line, "ufw allow "):
		x.ufw += fmt.Sprintf("\n%s ALLOW Anywhere # %s\n%s (v6) ALLOW Anywhere (v6) # %s", args[1], args[3], args[1], args[3])
	case strings.HasPrefix(line, "ufw --force delete allow "):
		var keep []string
		for _, line := range strings.Split(x.ufw, "\n") {
			if !strings.HasSuffix(line, "# "+args[5]) {
				keep = append(keep, line)
			}
		}
		x.ufw = strings.Join(keep, "\n")
	case strings.HasPrefix(line, "firewall-cmd --zone=public --add-rich-rule="):
		x.rules = strings.TrimPrefix(args[1], "--add-rich-rule=")
	case strings.HasPrefix(line, "firewall-cmd --zone=public --remove-rich-rule="):
		if x.rules != strings.TrimPrefix(args[1], "--remove-rich-rule=") {
			return "", errors.New("wrong rule")
		}
		x.rules = ""
	default:
		return "", fmt.Errorf("unexpected command %s", line)
	}
	return "", nil
}
func TestProxyFirewallLifecycle(t *testing.T) {
	for _, backend := range []string{"ufw", "firewalld"} {
		t.Run(backend, func(t *testing.T) {
			x := fakeFW{}
			if backend == "ufw" {
				x.ufw = "Status: active"
			} else {
				x.zone = "public\n  interfaces: eth0"
			}
			path := filepath.Join(t.TempDir(), "state")
			sync := func(port int) {
				t.Helper()
				f := firewall{run: x.run, path: path}
				want := map[int]bool{}
				if port != 0 {
					want[port] = true
				}
				result, err := f.reconcile(want)
				if err != nil || port != 0 && result[port] != backend {
					t.Fatalf("%v %v", err, result)
				}
			}
			sync(8443)
			sync(8443)
			sync(8444)
			sync(0)
			sync(0)
			if len(x.writes) != 4 || !strings.Contains(x.writes[1], "8443") || !strings.Contains(x.writes[3], "8444") {
				t.Fatal(x.writes)
			}
		})
	}
}
func TestDoNotChangeForeignRules(t *testing.T) {
	for _, x := range []fakeFW{
		{ufw: "Status: inactive"}, {ufw: "Status: active", zone: "public"},
		{ufw: "Status: active\n8443/tcp ALLOW 192.0.2.1"},
		{ufw: "Status: active\n8443/tcp ALLOW Anywhere # admin"},
		{ufw: "Status: active\n8443 DENY Anywhere"},
		{ufw: "Status: active\n8000:9000/tcp REJECT Anywhere"},
		{zone: "public\ninternal"}, {zone: "public", ports: "8443/tcp"},
		{zone: "public", rules: "rule port port=\"8443\" protocol=\"tcp\" reject"},
	} {
		f := firewall{run: x.run, path: filepath.Join(t.TempDir(), "state")}
		if _, err := f.reconcile(map[int]bool{8443: true}); err != nil {
			t.Fatal(err)
		}
		if _, err := f.reconcile(nil); err != nil || len(x.writes) > 0 {
			t.Fatal(x, err)
		}
	}
}
func TestFirewallOwnershipAndRetry(t *testing.T) {
	x := fakeFW{ufw: "Status: active", fail: true}
	f := firewall{run: x.run, path: filepath.Join(t.TempDir(), "state")}
	want := map[int]bool{1080: true}
	if _, err := f.reconcile(want); err == nil {
		t.Fatal("ignored failing firewall")
	}
	x.fail = false
	if _, err := f.reconcile(want); err != nil {
		t.Fatal(err)
	}
	x.ufw = "Status: active\n1080/tcp ALLOW Anywhere # manually-replaced"
	if _, err := f.reconcile(nil); err != nil || len(x.writes) != 2 {
		t.Fatal("removed foreign rule", x.writes)
	}
	if err := os.WriteFile(f.path, []byte("oops"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.reconcile(want); err == nil || len(x.writes) != 2 {
		t.Fatal("ignored damaged ownership file")
	}
}

func TestUFWRespectsLaterSourceRestriction(t *testing.T) {
	x := fakeFW{ufw: "Status: active"}
	f := firewall{run: x.run, path: filepath.Join(t.TempDir(), "state")}
	want := map[int]bool{8443: true}
	if _, err := f.reconcile(want); err != nil {
		t.Fatal(err)
	}
	x.ufw += "\n8443/tcp ALLOW 192.0.2.17"
	for range 2 {
		states, err := f.reconcile(want)
		if err != nil || states[8443] != "existing" || x.ufw != "Status: active\n8443/tcp ALLOW 192.0.2.17" {
			t.Fatal(x, states, err)
		}
	}
	if len(x.writes) != 2 {
		t.Fatal(x.writes)
	}
}
