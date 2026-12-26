package claude_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/claude"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

// settings is a settings file the way Claude Code writes it.
const settings = `{
  "$schema": "https://json.schemastore.org/claude-code-settings.json",
  "permissions": {
    "allow": ["Bash(task test)"]
  },
  "enabledPlugins": {
    "review@one": true,
    "crit@one": true,
    "broken@one": "yes"
  },
  "theme": "dark"
}
`

func TestApply(t *testing.T) {
	tests := []struct {
		name    string
		file    string
		changes claude.Changes
		want    string
	}{
		{
			"set and remove in place, add at the end", settings,
			claude.Changes{"crit@one": off(), "review@one": nil, "new@two": on()},
			`{
  "$schema": "https://json.schemastore.org/claude-code-settings.json",
  "permissions": {
    "allow": ["Bash(task test)"]
  },
  "enabledPlugins": {
    "crit@one": false,
    "broken@one": "yes",
    "new@two": true
  },
  "theme": "dark"
}
`,
		},
		{
			"no enabledPlugins", "{\n\t\"theme\": \"dark\"\n}\n",
			claude.Changes{"crit@one": off()},
			"{\n\t\"theme\": \"dark\",\n\t\"enabledPlugins\": {\n\t\t\"crit@one\": false\n\t}\n}\n",
		},
		{
			"an empty object", "{}",
			claude.Changes{"crit@one": off()},
			"{\n  \"enabledPlugins\": {\n    \"crit@one\": false\n  }\n}\n",
		},
		{
			"the last entry removed", "{\n  \"enabledPlugins\": {\n    \"crit@one\": false\n  }\n}\n",
			claude.Changes{"crit@one": nil},
			"{\n  \"enabledPlugins\": {}\n}\n",
		},
		{
			"on one line", `{"theme":"dark","enabledPlugins":{"crit@one":true}}`,
			claude.Changes{"crit@one": off()},
			"{\"theme\":\"dark\",\"enabledPlugins\":{\n    \"crit@one\": false\n  }}\n",
		},
		{
			"nothing to remove", "{\n  \"theme\": \"dark\"\n}\n",
			claude.Changes{"crit@one": nil},
			"{\n  \"theme\": \"dark\"\n}\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			if err := os.WriteFile(path, []byte(tt.file), 0o644); err != nil {
				t.Fatal(err)
			}

			if err := claude.Apply(path, tt.changes); err != nil {
				t.Fatal(err)
			}

			if data, _ := os.ReadFile(path); string(data) != tt.want {
				t.Errorf("the file =\n%s\nwant\n%s", data, tt.want)
			}

			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o644 {
				t.Errorf("mode = %v, %v; want it kept", info.Mode(), err)
			}
		})
	}
}

func TestApply_NoFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "claude", "settings.json")

	if err := claude.Apply(path, claude.Changes{"crit@one": off()}); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil || string(data) != "{\n  \"enabledPlugins\": {\n    \"crit@one\": false\n  }\n}\n" {
		t.Errorf("the file = %q, %v", data, err)
	}
}

// A file a dotfiles tool links stays a link, and its target changes.
func TestApply_Symlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "dotfiles-settings.json")
	link := filepath.Join(dir, "settings.json")

	if err := os.WriteFile(target, []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	if err := claude.Apply(link, claude.Changes{"crit@one": off()}); err != nil {
		t.Fatal(err)
	}

	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is no link any more: %v", err)
	}

	if live, err := claude.ReadSettings(target); err != nil || string(live["crit@one"]) != "false" {
		t.Errorf("the target = %v, %v", live, err)
	}
}

func TestApply_Invalid(t *testing.T) {
	for _, file := range []string{"{", "[]", `{"a": 1} {}`, `{"enabledPlugins": []}`, "{\"a\": 1,}"} {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}

		if err := claude.Apply(path, claude.Changes{"crit@one": off()}); !errors.Is(err, claude.ErrSettings) {
			t.Errorf("Apply on %q = %v, want ErrSettings", file, err)
		}

		if data, _ := os.ReadFile(path); string(data) != file {
			t.Errorf("Apply changed the invalid %q", file)
		}

		if _, err := claude.ReadSettings(path); !errors.Is(err, claude.ErrSettings) {
			t.Errorf("ReadSettings on %q = %v, want ErrSettings", file, err)
		}
	}
}

func TestReadSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")

	if live, err := claude.ReadSettings(path); err != nil || len(live) != 0 {
		t.Errorf("ReadSettings without a file = %v, %v", live, err)
	}

	if err := os.WriteFile(path, []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}

	live, err := claude.ReadSettings(path)
	if want := (claude.Entries{
		"review@one": on(), "crit@one": on(), "broken@one": json.RawMessage(`"yes"`),
	}); err != nil || !reflect.DeepEqual(live, want) {
		t.Errorf("ReadSettings = %v, %v; want %v", live, err, want)
	}
}

// Any value comes back byte for byte: a list over several lines, characters
// that encoding would escape, and null, which isn't the same as no entry.
func TestSwitch_RoundTripRaw(t *testing.T) {
	for _, value := range []string{
		"[\n      \"^1.0.0\",\n      \">=2 <3 & é\"\n    ]", `["^1.0.0"]`, `{"b": 1.0, "a": [ ]}`, `"true"`, "null", "1e2",
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, "settings.json")
		store := state.Store{Dir: filepath.Join(dir, "state")}
		file := "{\n  \"enabledPlugins\": {\n    \"crit@one\": " + value + ",\n    \"other@one\": true\n  }\n}\n"

		if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}

		// Off, on, and back: the record is read and written again in between.
		for _, want := range []claude.Plugins{{"crit@one": false}, {"crit@one": true}, nil} {
			if _, err := claude.Switch(path, store, want); err != nil {
				t.Fatal(err)
			}
		}

		if data, _ := os.ReadFile(path); string(data) != file {
			t.Errorf("the file after the round trip =\n%s\nwant\n%s", data, file)
		}
	}
}

// laptop to server and back leaves the file as it was, byte for byte.
func TestSwitch_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	store := state.Store{Dir: filepath.Join(dir, "state")}

	if err := os.WriteFile(path, []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}

	changes, err := claude.Switch(path, store, claude.Plugins{"crit@one": false, "absent@one": false})
	if err != nil || changes.String() != "absent@one off, crit@one off" {
		t.Fatalf("Switch to server = %s, %v", changes, err)
	}

	rec, err := claude.LoadRecord(store)
	if err != nil || rec.Applied.String() != "absent@one off, crit@one off" {
		t.Errorf("the record = %v, %v", rec, err)
	}

	changes, err = claude.Switch(path, store, nil)
	if err != nil || changes.String() != "absent@one not set, crit@one on" {
		t.Fatalf("Switch to laptop = %s, %v", changes, err)
	}

	if data, _ := os.ReadFile(path); string(data) != settings {
		t.Errorf("the file after the round trip =\n%s", data)
	}

	if _, err := os.Stat(store.Path(state.ClaudeFile)); !errors.Is(err, os.ErrNotExist) {
		t.Error("the record is still there with nothing set")
	}
}
