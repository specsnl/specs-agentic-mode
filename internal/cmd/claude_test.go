package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/specsnl/specs-agentic-mode/internal/claude"
	"github.com/specsnl/specs-agentic-mode/internal/config"
	"github.com/specsnl/specs-agentic-mode/internal/infra"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/profile"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

// userSettings is the user's own Claude Code settings, the way Claude Code
// writes them.
const userSettings = `{
  "theme": "dark",
  "enabledPlugins": {
    "crit@example-market": true,
    "review@example-market": true
  }
}
`

// claudeSettings writes ~/.claude/settings.json and returns its path.
func (h *harness) claudeSettings(data string) string {
	h.t.Helper()

	path := filepath.Join(h.home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		h.t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		h.t.Fatal(err)
	}

	return path
}

func readFile(t *testing.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func TestUse_ClaudePlugins(t *testing.T) {
	h := newHarness(t)
	h.installPlugins("crit@example-market", "crit@other-market", "review@example-market")
	path := h.claudeSettings(userSettings)
	h.installed("laptop")

	stdout, stderr, err := h.run("use", "server")
	if err != nil || stderr != "" {
		t.Fatalf("use server: %v, stderr %q", err, stderr)
	}

	if !strings.Contains(stdout, "  claude plugins: crit@example-market off, crit@other-market off\n") ||
		!strings.Contains(stdout, "until /reload-plugins or a restart") {
		t.Errorf("stdout = %q", stdout)
	}

	if got := readFile(t, path); got != `{
  "theme": "dark",
  "enabledPlugins": {
    "crit@example-market": false,
    "review@example-market": true,
    "crit@other-market": false
  }
}
` {
		t.Errorf("the settings in server =\n%s", got)
	}

	// Nothing differs, so status lists them and nothing else.
	stdout, _, _ = h.run("status")
	if !strings.Contains(stdout, "Claude plugins:  crit@example-market off, crit@other-market off") ||
		!strings.Contains(stdout, "as expected") {
		t.Errorf("status = %s", stdout)
	}

	// hybrid keeps crit on: the entries go back to what they were.
	stdout, _, err = h.run("use", "hybrid")
	if err != nil || !strings.Contains(stdout, "claude plugins: crit@example-market on, crit@other-market not set") {
		t.Fatalf("use hybrid = %q, %v", stdout, err)
	}

	if got := readFile(t, path); got != userSettings {
		t.Errorf("the settings in hybrid =\n%s", got)
	}

	if stdout, _, _ = h.run("status"); !strings.Contains(stdout, "Claude plugins:  your own settings") {
		t.Errorf("status in hybrid = %s", stdout)
	}

	// Re-applying changes nothing, and says nothing about sessions.
	if stdout, _, _ = h.run("use", "hybrid"); strings.Contains(stdout, "sessions") {
		t.Errorf("use hybrid again = %q", stdout)
	}
}

// A plugin changed by hand while a profile is active is a difference, and the
// user's choice: it doesn't block a switch, and a profile that leaves the
// plugin alone keeps it.
func TestClaudePlugins_ChangedByHand(t *testing.T) {
	tests := []struct {
		name     string
		settings string
		want     string
	}{
		{
			"turned on", userSettings,
			"claude-plugins is crit@example-market on, differs from profile server (crit@example-market off)",
		},
		{
			"set to a list", listSettings,
			`claude-plugins is crit@example-market ["^1.0.0"], differs from profile server (crit@example-market off)`,
		},
		{
			"removed", "{\n  \"theme\": \"dark\"\n}\n",
			"claude-plugins is crit@example-market not set, differs from profile server (crit@example-market off)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.installPlugins("crit@example-market")
			path := h.claudeSettings(userSettings)
			h.installed("laptop")

			if _, _, err := h.run("use", "server"); err != nil {
				t.Fatal(err)
			}

			h.claudeSettings(tt.settings)

			_, stderr, err := h.run("use", "laptop")
			if err != nil || !strings.Contains(stderr, "warning: "+tt.want) {
				t.Errorf("use laptop = %v, stderr %q; want it to warn %q and switch", err, stderr, tt.want)
			}

			if got := readFile(t, path); got != tt.settings {
				t.Errorf("the change by hand is gone:\n%s", got)
			}

			if _, stderr, _ := h.run("profiles"); stderr != "" {
				t.Errorf("after switching: %q", stderr)
			}
		})
	}
}

// A settings file sam can't read is left alone; the switch still happens.
func TestClaudePlugins_InvalidSettings(t *testing.T) {
	h := newHarness(t)
	h.installPlugins("crit@example-market")
	path := h.claudeSettings("{\n  \"theme\": \"dark\",\n}\n")
	h.installed("laptop")

	_, stderr, err := h.run("use", "server")
	if err != nil || !strings.Contains(stderr, "warning: the Claude Code plugins are unchanged: ") {
		t.Errorf("use server = %v, stderr %q", err, stderr)
	}

	if got := readFile(t, path); got != "{\n  \"theme\": \"dark\",\n}\n" {
		t.Errorf("the settings = %q", got)
	}

	stdout, _, _ := h.run("status")
	if !strings.Contains(stdout, "aren't valid JSON") || !strings.Contains(stdout, "Profile:         server") {
		t.Errorf("status = %s", stdout)
	}
}

func TestUninstall_PutsBackPlugins(t *testing.T) {
	h := newHarness(t)
	h.installPlugins("crit@example-market")
	path := h.claudeSettings(userSettings)
	h.installed("laptop")

	if _, _, err := h.run("use", "server"); err != nil {
		t.Fatal(err)
	}

	stdout, _, err := h.run("uninstall")
	if err != nil || !strings.Contains(stdout, "Put back the Claude Code plugins: crit@example-market on\n") {
		t.Errorf("uninstall = %q, %v", stdout, err)
	}

	if got := readFile(t, path); got != userSettings {
		t.Errorf("the settings after uninstall =\n%s", got)
	}
}

// breakPlugins makes Claude Code's list of installed plugins invalid.
func (h *harness) breakPlugins() {
	h.t.Helper()

	path := filepath.Join(h.home, ".claude", "plugins", "installed_plugins.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

const pluginsWarning = "read the installed Claude Code plugins: "

// Without a readable list of installed plugins, a switch still sets the rest
// of the Mac, and leaves the plugins and sam's record of them alone.
func TestClaudePlugins_InvalidInstalled(t *testing.T) {
	h := newHarness(t)
	h.installPlugins("crit@example-market")
	path := h.claudeSettings(userSettings)
	h.installed("laptop")

	if _, _, err := h.run("use", "server"); err != nil {
		t.Fatal(err)
	}

	settings, record := readFile(t, path), readFile(t, h.store().Path(state.ClaudeFile))

	h.breakPlugins()

	_, stderr, err := h.run("use", "laptop")
	if err != nil || !strings.Contains(stderr, "warning: the Claude Code plugins are unchanged: "+pluginsWarning) {
		t.Errorf("use laptop = %v, stderr %q", err, stderr)
	}

	if h.mac.State().Settings.SSH {
		t.Error("SSH is still on in laptop")
	}

	if got := readFile(t, path); got != settings {
		t.Errorf("the settings changed:\n%s", got)
	}

	if got := readFile(t, h.store().Path(state.ClaudeFile)); got != record {
		t.Errorf("the record changed:\n%s", got)
	}

	stdout, _, err := h.run("status")
	if err != nil || !strings.Contains(stdout, "Profile:         laptop") ||
		strings.Count(stdout, "warning: "+pluginsWarning) != 1 {
		t.Errorf("status = %v\n%s", err, stdout)
	}

	h.installPlugins("crit@example-market")

	if _, stderr, err := h.run("use", "laptop"); err != nil || stderr != "warning: "+leftover+"\n" {
		t.Errorf("use laptop with the list back = %v, stderr %q", err, stderr)
	}

	if got := readFile(t, path); got != userSettings {
		t.Errorf("the settings with the list back =\n%s", got)
	}
}

// The watcher keeps checking, and doesn't take plugins it can't resolve for a
// difference.
func TestWatchEnv_InvalidInstalled(t *testing.T) {
	h := newHarness(t)
	h.installPlugins("crit@example-market")
	h.claudeSettings(userSettings)
	h.installed("server")
	h.breakPlugins()

	d := h.deps()
	root := newRootCmd(d)
	root.SetContext(t.Context())

	var stderr bytes.Buffer

	root.SetErr(&stderr)

	for range 2 {
		snap, err := (watchEnv{d: d, cmd: root}).Load(t.Context(), config.Default())
		if err != nil || snap.Active == nil || snap.Active.Profile != "server" || len(snap.Diffs) != 0 {
			t.Fatalf("Load = %+v, %v", snap, err)
		}
	}

	if stderr.Len() > 0 {
		t.Errorf("a check logs %q", stderr.String())
	}
}

// Putting the entries back doesn't need the list of installed plugins.
func TestUninstall_InvalidInstalled(t *testing.T) {
	h := newHarness(t)
	h.installPlugins("crit@example-market")
	path := h.claudeSettings(userSettings)
	h.installed("laptop")

	if _, _, err := h.run("use", "server"); err != nil {
		t.Fatal(err)
	}

	h.breakPlugins()

	stdout, stderr, err := h.run("uninstall")
	if err != nil || !strings.Contains(stdout, "Put back the Claude Code plugins: crit@example-market on\n") ||
		!strings.Contains(stderr, "warning: "+pluginsWarning) {
		t.Errorf("uninstall = %q, stderr %q, %v", stdout, stderr, err)
	}

	if got := readFile(t, path); got != userSettings {
		t.Errorf("the settings after uninstall =\n%s", got)
	}
}

// When either file can't be written, the warning is right that the plugins are
// unchanged, and the next switch sets them.
func TestUse_ClaudeWriteFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}

	for _, file := range []string{"settings.json", state.ClaudeFile} {
		t.Run(file, func(t *testing.T) {
			h := newHarness(t)
			h.installPlugins("crit@example-market")
			path := h.claudeSettings(userSettings)
			h.installed("laptop")

			// sam follows links in the path of the settings, like macOS's /var.
			written, err := filepath.EvalSymlinks(path)
			if err != nil {
				t.Fatal(err)
			}

			dir := filepath.Dir(path)
			if file == state.ClaudeFile {
				dir = h.store().Dir
				written = filepath.Join(dir, file)
			}

			h.holdLock().Unlock() // an earlier command made the file

			if err := os.Chmod(dir, 0o500); err != nil {
				t.Fatal(err)
			}

			// The active profile is in the state directory too, so that fails as well.
			_, stderr, err := h.run("use", "server")
			if (err != nil) != (file == state.ClaudeFile) ||
				!strings.Contains(stderr, "warning: the Claude Code plugins are unchanged: write "+written) {
				t.Errorf("use server = %v, stderr %q", err, stderr)
			}

			if got := readFile(t, path); got != userSettings {
				t.Errorf("the settings changed:\n%s", got)
			}

			if err := os.Chmod(dir, 0o700); err != nil {
				t.Fatal(err)
			}

			for _, name := range []string{"server", "laptop"} {
				if _, _, err := h.run("use", "--force", name); err != nil {
					t.Fatal(err)
				}
			}

			if got := readFile(t, path); got != userSettings {
				t.Errorf("the settings after a round trip =\n%s", got)
			}
		})
	}
}

// listSettings has an entry that is a list of versions.
const listSettings = `{
  "enabledPlugins": {
    "crit@example-market": [
      "^1.0.0"
    ]
  }
}
`

// An entry that isn't true or false comes back as it was, and what sam set
// keeps the format the chezmoi template in the docs reads.
func TestUse_ClaudePluginList(t *testing.T) {
	h := newHarness(t)
	h.installPlugins("crit@example-market")
	path := h.claudeSettings(listSettings)
	h.installed("laptop")

	if _, stderr, err := h.run("use", "server"); err != nil || stderr != "" {
		t.Fatalf("use server: %v, stderr %q", err, stderr)
	}

	if got := readFile(t, path); !strings.Contains(got, `"crit@example-market": false`) {
		t.Errorf("the settings in server =\n%s", got)
	}

	if got := readFile(t, h.store().Path(state.ClaudeFile)); !strings.HasPrefix(got, `{
  "applied": {
    "crit@example-market": false
  },
`) {
		t.Errorf("the record =\n%s", got)
	}

	stdout, _, err := h.run("use", "laptop")
	if err != nil || !strings.Contains(stdout, `claude plugins: crit@example-market ["^1.0.0"]`+"\n") {
		t.Errorf("use laptop = %q, %v", stdout, err)
	}

	if got := readFile(t, path); got != listSettings {
		t.Errorf("the settings back in laptop =\n%s", got)
	}
}

// leftover is crit still off in laptop, which leaves it alone.
const leftover = "claude-plugins is crit@example-market off, differs from profile laptop (crit@example-market on): " +
	"`sam use laptop` restores it, or change the config"

// wantDifferences checks the differences that status --json has.
func (h *harness) wantDifferences(want ...profile.Difference) {
	h.t.Helper()

	stdout, _, err := h.run("status", "--json")
	if err != nil {
		h.t.Fatal(err)
	}

	var st struct {
		Differences []profile.Difference `json:"differences"`
	}

	if err := json.Unmarshal([]byte(stdout), &st); err != nil {
		h.t.Fatal(err)
	}

	if !slices.Equal(st.Differences, want) {
		h.t.Errorf("differences = %+v, want %+v", st.Differences, want)
	}
}

// leaveCrit switches from server to laptop while Claude Code's settings or its
// list of plugins can't be read, so crit stays off, and makes the file
// readable again.
func (h *harness) leaveCrit(file string) {
	h.t.Helper()

	h.installPlugins("crit@example-market")
	path := h.claudeSettings(userSettings)
	h.installed("laptop")

	if _, _, err := h.run("use", "server"); err != nil {
		h.t.Fatal(err)
	}

	settings, warning := readFile(h.t, path), pluginsWarning

	if file == "settings.json" {
		h.claudeSettings("{")

		warning = "aren't valid JSON"
	} else {
		h.breakPlugins()
	}

	if _, stderr, err := h.run("use", "laptop"); err != nil || !strings.Contains(stderr, "the Claude Code plugins are unchanged") {
		h.t.Fatalf("use laptop = %v, stderr %q", err, stderr)
	}

	// Only the warning about the file, as long as it can't be read.
	_, stderr, _ := h.run("profiles")
	if strings.Count(stderr, "warning: ") != 1 || !strings.Contains(stderr, warning) {
		h.t.Errorf("profiles with a broken %s: stderr %q", file, stderr)
	}

	h.wantDifferences()

	h.claudeSettings(settings)
	h.installPlugins("crit@example-market")
}

// An entry a switch couldn't put back is a difference until the profile is
// used again, or until another one is.
func TestClaudePlugins_Leftover(t *testing.T) {
	for _, file := range []string{"settings.json", "installed_plugins.json"} {
		for _, target := range []string{"laptop", "hybrid"} {
			t.Run(file+", then "+target, func(t *testing.T) {
				h := newHarness(t)
				h.leaveCrit(file)

				if stdout, _, _ := h.run("status"); !strings.Contains(stdout, "Differences:\n  - "+leftover+"\n") {
					t.Errorf("status = %s", stdout)
				}

				h.wantDifferences(profile.Difference{
					Kind: profile.KindProfile, Setting: profile.Claude, Profile: "laptop",
					Live: "crit@example-market off", Expected: "crit@example-market on",
				})

				if _, stderr, _ := h.run("profiles"); stderr != "warning: "+leftover+"\n" {
					t.Errorf("profiles: stderr %q", stderr)
				}

				stdout, _, err := h.run("use", target)
				if err != nil || !strings.Contains(stdout, "  claude plugins: crit@example-market on\n") {
					t.Errorf("use %s = %q, %v", target, stdout, err)
				}

				if got := readFile(t, filepath.Join(h.home, ".claude", "settings.json")); got != userSettings {
					t.Errorf("the settings =\n%s", got)
				}

				h.wantDifferences()
			})
		}
	}
}

// What a leftover entry is by now, or was before sam set it, decides whether
// there is anything to put back.
func TestClaudePlugins_LeftoverValues(t *testing.T) {
	const crit = "crit@example-market"

	on, off := json.RawMessage("true"), json.RawMessage("false")
	entry := func(v json.RawMessage) string { return fmt.Sprintf(`{"enabledPlugins": {%q: %s}}`, crit, v) }

	tests := []struct {
		name     string
		live     string
		rec      claude.Record
		expected string
		liveNow  string
	}{
		{"changed by hand", entry(on), claude.Record{Saved: claude.Entries{crit: nil}}, "", ""},
		{"removed by hand", "{}", claude.Record{Saved: claude.Entries{crit: on}}, "", ""},
		{"off before too", entry(off), claude.Record{Saved: claude.Entries{crit: off}}, "", ""},
		{"no entry before", entry(off), claude.Record{Saved: claude.Entries{crit: nil}}, "not set", "off"},
		{
			"a list before", entry(off),
			claude.Record{Saved: claude.Entries{crit: json.RawMessage(`["^1.0.0"]`)}},
			`["^1.0.0"]`, "off",
		},
		// A switch that stopped halfway, from a profile with crit on to one with
		// it off: before and after it wrote the settings.
		{
			"stopped before the settings", entry(on),
			claude.Record{Saved: claude.Entries{crit: nil}, Previous: claude.Plugins{crit: true}},
			"not set", "on",
		},
		{
			"stopped after the settings", entry(off),
			claude.Record{Saved: claude.Entries{crit: nil}, Previous: claude.Plugins{crit: true}},
			"not set", "off",
		},
		{
			"stopped before the settings, and on before", entry(on),
			claude.Record{Saved: claude.Entries{crit: on}, Previous: claude.Plugins{crit: true}},
			"", "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.installPlugins(crit)
			h.claudeSettings(tt.live)
			h.installed("laptop")

			tt.rec.Applied = claude.Plugins{crit: false}
			if err := claude.SaveRecord(h.store(), tt.rec); err != nil {
				t.Fatal(err)
			}

			var want []profile.Difference
			if tt.expected != "" {
				want = append(want, profile.Difference{
					Kind: profile.KindProfile, Setting: profile.Claude, Profile: "laptop",
					Live: crit + " " + tt.liveNow, Expected: crit + " " + tt.expected,
				})
			}

			h.wantDifferences(want...)

			if _, _, err := h.run("use", "laptop"); err != nil {
				t.Fatal(err)
			}

			h.wantDifferences()
		})
	}
}

// The entry of a plugin that server turned off, and that was uninstalled since,
// isn't left over from another profile. In laptop it would be.
func TestClaudePlugins_Uninstalled(t *testing.T) {
	h := newHarness(t)
	h.installPlugins("crit@example-market")
	path := h.claudeSettings(userSettings)
	h.installed("laptop")

	if _, _, err := h.run("use", "server"); err != nil {
		t.Fatal(err)
	}

	server := readFile(t, path)

	h.installPlugins()
	h.wantDifferences()

	// Claude Code removed the entry too.
	h.claudeSettings("{}")
	h.wantDifferences()

	// Installed again, it's a plugin server turns off.
	h.installPlugins("crit@example-market")
	h.wantDifferences(profile.Difference{
		Kind: profile.KindProfile, Setting: profile.Claude, Profile: "server",
		Live: "crit@example-market not set", Expected: "crit@example-market off",
	})

	h.claudeSettings(server)
	h.installPlugins()

	for _, name := range []string{"server", "laptop"} {
		if _, stderr, err := h.run("use", name); err != nil || stderr != "" {
			t.Errorf("use %s = %v, stderr %q", name, err, stderr)
		}

		h.wantDifferences()
	}

	if got := readFile(t, path); got != userSettings {
		t.Errorf("the settings in laptop =\n%s", got)
	}
}

// Uninstalling a plugin doesn't hide what another profile left.
func TestClaudePlugins_LeftoverUninstalled(t *testing.T) {
	h := newHarness(t)
	h.leaveCrit("settings.json")
	h.installPlugins()

	if _, stderr, _ := h.run("profiles"); stderr != "warning: "+leftover+"\n" {
		t.Errorf("profiles: stderr %q", stderr)
	}

	if _, _, err := h.run("use", "laptop"); err != nil {
		t.Fatal(err)
	}

	h.wantDifferences()
}

// Without an active profile there is none to use again, and after uninstall
// nothing is left.
func TestClaudePlugins_LeftoverWithoutProfile(t *testing.T) {
	h := newHarness(t)
	h.leaveCrit("settings.json")

	active := h.store().Path(state.ActiveFile)
	data := readFile(t, active)

	if err := os.Remove(active); err != nil {
		t.Fatal(err)
	}

	h.wantDifferences()

	if err := os.WriteFile(active, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, _, err := h.run("uninstall"); err != nil {
		t.Fatal(err)
	}

	if got := readFile(t, filepath.Join(h.home, ".claude", "settings.json")); got != userSettings {
		t.Errorf("the settings after uninstall =\n%s", got)
	}

	h.wantDifferences()
}

// After an automatic switch that left the entry, the watcher tells once the
// settings are readable again.
func TestWatch_ClaudeLeftover(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.writeConfig("profiles:\n  server:\n    power_cut: null\n    low_battery: { min_battery_percent: 50, switch_to: laptop }\n")
		h.installPlugins("crit@example-market")
		path := h.claudeSettings(userSettings)
		h.installed("laptop")

		if _, stderr, err := h.run("use", "server"); err != nil || stderr != "" {
			t.Fatalf("use server = %v, stderr %q", err, stderr)
		}

		server := readFile(t, path)

		notified := func() int {
			var n int

			for _, c := range h.runner.Calls() {
				if strings.Contains(c.Command.String(), "The live settings differ from laptop: see sam status.") {
					n++
				}
			}

			return n
		}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		h.stream = func(ctx context.Context, _ infra.Command, _ func(string)) error {
			defer cancel()

			h.claudeSettings("{")
			h.mac.Set(func(st *mac.State) {
				st.Supply = mac.Supply{Source: mac.Battery, BatteryPercent: new(40)}
			})
			time.Sleep(3 * time.Minute)

			if active, _, err := h.store().LoadActive(); err != nil || active.Profile != "laptop" {
				t.Errorf("the active profile = %+v, %v; want laptop", active, err)
			}

			if n := notified(); n != 0 {
				t.Errorf("notified %d times with settings it can't read", n)
			}

			h.claudeSettings(server)
			time.Sleep(3 * time.Minute)

			return nil
		}

		_, stderr, err := h.runContext(ctx, "watch")
		if err != nil {
			t.Fatal(err)
		}

		if n := strings.Count(stderr, "the live settings differ:\n  "+leftover+"\n"); n != 1 || notified() != 1 {
			t.Errorf("logged %d times and notified %d times, want once:\n%s", n, notified(), stderr)
		}
	})
}
