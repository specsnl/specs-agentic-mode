package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/specsnl/specs-agentic-mode/internal/helper"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/profile"
)

func TestStatus_NotInstalled(t *testing.T) {
	h := newHarness(t)

	stdout, stderr, err := h.run("status")
	if err != nil || stderr != "" {
		t.Fatalf("status: %v, stderr %q", err, stderr)
	}

	assertGolden(t, "status-not-installed", stdout)
}

func TestStatus_Server(t *testing.T) {
	h := newHarness(t)
	h.installed("server")
	h.mac.Set(func(st *mac.State) { st.Lid.Closed = true })

	stdout, stderr, err := h.run("status")
	if err != nil || stderr != "" {
		t.Fatalf("status: %v, stderr %q", err, stderr)
	}

	assertGolden(t, "status-server", stdout)
}

func TestStatus_Differences(t *testing.T) {
	h := newHarness(t)
	h.installed("hybrid")
	h.writeConfig("profiles:\n  hybrid:\n    ssh: false\n")
	h.mac.Set(func(st *mac.State) {
		st.Settings.Power[mac.Battery]["displaysleep"] = 7 // hybrid doesn't set it
		st.Settings.Power[mac.Power]["sleep"] = 30         // hybrid sets it
	})

	stdout, stderr, err := h.run("status")
	if err != nil {
		t.Fatalf("status: %v", err)
	}

	// The text lists them itself; the check before the command doesn't repeat them.
	if stderr != "" {
		t.Errorf("stderr = %q, want nothing", stderr)
	}

	assertGolden(t, "status-differences", stdout)
}

func TestStatus_JSON(t *testing.T) {
	h := newHarness(t)
	h.installed("hybrid")
	h.mac.Set(func(st *mac.State) { st.Settings.SSH = false })

	stdout, stderr, err := h.run("status", "--json")
	if err != nil {
		t.Fatalf("status --json: %v", err)
	}

	var got status
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, stdout)
	}

	if !got.Installed || got.Profile.Name != "hybrid" || got.Helper.Version != helper.Version || got.Base == nil ||
		got.Switches.LowBattery == nil || got.Switches.Away != nil {
		t.Errorf("status = %+v", got)
	}

	want := profile.Difference{Kind: profile.KindProfile, Setting: "ssh", Live: "off", Expected: "on", Profile: "hybrid"}
	if len(got.Differences) != 1 || got.Differences[0] != want {
		t.Errorf("differences = %+v, want %+v", got.Differences, want)
	}

	// And on stderr, for whoever reads the terminal.
	if !strings.Contains(stderr, "warning: ssh is off, differs from profile hybrid") {
		t.Errorf("stderr = %q", stderr)
	}

	assertGolden(t, "status-json", strings.ReplaceAll(stdout, h.home, "$HOME"))
}

// Every command checks first and warns on stderr; status, help, completion and
// version don't.
func TestCheck_BeforeEveryCommand(t *testing.T) {
	h := newHarness(t)
	h.installed("laptop")
	h.mac.Set(func(st *mac.State) { st.Settings.Power[mac.Power]["displaysleep"] = 3 })

	root := newRootCmd(deps{})
	child := &cobra.Command{Use: "child"}
	root.AddCommand(child)

	if !checks(child) || checks(root) {
		t.Fatal("checks is wrong about a plain command or the root")
	}

	for _, args := range [][]string{{"version"}, {"--version"}, {"help"}, {"completion", "zsh"}, {"status", "--json"}} {
		_, stderr, err := h.run(args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}

		if got := strings.Count(stderr, "warning:"); got > 1 {
			t.Errorf("%v warns %d times: %q", args, got, stderr)
		}

		if args[0] != "status" && stderr != "" {
			t.Errorf("%v checked: %q", args, stderr)
		}
	}
}

func TestStatus_AwayWithoutAdapterWarns(t *testing.T) {
	h := newHarness(t)
	h.installed("server")

	stdout, _, err := h.run("status", "--json")
	if err != nil {
		t.Fatal(err)
	}

	var got status
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatal(err)
	}

	if len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], "profiles.server.away.adapter_mac") {
		t.Errorf("warnings = %q", got.Warnings)
	}
}

func TestStatus_InvalidConfig(t *testing.T) {
	h := newHarness(t)
	h.writeConfig("profiles:\n  server:\n    idle: never\n")

	if _, _, err := h.run("status"); err == nil || !strings.Contains(err.Error(), "idle") {
		t.Errorf("status with an invalid config = %v, want the config error", err)
	}
}

// A switch without a switch_to shows where it goes: fallback_profile.
func TestStatus_SwitchToTheFallback(t *testing.T) {
	h := newHarness(t)
	h.writeConfig("fallback_profile: hybrid\nprofiles:\n  office:\n    low_battery: { min_battery_percent: 50 }\n")
	h.installed("laptop")

	if _, _, err := h.run("use", "office"); err != nil {
		t.Fatal(err)
	}

	stdout, _, err := h.run("status")
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(stdout, "low_battery:  to hybrid below 50%") {
		t.Errorf("status doesn't show the fallback:\n%s", stdout)
	}

	shown, _, err := h.run("config", "show")
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(shown, "      switch_to: hybrid\n") {
		t.Errorf("config show doesn't show the fallback:\n%s", shown)
	}
}

// status shows the router the Mac is on, and the active profile's networks.
func TestStatus_Network(t *testing.T) {
	h := newHarness(t)
	h.writeConfig("profiles:\n  laptop:\n    network:\n" +
		"      - { gateway_mac: \"00:00:5E:00:53:01\", switch_to: hybrid }\n" +
		"      - { gateway_mac: \"00:00:5e:00:53:02\", switch_to: server }\n")
	h.installed("laptop")
	h.mac.Gateways = []mac.Gateway{
		{IP: "192.0.2.1", Device: "en13", MAC: "00:00:5e:00:53:01"},
		{IP: "192.0.2.1", Device: "en0", MAC: "00:00:5e:00:53:01"},
	}

	stdout, _, err := h.run("status")
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"Network:         router 00:00:5e:00:53:01 (en13, en0)\n",
		"  network:      to hybrid on joining 00:00:5e:00:53:01\n                to server on joining 00:00:5e:00:53:02\n",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("status has no %q:\n%s", want, stdout)
		}
	}
}
