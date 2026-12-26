package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/config"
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

	if _, stderr, err := h.run("use", "laptop"); err != nil || stderr != "" {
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
