package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/helper"
	"github.com/specsnl/specs-agentic-mode/internal/infra/infratest"
	"github.com/specsnl/specs-agentic-mode/internal/launchd"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

func TestInstall(t *testing.T) {
	h := newHarness(t)
	own := h.mac.State().Settings

	// What root gets: read the temporary files while sudo runs.
	var script, rule []byte

	h.mac.Other = func(c infratest.Call) ([]byte, error) {
		if args := c.Command.Args; c.Command.Name == sudo && args[0] == "/bin/sh" {
			if args[2] != helper.InstallScript || len(args) != 6 {
				t.Errorf("sudo runs %q", args)
			}

			var err error
			if script, err = os.ReadFile(args[4]); err != nil {
				t.Error(err)
			}

			if rule, err = os.ReadFile(args[5]); err != nil {
				t.Error(err)
			}
		}

		return h.root(c)
	}

	stdout, stderr, err := h.run("install")
	if err != nil || stderr != "" {
		t.Fatalf("install: %v, stderr %q", err, stderr)
	}

	assertGolden(t, "install", strings.ReplaceAll(stdout, h.home, "$HOME"))

	base, err := h.store().LoadBase()
	if err != nil || !reflect.DeepEqual(base.Settings, own) || !base.SavedAt.Equal(h.now) {
		t.Errorf("base = %+v, %v; want the Mac's own settings", base, err)
	}

	active, ok, err := h.store().LoadActive()
	if !ok || err != nil || active.Profile != "laptop" {
		t.Errorf("active = %+v, %v, %v; want the fallback profile", active, ok, err)
	}

	if string(script) != string(helper.Script) || !strings.HasPrefix(string(rule), "# ") ||
		!strings.Contains(string(rule), "alice ALL=(root) NOPASSWD: "+helper.Path+" *") {
		t.Errorf("root got the helper %d bytes and the rule %q", len(script), rule)
	}

	plist, err := os.ReadFile(launchd.PlistPath(h.home))
	if err != nil || !strings.Contains(string(plist), "<string>/opt/homebrew/bin/specs-agentic-mode</string>") {
		t.Errorf("plist = %s, %v; want the Homebrew link, not the Caskroom", plist, err)
	}

	if calls := h.mac.HelperCalls(); calls != nil {
		t.Errorf("install changed settings: %q", calls)
	}
}

// A second install keeps the base: it is the Mac's own settings, and the live
// ones may be a profile's by now.
func TestInstall_KeepsTheBase(t *testing.T) {
	h := newHarness(t)
	h.installed("server")

	before, _ := h.store().LoadBase()

	stdout, _, err := h.run("install")
	if err != nil {
		t.Fatalf("install: %v", err)
	}

	after, _ := h.store().LoadBase()
	if !reflect.DeepEqual(before, after) || !strings.Contains(stdout, "Kept the base saved on 2026-12-01") {
		t.Errorf("the base changed, or install didn't say: %q", stdout)
	}

	if active, _, _ := h.store().LoadActive(); active.Profile != "server" {
		t.Errorf("install changed the active profile to %s", active.Profile)
	}

	if len(h.sudoCalls()) != 1 {
		t.Error("install didn't update the helper")
	}
}

func TestInstall_RefusesAServerAsTheBase(t *testing.T) {
	h := newHarness(t)
	h.mac.Set(func(st *mac.State) {
		st.Settings.DisableSleep = true
		st.Settings.Power[mac.Power]["sleep"] = 0
	})

	_, _, err := h.run("install")
	if !errors.Is(err, ErrLooksLikeServer) {
		t.Fatalf("install = %v, want ErrLooksLikeServer", err)
	}

	if _, err := h.store().LoadBase(); !errors.Is(err, state.ErrNotInstalled) {
		t.Errorf("a base was saved: %v", err)
	}

	if len(h.sudoCalls()) != 0 {
		t.Error("install ran sudo after refusing")
	}
}

// Only one of the two is a Mac's own setting, not a server.
func TestLooksLikeServer(t *testing.T) {
	s := mac.Settings{Power: map[mac.Source]mac.Values{mac.Power: {"sleep": 0}, mac.Battery: {"sleep": 1}}}
	if looksLikeServer(s) {
		t.Error("idle sleep off alone looks like a server")
	}

	s.DisableSleep = true
	if !looksLikeServer(s) {
		t.Error("idle sleep off and disablesleep on don't look like a server")
	}

	s.Power[mac.Power]["sleep"] = 10
	if looksLikeServer(s) {
		t.Error("disablesleep on alone looks like a server")
	}
}

func TestInstall_NotAsRoot(t *testing.T) {
	h := newHarness(t)
	h.uid = 0

	if _, _, err := h.run("install"); err == nil || !strings.Contains(err.Error(), "not as root") {
		t.Errorf("install as root = %v", err)
	}
}

func TestInstall_SudoFails(t *testing.T) {
	h := newHarness(t)
	h.mac.Other = func(infratest.Call) ([]byte, error) { return nil, infratest.ExitError{Code: 1} }

	if _, _, err := h.run("install"); err == nil || !strings.Contains(err.Error(), "sudo") {
		t.Errorf("install = %v, want the sudo failure", err)
	}
}

func TestUninstall(t *testing.T) {
	h := newHarness(t)
	h.installed("server")

	plist := launchd.PlistPath(h.home)
	if err := os.MkdirAll(filepath.Dir(plist), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(plist, []byte("<plist/>"), 0o600); err != nil {
		t.Fatal(err)
	}

	base, _ := h.store().LoadBase()

	stdout, _, err := h.run("uninstall")
	if err != nil {
		t.Fatalf("uninstall: %v", err)
	}

	assertGolden(t, "uninstall", strings.ReplaceAll(stdout, h.home, "$HOME"))

	if got := h.mac.State().Settings; !reflect.DeepEqual(got, base.Settings) {
		t.Errorf("the Mac = %+v, want the base %+v", got, base.Settings)
	}

	calls := h.mac.HelperCalls()
	if last := calls[len(calls)-1]; last[0] != "wake-cancel" {
		t.Errorf("the last helper call is %q, want wake-cancel", last)
	}

	if sudo := h.sudoCalls(); len(sudo) != 1 || sudo[0].Command.Args[2] != helper.UninstallScript {
		t.Errorf("sudo = %+v, want the uninstall script", sudo)
	}

	for _, path := range []string{h.store().Dir, launchd.PlistPath(h.home)} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is still there", path)
		}
	}
}

func TestUninstall_OverSSH(t *testing.T) {
	h := newHarness(t)
	h.installed("server") // SSH on; the base has it off
	h.env["SSH_CONNECTION"] = "192.0.2.1 50000 192.0.2.2 22"

	if _, _, err := h.run("uninstall"); !errors.Is(err, ErrWouldCutOff) {
		t.Fatalf("uninstall over SSH = %v, want ErrWouldCutOff", err)
	}

	if h.mac.HelperCalls() != nil || len(h.sudoCalls()) != 0 {
		t.Error("uninstall changed something after refusing")
	}

	if _, _, err := h.run("uninstall", "--force"); err != nil || h.mac.State().Settings.SSH {
		t.Errorf("uninstall --force = %v, ssh %v", err, h.mac.State().Settings.SSH)
	}
}

func TestUninstall_HelperMissing(t *testing.T) {
	h := newHarness(t)
	h.installed("server")

	if err := os.Remove(h.helper); err != nil {
		t.Fatal(err)
	}

	if _, _, err := h.run("uninstall"); err == nil || !strings.Contains(err.Error(), "helper is missing") {
		t.Errorf("uninstall = %v", err)
	}
}

func TestStatus_HelperOlder(t *testing.T) {
	h := newHarness(t)
	h.installed("laptop")

	embedded := helper.Version
	helper.Version = embedded + 1

	t.Cleanup(func() { helper.Version = embedded })

	stdout, _, err := h.run("status")
	if err != nil {
		t.Fatal(err)
	}

	want := fmt.Sprintf("warning: the installed helper is version %d, older than this sam's %d: `sam install` updates it", embedded, embedded+1)
	if !strings.Contains(stdout, want) {
		t.Errorf("status doesn't warn about the old helper:\n%s", stdout)
	}
}
