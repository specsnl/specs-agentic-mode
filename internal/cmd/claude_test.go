package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
