package claude

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/state"
)

const crit = "crit@one"

// switchFiles writes a settings file with these entries, and returns its path
// and a state directory.
func switchFiles(t *testing.T, user Plugins) (string, state.Store) {
	t.Helper()

	dir := t.TempDir()
	path := filepath.Join(dir, "claude", "settings.json")

	changes := Changes{}
	for id := range user {
		changes[id] = value(user, id)
	}

	if err := Apply(path, changes); err != nil {
		t.Fatal(err)
	}

	return path, state.Store{Dir: filepath.Join(dir, "state")}
}

func live(t *testing.T, path string) Plugins {
	t.Helper()

	p, err := ReadSettings(path)
	if err != nil {
		t.Fatal(err)
	}

	return p
}

// readOnly makes files in dir impossible to write until the function it
// returns is called.
func readOnly(t *testing.T, dir string) func() {
	t.Helper()

	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}

	chmod := func(mode os.FileMode) {
		if err := os.Chmod(dir, mode); err != nil {
			t.Fatal(err)
		}
	}

	chmod(0o500)
	t.Cleanup(func() { chmod(0o700) })

	return func() { chmod(0o700) }
}

// killed runs a switch that stops at the write of the settings, before or
// after it, the way a killed sam does: nothing after it runs.
func killed(t *testing.T, path string, store state.Store, want Plugins, after bool) {
	t.Helper()

	defer func() { _ = recover() }()

	_, err := switchWith(path, store, want, func(path string, changes Changes) error {
		if after {
			if err := Apply(path, changes); err != nil {
				t.Error(err)
			}
		}

		panic("killed")
	})
	if err != nil {
		t.Error(err)
	}
}

// Whatever two profiles want, and wherever a switch from the one to the other
// is killed, the user's own entry is back once a profile leaves it alone.
func TestSwitch_Killed(t *testing.T) {
	entries := []Plugins{{}, {crit: true}, {crit: false}}

	for _, user := range entries {
		for _, from := range entries {
			for _, to := range entries {
				for _, next := range entries {
					for _, after := range []bool{false, true} {
						t.Run(fmt.Sprintf("user %s, from %s to %s, then %s, after %v", user, from, to, next, after), func(t *testing.T) {
							path, store := switchFiles(t, user)

							if _, err := Switch(path, store, from); err != nil {
								t.Fatal(err)
							}

							killed(t, path, store, to, after)

							// Twice, so a switch killed after a killed one counts too.
							killed(t, path, store, from, after)

							if _, err := Switch(path, store, next); err != nil {
								t.Fatal(err)
							}

							want := next
							if len(next) == 0 {
								want = user
							}

							if got := live(t, path); !reflect.DeepEqual(got, want) {
								t.Errorf("entries = %s, want %s", got, want)
							}

							if _, err := Switch(path, store, nil); err != nil {
								t.Fatal(err)
							}

							if got := live(t, path); !reflect.DeepEqual(got, user) {
								t.Errorf("entries at the end = %s, want the user's %s", got, user)
							}
						})
					}
				}
			}
		}
	}
}

// A change by hand after a killed switch stays, as it does without one.
func TestSwitch_KilledThenChangedByHand(t *testing.T) {
	for _, after := range []bool{false, true} {
		path, store := switchFiles(t, Plugins{crit: true})

		if _, err := Switch(path, store, Plugins{crit: false}); err != nil {
			t.Fatal(err)
		}

		killed(t, path, store, Plugins{crit: true}, after)

		if err := Apply(path, Changes{crit: nil}); err != nil {
			t.Fatal(err)
		}

		if changes, err := Switch(path, store, nil); err != nil || len(changes) != 0 {
			t.Errorf("after %v: changes = %s, %v; want the removed entry kept", after, changes, err)
		}
	}
}

func TestSwitch_RecordFails(t *testing.T) {
	path, store := switchFiles(t, Plugins{crit: true})

	if err := os.MkdirAll(store.Dir, 0o700); err != nil {
		t.Fatal(err)
	}

	writable := readOnly(t, store.Dir)

	if changes, err := Switch(path, store, Plugins{crit: false}); err == nil || changes != nil {
		t.Errorf("Switch without a record = %s, %v; want no changes and an error", changes, err)
	}

	if got := live(t, path); !got[crit] {
		t.Errorf("entries = %s, want them unchanged", got)
	}

	writable()
	roundTrip(t, path, store)
}

func TestSwitch_SettingsFail(t *testing.T) {
	path, store := switchFiles(t, Plugins{crit: true})

	// Into the profile, and out of it.
	for _, want := range []Plugins{{crit: false}, nil} {
		before, err := LoadRecord(store)
		if err != nil {
			t.Fatal(err)
		}

		writable := readOnly(t, filepath.Dir(path))

		if changes, err := Switch(path, store, want); err == nil || changes != nil {
			t.Errorf("Switch to %s = %s, %v; want no changes and an error", want, changes, err)
		}

		if rec, err := LoadRecord(store); err != nil || !reflect.DeepEqual(rec, before) {
			t.Errorf("the record = %v, %v; want the one before, %v", rec, err, before)
		}

		writable()

		if _, err := Switch(path, store, want); err != nil {
			t.Fatal(err)
		}
	}

	if got := live(t, path); !got[crit] {
		t.Errorf("entries = %s, want the user's back", got)
	}
}

// The settings changed, but the record can't be brought up to date.
func TestSwitch_RecordFailsAfterSettings(t *testing.T) {
	path, store := switchFiles(t, Plugins{crit: true})

	if _, err := Switch(path, store, Plugins{crit: false}); err != nil {
		t.Fatal(err)
	}

	var writable func()

	changes, err := switchWith(path, store, nil, func(path string, changes Changes) error {
		writable = readOnly(t, store.Dir)

		return Apply(path, changes)
	})
	if err == nil || changes.String() != "crit@one on" {
		t.Errorf("Switch = %s, %v; want the changes and an error", changes, err)
	}

	writable()
	roundTrip(t, path, store)
}

// roundTrip turns crit off and puts it back on, with no record left.
func roundTrip(t *testing.T, path string, store state.Store) {
	t.Helper()

	for _, want := range []Plugins{{crit: false}, nil} {
		if _, err := Switch(path, store, want); err != nil {
			t.Fatal(err)
		}
	}

	if got := live(t, path); !got[crit] {
		t.Errorf("entries after a round trip = %s, want crit on", got)
	}

	if _, err := os.Stat(store.Path(state.ClaudeFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the record is still there: %v", err)
	}
}
