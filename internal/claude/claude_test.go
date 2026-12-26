package claude_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/claude"
	"github.com/specsnl/specs-agentic-mode/internal/config"
	"github.com/specsnl/specs-agentic-mode/internal/state"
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

func on() json.RawMessage  { return json.RawMessage("true") }
func off() json.RawMessage { return json.RawMessage("false") }

func TestPlan(t *testing.T) {
	const crit = "crit@one"

	server := claude.Plugins{crit: false}
	versions := json.RawMessage(`["^1.0.0"]`)

	tests := []struct {
		name    string
		live    claude.Entries
		rec     claude.Record
		want    claude.Plugins
		changes claude.Changes
		applied claude.Plugins
		saved   claude.Entries
	}{
		{
			name: "turn off", live: claude.Entries{crit: on()}, want: server,
			changes: claude.Changes{crit: off()}, applied: server, saved: claude.Entries{crit: on()},
		},
		{
			name: "turn off a plugin without an entry", live: claude.Entries{}, want: server,
			changes: claude.Changes{crit: off()}, applied: server, saved: claude.Entries{crit: nil},
		},
		{
			name: "already off: nothing to change, but saved", live: claude.Entries{crit: off()}, want: server,
			changes: claude.Changes{}, applied: server, saved: claude.Entries{crit: off()},
		},
		{
			name: "put back on", live: claude.Entries{crit: off()},
			rec:     claude.Record{Applied: server, Saved: claude.Entries{crit: on()}},
			changes: claude.Changes{crit: on()}, applied: claude.Plugins{}, saved: claude.Entries{},
		},
		{
			name: "put back: no entry", live: claude.Entries{crit: off()},
			rec:     claude.Record{Applied: server, Saved: claude.Entries{crit: nil}},
			changes: claude.Changes{crit: nil}, applied: claude.Plugins{}, saved: claude.Entries{},
		},
		{
			name: "profile to profile keeps the first saved value", live: claude.Entries{crit: off()},
			rec:  claude.Record{Applied: server, Saved: claude.Entries{crit: on()}},
			want: claude.Plugins{crit: true}, changes: claude.Changes{crit: on()},
			applied: claude.Plugins{crit: true}, saved: claude.Entries{crit: on()},
		},
		{
			name: "changed by hand, then a profile that leaves it alone: kept", live: claude.Entries{crit: on()},
			rec:     claude.Record{Applied: server, Saved: claude.Entries{crit: nil}},
			changes: claude.Changes{}, applied: claude.Plugins{}, saved: claude.Entries{},
		},
		{
			name: "removed by hand, then a profile that leaves it alone: kept", live: claude.Entries{},
			rec:     claude.Record{Applied: server, Saved: claude.Entries{crit: on()}},
			changes: claude.Changes{}, applied: claude.Plugins{}, saved: claude.Entries{},
		},
		{
			name: "changed by hand, then the profile again: the hand value is saved", live: claude.Entries{crit: on()},
			rec:  claude.Record{Applied: server, Saved: claude.Entries{crit: nil}},
			want: server, changes: claude.Changes{crit: off()}, applied: server, saved: claude.Entries{crit: on()},
		},
		{
			name: "a list is saved", live: claude.Entries{crit: versions}, want: server,
			changes: claude.Changes{crit: off()}, applied: server, saved: claude.Entries{crit: versions},
		},
		{
			name: "a list put back", live: claude.Entries{crit: off()},
			rec:     claude.Record{Applied: server, Saved: claude.Entries{crit: versions}},
			changes: claude.Changes{crit: versions}, applied: claude.Plugins{}, saved: claude.Entries{},
		},
		{
			name: "a list set by hand, then a profile that leaves it alone: kept", live: claude.Entries{crit: versions},
			rec:     claude.Record{Applied: server, Saved: claude.Entries{crit: on()}},
			changes: claude.Changes{}, applied: claude.Plugins{}, saved: claude.Entries{},
		},
		{
			name: "nothing set, nothing wanted", live: claude.Entries{crit: on()},
			changes: claude.Changes{}, applied: claude.Plugins{}, saved: claude.Entries{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			changes, next := claude.Plan(tt.live, tt.rec, tt.want)

			if !reflect.DeepEqual(changes, tt.changes) {
				t.Errorf("changes = %s, want %s", changes, tt.changes)
			}

			if !reflect.DeepEqual(next.Applied, tt.applied) || !reflect.DeepEqual(next.Saved, tt.saved) {
				t.Errorf("record = %v %v, want %v %v", next.Applied, next.Saved, tt.applied, tt.saved)
			}
		})
	}
}

func TestChangesString(t *testing.T) {
	c := claude.Changes{"b@m": on(), "a@m": off(), "c@m": nil, "d@m": json.RawMessage("[\n  \"^1.0.0\"\n]")}
	if got := c.String(); got != `a@m off, b@m on, c@m not set, d@m ["^1.0.0"]` {
		t.Errorf("String = %q", got)
	}
}

// A record from v0.1.0 has no saved_raw.
func TestLoadRecord_V010(t *testing.T) {
	store := state.Store{Dir: t.TempDir()}

	data := `{
  "applied": {
    "a@m": false,
    "b@m": false,
    "c@m": true
  },
  "saved": {
    "a@m": true,
    "b@m": null,
    "c@m": false
  }
}
`
	if err := os.WriteFile(store.Path(state.ClaudeFile), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}

	rec, err := claude.LoadRecord(store)
	want := claude.Record{
		Applied: claude.Plugins{"a@m": false, "b@m": false, "c@m": true},
		Saved:   claude.Entries{"a@m": on(), "b@m": nil, "c@m": off()},
	}

	if err != nil || !reflect.DeepEqual(rec, want) {
		t.Fatalf("LoadRecord = %v, %v; want %v", rec, err, want)
	}

	if err := claude.SaveRecord(store, rec); err != nil {
		t.Fatal(err)
	}

	if got, _ := os.ReadFile(store.Path(state.ClaudeFile)); string(got) != data {
		t.Errorf("saved again =\n%s", got)
	}
}

func TestLoadRecord_InvalidRaw(t *testing.T) {
	store := state.Store{Dir: t.TempDir()}

	data := `{"applied": {"a@m": false}, "saved": {"a@m": null}, "saved_raw": {"a@m": "[1"}}`
	if err := os.WriteFile(store.Path(state.ClaudeFile), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := claude.LoadRecord(store); err == nil || !strings.Contains(err.Error(), "a@m isn't valid JSON") {
		t.Errorf("LoadRecord = %v, want an error about a@m", err)
	}
}
