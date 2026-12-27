package cmd

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/specsnl/specs-agentic-mode/internal/config"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

// use, for each profile key, with the fake runner: the helper gets the pmset
// values that differ, and the Mac ends up as the profile expects.
func TestUse_EachProfileKey(t *testing.T) {
	tests := []struct {
		name   string
		yaml   string
		source mac.Source
		want   [][]string
	}{
		{
			"idle_sleep never", "idle_sleep: never", mac.Power,
			[][]string{
				{"pmset", "-c", "sleep", "0", "standby", "0", "disksleep", "0", "powernap", "0"},
				{"pmset", "-b", "sleep", "0", "standby", "0", "disksleep", "0", "powernap", "0"},
			},
		},
		{
			"idle_sleep never_on_power", "idle_sleep: never_on_power", mac.Power,
			[][]string{{"pmset", "-c", "sleep", "0", "standby", "0", "disksleep", "0", "powernap", "0"}},
		},
		{"lid_closed awake", "lid_closed: awake", mac.Battery, [][]string{{"pmset", "-a", "disablesleep", "1"}}},
		{"lid_closed awake_on_power on power", "lid_closed: awake_on_power", mac.Power, [][]string{{"pmset", "-a", "disablesleep", "1"}}},
		{"lid_closed awake_on_power on battery", "lid_closed: awake_on_power", mac.Battery, nil},
		{"lid_closed with display", "lid_closed: awake_on_power_with_display", mac.Power, nil},
		{
			"display_sleep_minutes", "display_sleep_minutes: { power: 3, battery: 1 }", mac.Power,
			[][]string{{"pmset", "-c", "displaysleep", "3"}, {"pmset", "-b", "displaysleep", "1"}},
		},
		{"ssh on", "ssh: true", mac.Power, [][]string{{"ssh", "on"}}},
		{"left out", "description: the base", mac.Power, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.mac.Set(func(st *mac.State) { st.Supply.Source = tt.source })
			h.installed("laptop")
			h.writeConfig("profiles:\n  p:\n    " + tt.yaml + "\n")

			stdout, stderr, err := h.run("use", "p")
			if err != nil || stderr != "" {
				t.Fatalf("use: %v, stderr %q", err, stderr)
			}

			if got := h.mac.HelperCalls(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("helper calls = %q\nwant %q", got, tt.want)
			}

			if !strings.HasPrefix(stdout, "Switched to p.\n") {
				t.Errorf("stdout = %q", stdout)
			}

			active, _, _ := h.store().LoadActive()
			if active.Profile != "p" || active.Since != h.now {
				t.Errorf("active = %+v", active)
			}

			// Nothing differs afterwards.
			if _, stderr, _ := h.run("profiles"); stderr != "" {
				t.Errorf("after use: %q", stderr)
			}
		})
	}
}

// server and back to laptop restores the base exactly.
func TestUse_ServerAndBack(t *testing.T) {
	h := newHarness(t)
	h.installed("laptop")

	base := h.mac.State().Settings

	stdout, _, err := h.run("use", "server")
	if err != nil {
		t.Fatalf("use server: %v", err)
	}

	assertGolden(t, "use-server", stdout)

	if got := h.mac.State().Settings; !got.SSH || !got.DisableSleep || got.Power[mac.Power]["sleep"] != 0 {
		t.Errorf("after use server: %+v", got)
	}

	if _, _, err := h.run("use", "laptop"); err != nil {
		t.Fatalf("use laptop: %v", err)
	}

	if got := h.mac.State().Settings; !reflect.DeepEqual(got, base) {
		t.Errorf("after use laptop: %+v, want the base %+v", got, base)
	}
}

func TestUse_Again(t *testing.T) {
	h := newHarness(t)
	h.installed("server")

	stdout, _, err := h.run("use", "server")
	if err != nil || stdout != "Re-applied server: nothing to change.\n" || h.mac.HelperCalls() != nil {
		t.Errorf("use server again = %q, %v, %q", stdout, err, h.mac.HelperCalls())
	}

	if active, _, _ := h.store().LoadActive(); active.Since != h.now {
		t.Error("re-applying moved the time the profile became active")
	}
}

// A change made by hand to a setting the active profile sets: switching away
// refuses, using it again restores it.
func TestUse_DiffersFromProfile(t *testing.T) {
	h := newHarness(t)
	h.installed("server")
	h.mac.Set(func(st *mac.State) { st.Settings.Power[mac.Power]["displaysleep"] = 20 })

	_, stderr, err := h.run("use", "hybrid")
	if !errors.Is(err, ErrDiffers) || !strings.Contains(err.Error(), "power.displaysleep is 20, differs from profile server") {
		t.Fatalf("use hybrid = %v", err)
	}

	if !strings.Contains(stderr, "warning: power.displaysleep is 20") || h.mac.HelperCalls() != nil {
		t.Errorf("stderr %q, calls %q", stderr, h.mac.HelperCalls())
	}

	stdout, _, err := h.run("use", "server")
	if err != nil || h.mac.State().Settings.Power[mac.Power]["displaysleep"] != 5 {
		t.Errorf("use server = %q, %v; want it restored", stdout, err)
	}

	if _, _, err := h.run("use", "hybrid"); err != nil {
		t.Errorf("use hybrid after restoring = %v", err)
	}
}

// A change made by hand to a setting the profile doesn't set refuses even the
// active profile, which would undo it; --force goes ahead.
func TestUse_DiffersFromBase(t *testing.T) {
	h := newHarness(t)
	h.installed("hybrid")
	h.mac.Set(func(st *mac.State) { st.Settings.Power[mac.Battery]["displaysleep"] = 9 })

	for _, name := range []string{"hybrid", "server", "laptop"} {
		if _, _, err := h.run("use", name); !errors.Is(err, ErrDiffers) || !strings.Contains(err.Error(), "sam base save") {
			t.Errorf("use %s = %v, want ErrDiffers pointing at base save", name, err)
		}
	}

	if _, _, err := h.run("use", "laptop", "--force"); err != nil {
		t.Fatalf("use laptop --force = %v", err)
	}

	if got := h.mac.State().Settings.Power[mac.Battery]["displaysleep"]; got != 2 {
		t.Errorf("displaysleep = %d, want the base's 2", got)
	}
}

// A profile that changed in the config doesn't block: use applies it.
func TestUse_ChangedProfile(t *testing.T) {
	h := newHarness(t)
	h.installed("server")
	h.writeConfig("profiles:\n  server:\n    display_sleep_minutes: { power: 15 }\n")

	stdout, stderr, err := h.run("use", "server")
	if err != nil || !strings.Contains(stderr, "profile server has changed") {
		t.Fatalf("use server = %v, stderr %q", err, stderr)
	}

	if want := "Re-applied server:\n  pmset -c displaysleep 15\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}

	if _, stderr, _ := h.run("profiles"); stderr != "" {
		t.Errorf("still differs: %q", stderr)
	}
}

func TestUse_OverSSH(t *testing.T) {
	tests := []struct {
		name    string
		active  string
		target  string
		change  func(st *mac.State)
		refuses string
	}{
		{"server keeps ssh and stays awake", "laptop", "server", nil, ""},
		{"ssh off", "server", "p-no-ssh", nil, "turns SSH off"},
		{"idle sleep", "server", "laptop", nil, "SSH off"},
		{"idle sleep with ssh", "server", "p-ssh", nil, "sleep when idle on power"},
		{"lid closed", "laptop", "hybrid", func(st *mac.State) { st.Lid.Closed = true; st.Supply.Source = mac.Battery }, "lid is closed"},
		{"lid closed on power", "laptop", "hybrid", func(st *mac.State) { st.Lid.Closed = true }, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			if tt.change != nil {
				h.mac.Set(tt.change)
			}

			h.installed(tt.active)
			h.writeConfig("profiles:\n  p-no-ssh:\n    idle_sleep: never\n    ssh: false\n  p-ssh:\n    ssh: true\n")
			h.env["SSH_CONNECTION"] = "192.0.2.1 50000 192.0.2.2 22"

			_, _, err := h.run("use", tt.target)

			if tt.refuses == "" {
				if err != nil {
					t.Fatalf("use %s = %v", tt.target, err)
				}

				return
			}

			if !errors.Is(err, ErrWouldCutOff) || !strings.Contains(err.Error(), tt.refuses) {
				t.Fatalf("use %s = %v, want ErrWouldCutOff: %s", tt.target, err, tt.refuses)
			}

			if h.mac.HelperCalls() != nil {
				t.Error("use changed something after refusing")
			}

			if _, _, err := h.run("use", tt.target, "--force"); err != nil {
				t.Errorf("use %s --force = %v", tt.target, err)
			}
		})
	}
}

// sshConnection is what ps shows of somebody connected over SSH.
const sshConnection = "81625   501 sshd-session     sshd-session: me@notty  "

func TestUse_InHerdr(t *testing.T) {
	for _, tt := range []struct {
		name    string
		prepare func(h *harness)
		target  string
		refuses bool
	}{
		{"connected", func(h *harness) { h.processes = []string{sshConnection} }, "laptop", true},
		{"connected, to one that stays reachable", func(h *harness) { h.processes = []string{sshConnection} }, "server", false},
		{"nobody connected", func(*harness) {}, "laptop", false},
		{"unreadable", func(h *harness) { h.failPS() }, "laptop", false},
		{"connected, in another terminal", func(h *harness) {
			h.processes = []string{sshConnection}
			delete(h.env, "HC_TERMINAL_ID")
		}, "laptop", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.installed("server")
			h.env["HC_TERMINAL_ID"] = "t1"
			tt.prepare(h)

			_, _, err := h.run("use", tt.target)

			if !tt.refuses {
				if active, _, _ := h.store().LoadActive(); err != nil || active.Profile != tt.target {
					t.Fatalf("use %s = %v, active %s", tt.target, err, active.Profile)
				}

				return
			}

			if !errors.Is(err, ErrWouldCutOff) || !strings.Contains(err.Error(), "Herdr terminal") {
				t.Fatalf("use %s = %v, want ErrWouldCutOff in a Herdr terminal", tt.target, err)
			}

			if active, _, _ := h.store().LoadActive(); active.Profile != "server" || h.mac.HelperCalls() != nil {
				t.Errorf("use changed something after refusing: active %s, %q", active.Profile, h.mac.HelperCalls())
			}

			if _, _, err := h.run("use", tt.target, "--force"); err != nil {
				t.Errorf("use %s --force = %v", tt.target, err)
			}
		})
	}
}

func TestUse_InHerdrUnreadable(t *testing.T) {
	h := newHarness(t)
	h.installed("server")
	h.env["HC_TERMINAL_ID"] = "t1"
	h.failPS()

	if _, stderr, err := h.run("use", "laptop", "--debug"); err != nil || !strings.Contains(stderr, "the SSH connections can't be read") {
		t.Errorf("use --debug = %v, stderr %q; want it to say why it goes on", err, stderr)
	}
}

func TestUse_Errors(t *testing.T) {
	h := newHarness(t)

	if _, _, err := h.run("use", "server"); !errors.Is(err, state.ErrNotInstalled) {
		t.Errorf("use before install = %v", err)
	}

	h.installed("laptop")

	if _, _, err := h.run("use", "travel"); !errors.Is(err, config.ErrUnknownProfile) {
		t.Errorf("use travel = %v", err)
	}

	h.mac.HelperError = errors.New("sudo: a password is required")
	if _, _, err := h.run("use", "server"); err == nil || !strings.Contains(err.Error(), "sam install") {
		t.Errorf("use without the sudoers rule = %v", err)
	}

	if active, _, _ := h.store().LoadActive(); active.Profile != "laptop" {
		t.Errorf("a failed switch changed the active profile to %s", active.Profile)
	}
}

func TestProfiles(t *testing.T) {
	h := newHarness(t)
	h.installed("hybrid")
	h.writeConfig("profiles:\n  travel:\n    description: On the train\n")

	stdout, _, err := h.run("profiles")
	if err != nil {
		t.Fatal(err)
	}

	assertGolden(t, "profiles", stdout)

	stdout, _, err = h.run("profiles", "--json")
	if err != nil {
		t.Fatal(err)
	}

	var got []profileEntry
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatal(err)
	}

	want := []profileEntry{
		{Name: "hybrid", Description: config.Default().Profiles["hybrid"].Description, Active: true},
		{Name: "laptop", Description: config.Default().Profiles["laptop"].Description},
		{Name: "server", Description: config.Default().Profiles["server"].Description},
		{Name: "travel", Description: "On the train"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("profiles --json = %+v", got)
	}
}

// Completion of use offers the profiles, added ones too, and runs no check.
func TestUse_CompletesProfiles(t *testing.T) {
	h := newHarness(t)
	h.writeConfig("profiles:\n  travel:\n    description: On the train\n")

	stdout, stderr, err := h.run(cobra.ShellCompRequestCmd, "use", "")
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"hybrid\t", "laptop\t", "server\t", "travel\tOn the train"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("completion lacks %q:\n%s", want, stdout)
		}
	}

	if h.runner.Calls() != nil || strings.Contains(stderr, "warning") {
		t.Error("completion ran the check")
	}
}

func TestBaseSave(t *testing.T) {
	h := newHarness(t)
	h.installed("hybrid")
	h.mac.Set(func(st *mac.State) {
		st.Settings.Power[mac.Battery]["displaysleep"] = 9 // hybrid leaves it to the base
		st.Settings.SSH = false                            // hybrid sets it
	})

	stdout, stderr, err := h.run("base", "save")
	if err != nil || stderr != "" {
		t.Fatalf("base save: %v, stderr %q", err, stderr)
	}

	assertGolden(t, "base-save", strings.ReplaceAll(stdout, h.home, "$HOME"))

	base, _ := h.store().LoadBase()
	if base.Settings.Power[mac.Battery]["displaysleep"] != 9 || base.Settings.SSH {
		t.Errorf("base = %+v; want displaysleep taken, SSH left", base.Settings)
	}

	// Only the profile's setting differs now.
	_, stderr, _ = h.run("profiles")
	if strings.Count(stderr, "warning:") != 1 || !strings.Contains(stderr, "ssh is off, differs from profile hybrid") {
		t.Errorf("after base save: %q", stderr)
	}

	stdout, _, _ = h.run("base", "save")
	if !strings.HasPrefix(stdout, "Left ssh") || !strings.Contains(stdout, "Nothing to take") {
		t.Errorf("base save again = %q", stdout)
	}
}

func TestInstall_AppliesTheFallback(t *testing.T) {
	h := newHarness(t)
	h.writeConfig("fallback_profile: travel\nprofiles:\n  travel:\n    display_sleep_minutes: { battery: 1 }\n")

	if _, _, err := h.run("install"); err != nil {
		t.Fatal(err)
	}

	want := [][]string{{"pmset", "-b", "displaysleep", "1"}}
	if got := h.mac.HelperCalls(); !reflect.DeepEqual(got, want) {
		t.Errorf("install ran %q, want %q", got, want)
	}

	if _, diffs, _ := h.run("status", "--json"); strings.Contains(diffs, "warning") {
		t.Errorf("differences after install: %s", diffs)
	}
}
