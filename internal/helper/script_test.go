package helper_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/helper"
	"github.com/specsnl/specs-agentic-mode/internal/infra"
)

// stubs stand in for the programs the helper runs: each logs its arguments.
var stubs = map[string]string{
	"pmset": `echo "pmset $*" >>"$LOG"
if [ "$*" = "-g sched" ]; then
	cat <<'SCHED'
Scheduled power events:
 [0]  wake at 12/12/2026 16:26:27 by 'com.example.other'
 [1]  wake at 1/2/2027 03:04:05 by 'specs-agentic-mode'
 [2]  wake at 12/31/2026 23:00:00 by 'specs-agentic-mode'
SCHED
fi`,
	// $SSHD holds whether the service is there, "on" or "off".
	"systemsetup": `echo "systemsetup $*" >>"$LOG"
printf '%s\n' "${SYSTEMSETUP_OUTPUT-}"
[ -n "${SYSTEMSETUP_OUTPUT-}" ] || echo "$3" >"$SSHD"`,
	"launchctl": `[ "$1" = print ] || echo "launchctl $*" >>"$LOG"
case $1 in
print) [ "$(cat "$SSHD")" = on ]; exit ;;
bootstrap) to=on ;;
bootout) to=off ;;
*) exit 0 ;;
esac
if [ "${LAUNCHCTL_FAILS-}" = "$1" ]; then
	echo "$1 failed: 5: Input/output error" >&2
	exit 5
elif [ -n "${LAUNCHD_IS_SLOW-}" ]; then
	echo "$to" >"$SSHD.next"
	exit 36
fi
echo "$to" >"$SSHD"`,
	// launchd finishes what it was doing while the helper sleeps.
	"sleep": `echo "sleep $*" >>"$LOG"
[ ! -e "$SSHD.next" ] || mv "$SSHD.next" "$SSHD"`,
}

const needsFullDiskAccess = "SYSTEMSETUP_OUTPUT=Turning Remote Login on or off requires Full Disk Access privileges."

// runHelper runs helper.sh with the stubs first on its PATH, and returns its
// exit code, its stderr and what the stubs logged. SSH is off, unless env has
// SSH=on.
func runHelper(t *testing.T, env []string, args ...string) (int, string, string) {
	t.Helper()

	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")

	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}

	for name, body := range stubs {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil { //nolint:gosec // a stub
			t.Fatal(err)
		}
	}

	const path = "PATH=/usr/bin:/bin:/usr/sbin:/sbin\n"
	if !bytes.Contains(helper.Script, []byte(path)) {
		t.Fatal("helper.sh no longer sets PATH")
	}

	script := filepath.Join(dir, "helper")
	if err := os.WriteFile(script, bytes.Replace(helper.Script, []byte(path), []byte("PATH="+bin+":/usr/bin:/bin\n"), 1), 0o755); err != nil { //nolint:gosec // a test copy
		t.Fatal(err)
	}

	log, sshd := filepath.Join(dir, "log"), filepath.Join(dir, "sshd")

	ssh := "off\n"
	if slices.Contains(env, "SSH=on") {
		ssh = "on\n"
	}

	if err := os.WriteFile(sshd, []byte(ssh), 0o600); err != nil {
		t.Fatal(err)
	}

	var stderr bytes.Buffer

	// env -i: the helper gets only what sudo would pass, and the stubs' log.
	envArgs := append(append([]string{"-i", "LOG=" + log, "SSHD=" + sshd}, env...), "/bin/sh", script)

	err := infra.ExecRunner{Stdout: io.Discard, Stderr: &stderr}.Run(t.Context(),
		infra.Command{Name: "/usr/bin/env", Args: append(envArgs, args...)})

	code := 0

	if err != nil {
		var ok bool
		if code, ok = infra.ExitCode(err); !ok {
			t.Fatal(err)
		}
	}

	logged, err := os.ReadFile(log)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}

	return code, stderr.String(), string(logged)
}

func TestScript_Rejects(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"reboot"},
		{"pmset"},
		{"pmset", "-c"},
		{"pmset", "-c", "sleep"},
		{"pmset", "-x", "sleep", "1"},
		{"pmset", "sleep", "1", "-c"},
		{"pmset", "-c", "hibernatemode", "0"},
		{"pmset", "-c", "womp", "1"},
		{"pmset", "-c", "sleep", "one"},
		{"pmset", "-c", "sleep", "-1"},
		{"pmset", "-c", "sleep", "1.5"},
		{"pmset", "-c", "sleep", "123456"},
		{"pmset", "-c", "sleep", "1;reboot"},
		{"pmset", "-c", "sleep", "1", "disksleep"},
		{"pmset", "-c", "sleep", "1", "restoredefaults", "1"},
		{"ssh"},
		{"ssh", "maybe"},
		{"ssh", "on", "off"},
		{"sleepnow", "now"},
		{"wake-at"},
		{"wake-at", "2026-12-31 03:00:00"},
		{"wake-at", "12/31/2026 03:00:00"},
		{"wake-at", "12/31/26 3:00:00"},
		{"wake-at", "12/31/26 03:00:00; reboot"},
		{"wake-at", "12/31/26", "03:00:00"},
		{"wake-cancel", "all"},
	} {
		code, stderr, logged := runHelper(t, nil, args...)
		if code != 64 || !strings.HasPrefix(stderr, "specs-agentic-mode-helper: ") || logged != "" {
			t.Errorf("%q: exit %d, stderr %q, ran %q; want 64 and nothing run", args, code, stderr, logged)
		}
	}
}

const (
	viaLaunchdOn = "systemsetup -f -setremotelogin on\n" +
		"launchctl enable system/com.openssh.sshd\n" +
		"launchctl bootstrap system /System/Library/LaunchDaemons/ssh.plist\n"
	viaLaunchdOff = "systemsetup -f -setremotelogin off\n" +
		"launchctl bootout system/com.openssh.sshd\n"
	disable = "launchctl disable system/com.openssh.sshd\n"
)

// What counts is whether the service is there afterwards, not what launchctl
// returns.
func TestScript_SSHThroughLaunchd(t *testing.T) {
	tests := []struct {
		name string
		arg  string
		env  []string
		want string
	}{
		{"bootstrap fails since SSH is on", "on", []string{"SSH=on", "LAUNCHCTL_FAILS=bootstrap"}, viaLaunchdOn},
		{"bootout fails since SSH is off", "off", []string{"LAUNCHCTL_FAILS=bootout"}, viaLaunchdOff + disable},
		{"launchd starts it a moment later", "on", []string{"LAUNCHD_IS_SLOW=1"}, viaLaunchdOn + "sleep 1\n"},
		{"launchd stops it a moment later", "off", []string{"SSH=on", "LAUNCHD_IS_SLOW=1"}, viaLaunchdOff + "sleep 1\n" + disable},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stderr, logged := runHelper(t, append(tt.env, needsFullDiskAccess), "ssh", tt.arg)
			if code != 0 || stderr != "" || logged != tt.want {
				t.Errorf("exit %d, stderr %q, ran\n%s\nwant\n%s", code, stderr, logged, tt.want)
			}
		})
	}
}

func TestScript_SSHFails(t *testing.T) {
	waits := strings.Repeat("sleep 1\n", 5)

	tests := []struct {
		name   string
		arg    string
		env    []string
		stderr string
		want   string
	}{
		{
			"bootstrap", "on", []string{"LAUNCHCTL_FAILS=bootstrap", needsFullDiskAccess},
			"SSH is still off after turning it on: bootstrap failed: 5: Input/output error\n", viaLaunchdOn + waits,
		},
		{
			// Without disable, which would turn SSH off at the next restart.
			"bootout", "off", []string{"SSH=on", "LAUNCHCTL_FAILS=bootout", needsFullDiskAccess},
			"SSH is still on after turning it off: bootout failed: 5: Input/output error\n", viaLaunchdOff + waits,
		},
		{
			"systemsetup", "off", []string{"SSH=on", "SYSTEMSETUP_OUTPUT=something else"},
			"SSH is still on after turning it off: something else\n", "systemsetup -f -setremotelogin off\n" + waits,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stderr, logged := runHelper(t, tt.env, "ssh", tt.arg)
			if code != 1 || stderr != "specs-agentic-mode-helper: "+tt.stderr || logged != tt.want {
				t.Errorf("exit %d, stderr %q, ran\n%s\nwant exit 1, %q and\n%s", code, stderr, logged, tt.stderr, tt.want)
			}
		})
	}
}

func TestScript_Accepts(t *testing.T) {
	tests := []struct {
		args []string
		env  []string
		want string
	}{
		{[]string{"pmset", "-c", "sleep", "0", "displaysleep", "5"}, nil, "pmset -c sleep 0 displaysleep 5\n"},
		{[]string{"pmset", "-b", "standby", "0", "disksleep", "10", "powernap", "0"}, nil, "pmset -b standby 0 disksleep 10 powernap 0\n"},
		{[]string{"pmset", "-a", "disablesleep", "1"}, nil, "pmset -a disablesleep 1\n"},
		{[]string{"sleepnow"}, nil, "pmset sleepnow\n"},
		{[]string{"wake-at", "12/31/26 03:00:00"}, nil, "pmset schedule wake 12/31/26 03:00:00 specs-agentic-mode\n"},
		{
			[]string{"wake-cancel"}, nil,
			"pmset -g sched\n" +
				"pmset schedule cancel wake 01/02/27 03:04:05 specs-agentic-mode\n" +
				"pmset schedule cancel wake 12/31/26 23:00:00 specs-agentic-mode\n",
		},
		{[]string{"ssh", "on"}, nil, "systemsetup -f -setremotelogin on\n"},
		{[]string{"ssh", "off"}, []string{"SSH=on"}, "systemsetup -f -setremotelogin off\n"},
		{
			[]string{"ssh", "on"}, []string{needsFullDiskAccess},
			"systemsetup -f -setremotelogin on\n" +
				"launchctl enable system/com.openssh.sshd\n" +
				"launchctl bootstrap system /System/Library/LaunchDaemons/ssh.plist\n",
		},
		{
			[]string{"ssh", "off"}, []string{needsFullDiskAccess, "SSH=on"},
			"systemsetup -f -setremotelogin off\n" +
				"launchctl bootout system/com.openssh.sshd\n" +
				"launchctl disable system/com.openssh.sshd\n",
		},
	}

	for _, tt := range tests {
		code, stderr, logged := runHelper(t, tt.env, tt.args...)
		if code != 0 || logged != tt.want {
			t.Errorf("%q: exit %d, stderr %q, ran\n%s\nwant\n%s", tt.args, code, stderr, logged, tt.want)
		}
	}
}
