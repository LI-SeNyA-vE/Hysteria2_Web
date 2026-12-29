package appproxy

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Only exact, locally recorded rules may be removed. Never infer ownership
// from the proxy table, which can disappear or be recreated independently.
type ownedRule struct {
	Zone     string
	Tag      string
	Priority int
}
type firewall struct {
	path  string
	owned map[int]ownedRule
	run   func(string, ...string) (string, error)
}

func firewallCmd(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Do not search a caller-supplied PATH when the panel runs as root.
	var binary string
	for _, dir := range []string{"/usr/sbin", "/usr/bin", "/sbin", "/bin"} {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err == nil {
			binary = path
			break
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	if binary == "" {
		return "", exec.ErrNotFound
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (f *firewall) load() error {
	data, err := os.ReadFile(f.path)
	if errors.Is(err, os.ErrNotExist) {
		f.owned = map[int]ownedRule{}
		return nil
	}
	if err != nil {
		return err
	}
	var owned map[int]ownedRule
	if json.Unmarshal(data, &owned) != nil || owned == nil {
		return errors.New("повреждён список правил прокси")
	}
	for p, r := range owned {
		if p < 1024 || p > 65535 || (r.Zone == "" && !strings.HasPrefix(r.Tag, "hy2px-")) || (r.Zone != "" && (r.Priority < 10000 || r.Priority >= 30000)) {
			return errors.New("неверное правило прокси")
		}
	}
	f.owned = owned
	return nil
}
func (f *firewall) save() error {
	data, err := json.Marshal(f.owned)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(f.path), ".proxy-fw-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), f.path)
}
func rich(port int, r ownedRule) string {
	return fmt.Sprintf(`rule priority="%d" port port="%d" protocol="tcp" accept`, r.Priority, port)
}

func covers(spec string, p int) bool {
	ports, proto, _ := strings.Cut(spec, "/")
	if proto != "" && proto != "tcp" {
		return false
	}
	for _, part := range strings.Split(ports, ",") {
		a, b, ok := strings.Cut(strings.ReplaceAll(part, ":", "-"), "-")
		lo, err := strconv.Atoi(a)
		if err != nil {
			continue
		}
		if !ok && lo == p {
			return true
		}
		hi, _ := strconv.Atoi(b)
		if ok && lo <= p && p <= hi {
			return true
		}
	}
	return false
}

// A conflicting rule (including source restrictions, ranges and DENY)
// must never be widened. UFW comments alone are not deletion selectors.
func ufwMatch(status string, p int, tag string) (own, other, identical bool) {
	for _, line := range strings.Split(status, "\n") {
		body, comment, _ := strings.Cut(line, "#")
		words := strings.Fields(strings.ReplaceAll(body, "(v6)", ""))
		if len(words) < 3 {
			continue
		}
		normalized := strings.ReplaceAll(strings.Join(words, " "), " ALLOW IN ", " ALLOW ")
		if normalized == strconv.Itoa(p)+"/tcp ALLOW Anywhere" {
			if tag != "" && strings.TrimSpace(comment) == tag {
				own = true
			} else {
				identical = true
				other = true
			}
			continue
		}
		if words[1] == "OUT" || strings.Contains(body, " OUT ") {
			continue
		}
		for _, field := range words {
			if field == "ALLOW" || field == "DENY" || field == "LIMIT" || field == "REJECT" {
				break
			}
			if covers(field, p) {
				other = true
			}
		}
	}
	return
}

func (f *firewall) reconcile(want map[int]bool) (map[int]string, error) {
	result := map[int]string{}
	if err := f.load(); err != nil {
		return result, err
	}
	if len(want) == 0 && len(f.owned) == 0 {
		return result, nil
	}
	status, err := f.run("ufw", "status")
	if err != nil && !errors.Is(err, exec.ErrNotFound) {
		return result, err
	}
	ufw := strings.HasPrefix(status, "Status: active")
	state, err := f.run("firewall-cmd", "--state")
	if err != nil && !errors.Is(err, exec.ErrNotFound) && state != "not running" {
		return result, err
	}
	fd := state == "running"
	zone := ""
	if fd && !ufw {
		active, err := f.run("firewall-cmd", "--get-active-zones")
		if err != nil {
			return result, err
		}
		for _, line := range strings.Split(active, "\n") {
			if len(strings.Fields(line)) == 0 || strings.TrimSpace(line) != line {
				continue
			}
			if zone != "" {
				zone = ""
				break
			}
			zone = strings.Fields(line)[0]
		}
	}
	for p, r := range f.owned {
		own, other, identical := ufwMatch(status, p, r.Tag)
		if want[p] && ((ufw && !fd && r.Zone == "" && !other) || (zone != "" && zone == r.Zone)) {
			continue
		}
		if r.Zone == "" {
			if !ufw {
				continue
			}
			if own && identical {
				// Deleting by specification would also remove another owner's IPv6 rule.
				log.Printf("UFW: конфликт владельцев правил TCP %d, удаление пропущено", p)
				result[p] = "ambiguous"
				continue
			}
			if own {
				if _, err = f.run("ufw", "--force", "delete", "allow", fmt.Sprintf("%d/tcp", p), "comment", r.Tag); err != nil {
					return result, err
				}
			}
		} else {
			if !fd {
				continue
			}
			current, err := f.run("firewall-cmd", "--zone="+r.Zone, "--list-rich-rules")
			if err != nil {
				return result, err
			}
			if hasLine(current, rich(p, r)) {
				if _, err = f.run("firewall-cmd", "--zone="+r.Zone, "--remove-rich-rule="+rich(p, r)); err != nil {
					return result, err
				}
			}
		}
		delete(f.owned, p)
		if err = f.save(); err != nil {
			return result, err
		}
	}
	if len(want) == 0 {
		return result, nil
	}
	var rules, ports string
	if zone != "" {
		rules, err = f.run("firewall-cmd", "--zone="+zone, "--list-rich-rules")
		if err != nil {
			return result, err
		}
		ports, err = f.run("firewall-cmd", "--zone="+zone, "--list-ports")
		if err != nil {
			return result, err
		}
	}
	managed := map[string]bool{}
	for p, r := range f.owned {
		if r.Zone == zone && zone != "" {
			managed[rich(p, r)] = true
		}
	}
	foreign := false
	for _, line := range strings.Split(rules, "\n") {
		if line != "" && !managed[line] {
			foreign = true
		}
	}
	for p := range want {
		if result[p] != "" {
			continue
		}
		if p < 1024 || p > 65535 {
			continue
		}
		r, known := f.owned[p]
		switch {
		case !ufw && !fd:
			result[p] = "inactive"
		case ufw && fd || fd && zone == "":
			result[p] = "ambiguous"
		case ufw:
			if known && r.Zone != "" {
				result[p] = "error"
				continue
			}
			own, other, _ := ufwMatch(status, p, r.Tag)
			if other {
				result[p] = "existing"
				continue
			}
			if own {
				result[p] = "ufw"
				continue
			}

			if !known {
				r.Tag = "hy2px-" + rand.Text()[:16]
				f.owned[p] = r
				if err = f.save(); err != nil {
					return result, err
				}
			}
			_, err = f.run("ufw", "allow", fmt.Sprintf("%d/tcp", p), "comment", r.Tag)
			if err != nil {
				return result, err
			}
			result[p] = "ufw"
		case fd:
			if known && r.Zone != zone {
				result[p] = "error"
				continue
			}
			if known && hasLine(rules, rich(p, r)) {
				result[p] = "firewalld"
				continue
			}
			conflict := foreign
			for _, port := range strings.Fields(ports) {
				if covers(port, p) {
					conflict = true
				}
			}
			if conflict {
				result[p] = "existing"
				continue
			}
			if !known {
				n, err := rand.Int(rand.Reader, big.NewInt(20000))
				if err != nil {
					return result, err
				}
				r = ownedRule{Zone: zone, Priority: 10000 + int(n.Int64())}
				f.owned[p] = r
				if err = f.save(); err != nil {
					return result, err
				}
			}
			// Runtime only. Reconcile after a reload without modifying permanent policy.
			if _, err = f.run("firewall-cmd", "--zone="+zone, "--add-rich-rule="+rich(p, r)); err != nil {
				return result, err
			}
			result[p] = "firewalld"
		}
	}
	return result, nil
}
func hasLine(lines, line string) bool { return strings.Contains("\n"+lines+"\n", "\n"+line+"\n") }

// Firewall subprocesses never hold the listener lock or delay heartbeats.
func (m *Manager) RunFirewall(dataDir string, off bool) {
	m.mu.Lock()
	m.firewallOff = off
	m.mu.Unlock()
	if runtime.GOOS != "linux" || off {
		return
	}
	f := firewall{path: filepath.Join(dataDir, "proxy-firewall.json"), run: firewallCmd}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var last map[int]bool
	var next time.Time
	for {
		want := map[int]bool{}
		m.mu.Lock()
		for _, t := range m.tasks {
			if t.state == "running" && t.cfg.AutoFirewall && t.ctx.Err() == nil {
				want[t.cfg.Port] = true
			}
		}
		m.mu.Unlock()
		if m.ctx.Err() != nil {
			want = nil
		}
		if !maps.Equal(last, want) || time.Now().After(next) || m.ctx.Err() != nil {
			result, err := f.reconcile(want)
			if err != nil {
				log.Printf("Фаервол прокси: %v", err)
				for port := range want {
					if result[port] == "" {
						result[port] = "error"
					}
				}
			}
			// The rule belongs to the port, including accounts added between checks.
			m.mu.Lock()
			m.firewall = result
			m.mu.Unlock()
			last = want
			next = time.Now().Add(45 * time.Second)
		}
		if want == nil {
			return
		}
		select {
		case <-m.ctx.Done():
		case <-ticker.C:
		}
	}
}
