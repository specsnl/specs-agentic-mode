package cmd

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/claude"
)

func TestUse_ClaudePlugins(t *testing.T) {
	h := newHarness(t)
	h.installPlugins("crit@example-market", "crit@other-market", "review@example-market")
	h.installed("laptop")

	path := claude.Path(h.store())

	stdout, stderr, err := h.run("use", "server")
	if err != nil || stderr != "" {
		t.Fatalf("use server: %v, stderr %q", err, stderr)
	}

	if !strings.Contains(stdout, "  claude plugins: crit@example-market off, crit@other-market off\n") ||
		!strings.Contains(stdout, "running sessions keep theirs") {
		t.Errorf("stdout = %q", stdout)
	}

	data, err := os.ReadFile(path)
	if err != nil || string(data) != `{
  "enabledPlugins": {
    "crit@example-market": false,
    "crit@other-market": false
  }
}
` {
		t.Errorf("the settings file = %s, %v", data, err)
	}

	// Nothing differs, so status lists it and nothing else.
	stdout, _, _ = h.run("status")
	if !strings.Contains(stdout, "Claude plugins:  crit@example-market off, crit@other-market off") ||
		!strings.Contains(stdout, "as expected") {
		t.Errorf("status = %s", stdout)
	}

	// hybrid keeps crit on: no file, so new sessions get the user's own settings.
	stdout, _, err = h.run("use", "hybrid")
	if err != nil || !strings.Contains(stdout, "claude plugins: none") {
		t.Fatalf("use hybrid = %q, %v", stdout, err)
	}

	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Error("the settings file is still there in hybrid")
	}

	// Re-applying writes nothing, and says nothing about sessions.
	stdout, _, _ = h.run("use", "hybrid")
	if strings.Contains(stdout, "sessions") {
		t.Errorf("use hybrid again = %q", stdout)
	}
}

// A missing, extra or different file is a difference from the profile; it
// doesn't block a switch, since the file is sam's own.
func TestClaudeSettings_Differences(t *testing.T) {
	tests := []struct {
		name   string
		active string
		change func(path string) error
		want   string
	}{
		{
			"missing", "server", os.Remove,
			"claude-plugins is none, differs from profile server (crit@example-market off)",
		},
		{
			"extra", "hybrid",
			func(path string) error {
				return os.WriteFile(path, []byte(`{"enabledPlugins": {"x@y": false}}`), 0o600)
			},
			"claude-plugins is x@y off, differs from profile hybrid (none)",
		},
		{
			"different", "server",
			func(path string) error {
				return os.WriteFile(path, []byte(`{"enabledPlugins": {"crit@example-market": true}}`), 0o600)
			},
			"claude-plugins is crit@example-market on, differs from profile server (crit@example-market off)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.installPlugins("crit@example-market")
			h.installed("laptop")

			if _, _, err := h.run("use", tt.active); err != nil {
				t.Fatal(err)
			}

			if err := tt.change(claude.Path(h.store())); err != nil {
				t.Fatal(err)
			}

			_, stderr, err := h.run("use", "laptop")
			if err != nil || !strings.Contains(stderr, "warning: "+tt.want) {
				t.Errorf("use laptop = %v, stderr %q; want it to warn %q and switch", err, stderr, tt.want)
			}

			if _, stderr, _ := h.run("profiles"); stderr != "" {
				t.Errorf("after switching: %q", stderr)
			}
		})
	}
}
