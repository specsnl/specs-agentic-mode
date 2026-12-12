package claude_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/claude"
	"github.com/specsnl/specs-agentic-mode/internal/config"
)

func TestDir(t *testing.T) {
	env := map[string]string{"HOME": "/Users/me"}
	getenv := func(key string) string { return env[key] }

	if dir, err := claude.Dir(getenv); err != nil || dir != "/Users/me/.claude" {
		t.Errorf("Dir = %s, %v", dir, err)
	}

	env["CLAUDE_CONFIG_DIR"] = "/elsewhere"

	if dir, err := claude.Dir(getenv); err != nil || dir != "/elsewhere" {
		t.Errorf("Dir with CLAUDE_CONFIG_DIR = %s, %v", dir, err)
	}
}

func TestInstalled(t *testing.T) {
	dir := t.TempDir()

	if ids, err := claude.Installed(dir); ids != nil || err != nil {
		t.Errorf("Installed without the file = %v, %v", ids, err)
	}

	if err := os.MkdirAll(filepath.Join(dir, "plugins"), 0o755); err != nil {
		t.Fatal(err)
	}

	data := `{"version": 2, "plugins": {"crit@one": [{}], "other@two": [{}], "crit@two": [{}]}}`
	if err := os.WriteFile(filepath.Join(dir, "plugins", "installed_plugins.json"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}

	ids, err := claude.Installed(dir)
	if err != nil || !reflect.DeepEqual(ids, []string{"crit@one", "crit@two", "other@two"}) {
		t.Errorf("Installed = %v, %v", ids, err)
	}
}

func TestResolve(t *testing.T) {
	installed := []string{"crit@one", "crit@two", "critic@one", "other@two"}

	got := claude.Resolve(config.Claude{DisablePlugins: []string{"crit", "absent"}, EnablePlugins: []string{"x@three"}}, installed)
	want := claude.Plugins{"crit@one": false, "crit@two": false, "x@three": true}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("Resolve = %v, want %v", got, want)
	}

	if got := claude.Resolve(config.Claude{}, installed); len(got) != 0 {
		t.Errorf("Resolve of nothing = %v", got)
	}
}

func TestWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "claude-settings.json")
	p := claude.Plugins{"crit@one": false}

	if changed, err := claude.Write(path, p); !changed || err != nil {
		t.Fatalf("Write = %v, %v", changed, err)
	}

	data, err := os.ReadFile(path)
	if err != nil || string(data) != "{\n  \"enabledPlugins\": {\n    \"crit@one\": false\n  }\n}\n" {
		t.Errorf("the file = %q, %v", data, err)
	}

	if changed, err := claude.Write(path, p); changed || err != nil {
		t.Errorf("Write again = %v, %v; want unchanged", changed, err)
	}

	if got, err := claude.Read(path); err != nil || !claude.Same(got, p) {
		t.Errorf("Read = %v, %v", got, err)
	}

	// Nothing to turn off or on: no file, so claude runs with the user's own settings.
	if changed, err := claude.Write(path, claude.Plugins{}); !changed || err != nil {
		t.Fatalf("Write of nothing = %v, %v", changed, err)
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("the file is still there")
	}

	if got, err := claude.Read(path); got != nil || err != nil || !claude.Same(got, nil) {
		t.Errorf("Read of no file = %v, %v", got, err)
	}

	if changed, err := claude.Write(path, nil); changed || err != nil {
		t.Errorf("Write of nothing again = %v, %v", changed, err)
	}
}

func TestSame(t *testing.T) {
	p := claude.Plugins{"a@b": false}

	for _, tt := range []struct {
		live, want claude.Plugins
		same       bool
	}{
		{nil, nil, true},
		{nil, p, false},                         // missing
		{p, nil, false},                         // extra
		{claude.Plugins{"a@b": true}, p, false}, // different
		{claude.Plugins{"a@b": false}, p, true},
	} {
		if got := claude.Same(tt.live, tt.want); got != tt.same {
			t.Errorf("Same(%v, %v) = %v", tt.live, tt.want, got)
		}
	}
}

func TestPlugins_String(t *testing.T) {
	if got := (claude.Plugins{"b@m": true, "a@m": false}).String(); got != "a@m off, b@m on" {
		t.Errorf("String = %q", got)
	}

	if got := claude.Plugins(nil).String(); got != "none" {
		t.Errorf("String of none = %q", got)
	}
}
