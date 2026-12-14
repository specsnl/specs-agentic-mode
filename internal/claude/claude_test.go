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

func on() *bool  { return new(true) }
func off() *bool { return new(false) }

func TestPlan(t *testing.T) {
	const crit = "crit@one"

	server := claude.Plugins{crit: false}

	tests := []struct {
		name    string
		live    claude.Plugins
		rec     claude.Record
		want    claude.Plugins
		changes claude.Changes
		applied claude.Plugins
		saved   map[string]*bool
	}{
		{
			name: "turn off", live: claude.Plugins{crit: true}, want: server,
			changes: claude.Changes{crit: off()}, applied: server, saved: map[string]*bool{crit: on()},
		},
		{
			name: "turn off a plugin without an entry", live: claude.Plugins{}, want: server,
			changes: claude.Changes{crit: off()}, applied: server, saved: map[string]*bool{crit: nil},
		},
		{
			name: "already off: nothing to change, but saved", live: claude.Plugins{crit: false}, want: server,
			changes: claude.Changes{}, applied: server, saved: map[string]*bool{crit: off()},
		},
		{
			name: "put back on", live: claude.Plugins{crit: false},
			rec:     claude.Record{Applied: server, Saved: map[string]*bool{crit: on()}},
			changes: claude.Changes{crit: on()}, applied: claude.Plugins{}, saved: map[string]*bool{},
		},
		{
			name: "put back: no entry", live: claude.Plugins{crit: false},
			rec:     claude.Record{Applied: server, Saved: map[string]*bool{crit: nil}},
			changes: claude.Changes{crit: nil}, applied: claude.Plugins{}, saved: map[string]*bool{},
		},
		{
			name: "profile to profile keeps the first saved value", live: claude.Plugins{crit: false},
			rec:  claude.Record{Applied: server, Saved: map[string]*bool{crit: on()}},
			want: claude.Plugins{crit: true}, changes: claude.Changes{crit: on()},
			applied: claude.Plugins{crit: true}, saved: map[string]*bool{crit: on()},
		},
		{
			name: "changed by hand, then a profile that leaves it alone: kept", live: claude.Plugins{crit: true},
			rec:     claude.Record{Applied: server, Saved: map[string]*bool{crit: nil}},
			changes: claude.Changes{}, applied: claude.Plugins{}, saved: map[string]*bool{},
		},
		{
			name: "removed by hand, then a profile that leaves it alone: kept", live: claude.Plugins{},
			rec:     claude.Record{Applied: server, Saved: map[string]*bool{crit: on()}},
			changes: claude.Changes{}, applied: claude.Plugins{}, saved: map[string]*bool{},
		},
		{
			name: "changed by hand, then the profile again: the hand value is saved", live: claude.Plugins{crit: true},
			rec:  claude.Record{Applied: server, Saved: map[string]*bool{crit: nil}},
			want: server, changes: claude.Changes{crit: off()}, applied: server, saved: map[string]*bool{crit: on()},
		},
		{
			name: "nothing set, nothing wanted", live: claude.Plugins{crit: true},
			changes: claude.Changes{}, applied: claude.Plugins{}, saved: map[string]*bool{},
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
	c := claude.Changes{"b@m": on(), "a@m": off(), "c@m": nil}
	if got := c.String(); got != "a@m off, b@m on, c@m not set" {
		t.Errorf("String = %q", got)
	}
}
