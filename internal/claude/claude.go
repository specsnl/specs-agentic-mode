// Package claude turns Claude Code plugins off and on per profile, in Claude
// Code's own settings file: settings.json in $CLAUDE_CONFIG_DIR, ~/.claude by
// default, which every way of starting Claude Code reads. sam changes only the
// enabledPlugins entries a profile sets, in place, and keeps each entry's value
// from before in its state, so switching to a profile that leaves the plugin
// alone puts it back.
package claude

import (
	"bytes"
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

// Entries are the plugins as enabledPlugins entries.
func (p Plugins) Entries() Entries {
	e := Entries{}
	for id, enabled := range p {
		e[id] = literal(enabled)
	}

	return e
}

// Entries is enabledPlugins entries as their raw JSON, since a value isn't
// always true or false: a list of versions, for example. nil is no entry.
type Entries map[string]json.RawMessage

// Changes is enabledPlugins entries to set, as in Entries: nil removes the
// entry.
type Changes map[string]json.RawMessage

// String renders the changes sorted, e.g. "crit@market off, other@market not
// set".
func (c Changes) String() string {
	parts := make([]string, 0, len(c))
	for _, id := range slices.Sorted(maps.Keys(c)) {
		parts = append(parts, id+" "+Entry(c[id]))
	}

	return strings.Join(parts, ", ")
}

// Entry renders an enabledPlugins entry: on, off, "not set", or any other
// value as JSON on one line.
func Entry(v json.RawMessage) string {
	switch string(v) {
	case "":
		return "not set"
	case "true", "false":
		return onOff(isOn(v))
	}

	var b bytes.Buffer
	if json.Compact(&b, v) != nil {
		return string(v)
	}

	return b.String()
}

func isOn(v json.RawMessage) bool { return string(v) == "true" }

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
	Applied Plugins

	// Saved is each entry's value from before sam set it, to put back.
	Saved Entries

	// Previous is only there while a switch is under way: the entries going
	// from one value sam set to another, with the first. See ahead.
	Previous Plugins
}

// recordFile is a Record as JSON.
type recordFile struct {
	Applied Plugins `json:"applied"`

	// Saved is null for no entry, and for one in SavedRaw.
	Saved map[string]*bool `json:"saved"`

	// SavedRaw is the saved entries that aren't true or false. A string keeps
	// their JSON as it was, which encoding it again wouldn't, and leaves Saved
	// as v0.1.0 reads it.
	SavedRaw map[string]string `json:"saved_raw,omitempty"`

	Previous Plugins `json:"previous,omitempty"`
}

// byHand reports whether the entry, one sam set, was changed since.
func (r Record) byHand(live Entries, id string) bool {
	for _, p := range []Plugins{r.Applied, r.Previous} {
		if v, ok := p[id]; ok && bytes.Equal(live[id], literal(v)) {
			return false
		}
	}

	return true
}

// Plan works out a switch to the profile that wants these plugins, from the
// entries as they are (live) and what sam set before (rec). It returns the
// entries to change and the record after the switch.
//
// An entry sam set that nobody changed since goes back to its saved value
// when the profile leaves it alone. One changed by hand is the user's choice:
// a profile that leaves it alone keeps it, and one that sets it saves it to
// put back later.
func Plan(live Entries, rec Record, want Plugins) (Changes, Record) {
	changes := Changes{}
	next := Record{Applied: Plugins{}, Saved: Entries{}}

	for id := range rec.Applied {
		byHand := rec.byHand(live, id)

		switch _, wanted := want[id]; {
		case wanted && byHand:
			next.Saved[id] = live[id]
		case wanted:
			next.Saved[id] = rec.Saved[id]
		case !byHand:
			changes[id] = rec.Saved[id]
		}
	}

	for id, v := range want {
		if _, done := rec.Applied[id]; !done {
			next.Saved[id] = live[id]
		}

		next.Applied[id] = v
		changes[id] = literal(v)
	}

	for id, v := range changes {
		if bytes.Equal(live[id], v) {
			delete(changes, id)
		}
	}

	return changes, next
}

// ahead is the record to save before the settings change from live to what next
// says. It has the user's own values whether or not that change happens: an
// entry sam set stays in it until its saved value is back, and one going from
// one value of sam's to another has both, so neither passes for the user's.
func ahead(live Entries, rec, next Record) Record {
	r := Record{Applied: maps.Clone(next.Applied), Saved: maps.Clone(next.Saved), Previous: Plugins{}}

	for id := range rec.Applied {
		if rec.byHand(live, id) {
			continue
		}

		switch v, wanted := next.Applied[id]; {
		case !wanted:
			r.Applied[id] = isOn(live[id])
			r.Saved[id] = rec.Saved[id]
		case v != isOn(live[id]):
			r.Previous[id] = isOn(live[id])
		}
	}

	return r
}

// LoadRecord reads the record from the state directory; an empty one when
// there is none.
func LoadRecord(store state.Store) (Record, error) {
	rec := Record{Applied: Plugins{}, Saved: Entries{}}

	data, err := os.ReadFile(store.Path(state.ClaudeFile))
	if errors.Is(err, fs.ErrNotExist) {
		return rec, nil
	}

	if err != nil {
		return Record{}, fmt.Errorf("read the state: %w", err)
	}

	var file recordFile
	if err := json.Unmarshal(data, &file); err != nil {
		return Record{}, fmt.Errorf("read the state: %s: %w", store.Path(state.ClaudeFile), err)
	}

	if file.Applied != nil {
		rec.Applied = file.Applied
	}

	rec.Previous = file.Previous

	for id, v := range file.Saved {
		rec.Saved[id] = nil
		if v != nil {
			rec.Saved[id] = literal(*v)
		}
	}

	for id, raw := range file.SavedRaw {
		// It goes into Claude Code's settings as it is.
		if !json.Valid([]byte(raw)) {
			return Record{}, fmt.Errorf("read the state: %s: the saved value of %s isn't valid JSON",
				store.Path(state.ClaudeFile), id)
		}

		rec.Saved[id] = json.RawMessage(raw)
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

	file := recordFile{
		Applied: rec.Applied, Saved: map[string]*bool{}, SavedRaw: map[string]string{}, Previous: rec.Previous,
	}

	for id, v := range rec.Saved {
		file.Saved[id] = nil

		switch string(v) {
		case "":
		case "true", "false":
			file.Saved[id] = new(isOn(v))
		default:
			file.SavedRaw[id] = string(v)
		}
	}

	data, err := json.MarshalIndent(file, "", "  ")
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
