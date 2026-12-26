// Package claude turns Claude Code plugins off and on per profile, in Claude
// Code's own settings file: settings.json in $CLAUDE_CONFIG_DIR, ~/.claude by
// default, which every way of starting Claude Code reads. sam changes only the
// enabledPlugins entries a profile sets, in place, and keeps each entry's value
// from before in its state, so switching to a profile that leaves the plugin
// alone puts it back.
package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/specsnl/specs-agentic-mode/internal/config"
	"github.com/specsnl/specs-agentic-mode/internal/state"
	"github.com/specsnl/specs-agentic-mode/internal/xdg"
)

// Plugins is plugin ids and whether they're on.
type Plugins map[string]bool

// String renders the plugins sorted, e.g. "crit@market off, other@market on";
// "none" for none.
func (p Plugins) String() string {
	if len(p) == 0 {
		return "none"
	}

	parts := make([]string, 0, len(p))
	for _, id := range slices.Sorted(maps.Keys(p)) {
		parts = append(parts, id+" "+onOff(p[id]))
	}

	return strings.Join(parts, ", ")
}

// Changes is enabledPlugins entries to set: on, off, or nil to remove the
// entry.
type Changes map[string]*bool

// String renders the changes sorted, e.g. "crit@market off, other@market not
// set".
func (c Changes) String() string {
	parts := make([]string, 0, len(c))
	for _, id := range slices.Sorted(maps.Keys(c)) {
		parts = append(parts, id+" "+entry(c[id]))
	}

	return strings.Join(parts, ", ")
}

// Entry renders an enabledPlugins entry: on, off, or "not set".
func Entry(p Plugins, id string) string {
	if v, ok := p[id]; ok {
		return onOff(v)
	}

	return entry(nil)
}

func entry(v *bool) string {
	if v == nil {
		return "not set"
	}

	return onOff(*v)
}

func onOff(b bool) string {
	if b {
		return "on"
	}

	return "off"
}

// Dir is Claude Code's config directory: $CLAUDE_CONFIG_DIR, else ~/.claude.
func Dir(getenv xdg.Getenv) (string, error) {
	if dir := getenv("CLAUDE_CONFIG_DIR"); filepath.IsAbs(dir) {
		return dir, nil
	}

	home, err := xdg.Home(getenv)
	if err != nil {
		return "", err
	}

	return filepath.Join(home, ".claude"), nil
}

// SettingsPath is the user settings file in Claude Code's config directory.
func SettingsPath(dir string) string { return filepath.Join(dir, "settings.json") }

// Installed returns the ids of the plugins installed in Claude Code's config
// directory dir, from plugins/installed_plugins.json; none when it's missing.
func Installed(dir string) ([]string, error) {
	path := filepath.Join(dir, "plugins", "installed_plugins.json")

	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("read the installed Claude Code plugins: %w", err)
	}

	var file struct {
		Plugins map[string]json.RawMessage `json:"plugins"`
	}

	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("read the installed Claude Code plugins: %s: %w", path, err)
	}

	return slices.Sorted(maps.Keys(file.Plugins)), nil
}

// Resolve turns a profile's plugin lists into ids: name@marketplace stays as
// it is, and a bare name is that plugin in every marketplace it's installed
// from, or nothing when it isn't installed.
func Resolve(c config.Claude, installed []string) Plugins {
	p := Plugins{}

	add := func(ids []string, enabled bool) {
		for _, id := range ids {
			if strings.Contains(id, "@") {
				p[id] = enabled

				continue
			}

			for _, have := range installed {
				if strings.HasPrefix(have, id+"@") {
					p[have] = enabled
				}
			}
		}
	}

	add(c.DisablePlugins, false)
	add(c.EnablePlugins, true)

	return p
}

// Record is what sam keeps about the entries it set.
type Record struct {
	// Applied is the entries sam set, as it set them.
	Applied Plugins `json:"applied"`

	// Saved is each entry's value from before sam set it, to put back; null
	// for no entry.
	Saved map[string]*bool `json:"saved"`

	// Previous is only there while a switch is under way: the entries going
	// from one value sam set to another, with the first. See ahead.
	Previous Plugins `json:"previous,omitempty"`
}

// byHand reports whether the entry, one sam set, was changed since.
func (r Record) byHand(live Plugins, id string) bool {
	return !same(live, id, value(r.Applied, id)) && (value(r.Previous, id) == nil || !same(live, id, value(r.Previous, id)))
}

// Plan works out a switch to the profile that wants these plugins, from the
// entries as they are (live) and what sam set before (rec). It returns the
// entries to change and the record after the switch.
//
// An entry sam set that nobody changed since goes back to its saved value
// when the profile leaves it alone. One changed by hand is the user's choice:
// a profile that leaves it alone keeps it, and one that sets it saves it to
// put back later.
func Plan(live Plugins, rec Record, want Plugins) (Changes, Record) {
	changes := Changes{}
	next := Record{Applied: Plugins{}, Saved: map[string]*bool{}}

	for id := range rec.Applied {
		byHand := rec.byHand(live, id)

		switch _, wanted := want[id]; {
		case wanted && byHand:
			next.Saved[id] = value(live, id)
		case wanted:
			next.Saved[id] = rec.Saved[id]
		case !byHand:
			changes[id] = rec.Saved[id]
		}
	}

	for id, v := range want {
		if _, done := rec.Applied[id]; !done {
			next.Saved[id] = value(live, id)
		}

		next.Applied[id] = v
		changes[id] = new(v)
	}

	for id, v := range changes {
		if same(live, id, v) {
			delete(changes, id)
		}
	}

	return changes, next
}

// ahead is the record to save before the settings change from live to what next
// says. It has the user's own values whether or not that change happens: an
// entry sam set stays in it until its saved value is back, and one going from
// one value of sam's to another has both, so neither passes for the user's.
func ahead(live Plugins, rec, next Record) Record {
	r := Record{Applied: maps.Clone(next.Applied), Saved: maps.Clone(next.Saved), Previous: Plugins{}}

	for id := range rec.Applied {
		if rec.byHand(live, id) {
			continue
		}

		switch v, wanted := next.Applied[id]; {
		case !wanted:
			r.Applied[id] = live[id]
			r.Saved[id] = rec.Saved[id]
		case v != live[id]:
			r.Previous[id] = live[id]
		}
	}

	return r
}

func value(p Plugins, id string) *bool {
	if v, ok := p[id]; ok {
		return &v
	}

	return nil
}

func same(p Plugins, id string, v *bool) bool {
	cur, has := p[id]
	if v == nil {
		return !has
	}

	return has && cur == *v
}

// LoadRecord reads the record from the state directory; an empty one when
// there is none.
func LoadRecord(store state.Store) (Record, error) {
	rec := Record{Applied: Plugins{}, Saved: map[string]*bool{}}

	data, err := os.ReadFile(store.Path(state.ClaudeFile))
	if errors.Is(err, fs.ErrNotExist) {
		return rec, nil
	}

	if err != nil {
		return Record{}, fmt.Errorf("read the state: %w", err)
	}

	if err := json.Unmarshal(data, &rec); err != nil {
		return Record{}, fmt.Errorf("read the state: %s: %w", store.Path(state.ClaudeFile), err)
	}

	if rec.Applied == nil {
		rec.Applied = Plugins{}
	}

	if rec.Saved == nil {
		rec.Saved = map[string]*bool{}
	}

	return rec, nil
}

// SaveRecord writes the record, or deletes it when sam set no entry.
func SaveRecord(store state.Store, rec Record) error {
	path := store.Path(state.ClaudeFile)

	if len(rec.Applied) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("write the state: %w", err)
		}

		return nil
	}

	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return fmt.Errorf("write the state: %w", err)
	}

	return state.WriteFile(path, append(data, '\n'))
}

// Switch changes the entries in the settings file at path for the profile
// that wants these plugins, and records what it did. It returns the changes it
// made, also with an error: then the settings changed, and only the record is
// behind, which the next switch can work from.
func Switch(path string, store state.Store, want Plugins) (Changes, error) {
	return switchWith(path, store, want, Apply)
}

// switchWith is Switch with the write of the settings as a parameter, so the
// tests can stop it halfway.
func switchWith(path string, store state.Store, want Plugins, apply func(string, Changes) error) (Changes, error) {
	live, err := ReadSettings(path)
	if err != nil {
		return nil, err
	}

	rec, err := LoadRecord(store)
	if err != nil {
		return nil, err
	}

	changes, next := Plan(live, rec, want)

	if len(changes) == 0 {
		return nil, SaveRecord(store, next)
	}

	if err := SaveRecord(store, ahead(live, rec, next)); err != nil {
		return nil, err
	}

	if err := apply(path, changes); err != nil {
		if undo := SaveRecord(store, rec); undo != nil {
			return nil, fmt.Errorf("%w; %w", err, undo)
		}

		return nil, err
	}

	return changes, SaveRecord(store, next)
}
