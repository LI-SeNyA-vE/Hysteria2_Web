package main

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func timeSyncBlock(t *testing.T) string {
	t.Helper()
	script, err := os.ReadFile("../../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	_, tail, begin := strings.Cut(string(script), "\n# BEGIN PANEL_TIME_SYNC\n")
	block, _, end := strings.Cut(tail, "\n# END PANEL_TIME_SYNC\n")
	if !begin || !end {
		t.Fatal("missing PANEL_TIME_SYNC markers in install.sh")
	}
	return block
}

func TestInstallTimeSync(t *testing.T) {
	block := timeSyncBlock(t)
	// Log to fd 3 so command substitutions and redirects don't swallow the trace.
	const mocks = `
set -euo pipefail
exec 3>&1
info() { :; }
warn() { echo warn >&3; }
error() { echo error >&3; exit 1; }
systemd-detect-virt() { echo probe >&3; return 1; }
waited=0
sleep() { [[ "$PANEL_TIME_SYNC" == auto ]] && (( ++waited <= 120 )) || error "unexpected wait"; }
systemctl() {
    case "$1" in
        is-active|is-enabled)
            if [[ "$3" == "$ACTIVE" ]]; then echo "$3" >&3; return 0; fi
            echo probe >&3
            return 1 ;;
        show)
            echo probe >&3
            if [[ "$5" == systemd-timesyncd.service ]]; then echo "$LOAD_STATE"; else echo not-found; fi ;;
        *) echo "$*" >&3 ;;
    esac
}
timedatectl() {
    [[ "$*" == "show -p NTPSynchronized --value" ]] || error "unexpected timedatectl"
    echo "sync=$SYNCED" >&3
    echo "$SYNCED"
}
`
	const run = `
try_timesyncd_sources() { echo fallback >&3; SYNCED=yes; }
install_time_provider() { echo install >&3; return 1; }
configure_time_sync
`
	const start = "probe enable --now systemd-timesyncd.service "
	for _, tc := range []struct {
		name, mode, active, loadState, synced, want string
	}{
		{"off", "off", "", "loaded", "no", ""},
		{"invalid mode", "bogus", "", "loaded", "no", "error"},
		{"active chrony", "auto", "chrony.service", "loaded", "yes", "probe chrony.service sync=yes"},
		{"start timesyncd", "auto", "", "loaded", "yes", start + "sync=yes"},
		{"extra sources", "auto", "", "loaded", "no", start + "sync=no fallback sync=yes"},
		{"no sync", "auto", "chrony.service", "loaded", "no", "probe chrony.service sync=no warn"},
		{"masked", "auto", "", "masked", "no", "probe warn"},
		{"package unavailable", "auto", "", "not-found", "no", "probe install warn"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command("bash", "-c", mocks+block+run)
			cmd.Dir = t.TempDir()
			cmd.Env = []string{
				"PATH=" + cmd.Dir, "PANEL_TIME_SYNC=" + tc.mode,
				"ACTIVE=" + tc.active, "LOAD_STATE=" + tc.loadState, "SYNCED=" + tc.synced,
			}
			out, err := cmd.CombinedOutput()
			// Collapse consecutive probes and retries without depending on the poll count.
			trace := strings.Join(slices.Compact(strings.Fields(string(out))), " ")
			if (err != nil) != (tc.want == "error") || trace != tc.want {
				t.Fatalf("got %q (%v), want %q", trace, err, tc.want)
			}
		})
	}
}

func TestTimesyncdSources(t *testing.T) {
	const dir = "/etc/systemd/timesyncd.conf.d"
	block := timeSyncBlock(t)
	if !strings.Contains(block, dir) {
		t.Fatal("expected timesyncd drop-in path")
	}
	block = strings.ReplaceAll(block, dir, "./timesyncd.conf.d")
	const test = `
set -euo pipefail
info() { :; }
warn() { exit 1; }
systemctl() { [[ "$*" == "restart systemd-timesyncd.service" ]] && echo restart; }
timedatectl() { printf 'FallbackNTPServers=ntp.ubuntu.com\n%s\n' "$runtime"; }
systemd-analyze() { printf '%s\n' "$testConfig"; }
file=./timesyncd.conf.d/60-hysteria2-panel.conf
testConfig='  NTP = my.local'
runtime=''
if try_timesyncd_sources; then exit 1; fi
testConfig='#NTP='
runtime='LinkNTPServers=192.0.2.1'
if try_timesyncd_sources; then exit 1; fi
[[ ! -e "$file" ]]
runtime=''
try_timesyncd_sources
grep -q '^NTP=time.cloudflare.com ' "$file"
echo custom > "$file"
if try_timesyncd_sources; then exit 1; fi
[[ $(<"$file") == custom ]]
`
	cmd := exec.Command("bash", "-c", block+test)
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	if out, err := cmd.CombinedOutput(); err != nil || string(out) != "restart\n" {
		t.Fatalf("drop-in check: %v %s", err, out)
	}
}
