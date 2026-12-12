// Package claude is the Claude Code settings file sam writes per profile:
// {"enabledPlugins": {"<id>": false}}, passed to claude with --settings. That is
// the "flag" settings source, above the user's own settings, and enabledPlugins
// merges per plugin id, so it turns a plugin and its hooks off for the session.
// ~/.claude/settings.json is never touched.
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

// Plugins is plugin ids and whether a session gets them.
type Plugins map[string]bool

// String renders the plugins sorted, e.g. "crit@market off, other@market on";
// "none" for none.
func (p Plugins) String() string {
	if len(p) == 0 {
		return "none"
	}

	parts := make([]string, 0, len(p))

	for _, id := range slices.Sorted(maps.Keys(p)) {
		state := "off"
		if p[id] {
			state = "on"
		}

		parts = append(parts, id+" "+state)
	}

	return strings.Join(parts, ", ")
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

// Installed returns the ids of the plugins installed in Claude Code's config
// directory dir, from plugins/installed_plugins.json; none when it's missing.
func Installed(dir string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "plugins", "installed_plugins.json"))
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
		return nil, fmt.Errorf("read the installed Claude Code plugins: %w", err)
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

// Path is the settings file in the state directory.
func Path(store state.Store) string { return store.Path(state.ClaudeSettingsFile) }

type file struct {
	EnabledPlugins Plugins `json:"enabledPlugins"`
}

// Read reads the settings file; nil when there is none.
func Read(path string) (Plugins, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("read the Claude Code settings: %w", err)
	}

	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("read the Claude Code settings: %s: %w", path, err)
	}

	if f.EnabledPlugins == nil {
		f.EnabledPlugins = Plugins{}
	}

	return f.EnabledPlugins, nil
}

// Write writes the settings file for p, or deletes it when p is empty, and
// reports whether that changed it.
func Write(path string, p Plugins) (bool, error) {
	current, err := Read(path)
	if err != nil {
		current = Plugins{"": true} // unreadable: rewrite it
	}

	if len(p) == 0 {
		if err := os.Remove(path); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return false, nil
			}

			return false, fmt.Errorf("delete the Claude Code settings: %w", err)
		}

		return true, nil
	}

	if current != nil && maps.Equal(current, p) {
		return false, nil
	}

	data, err := json.MarshalIndent(file{EnabledPlugins: p}, "", "  ")
	if err != nil {
		return false, fmt.Errorf("write the Claude Code settings: %w", err)
	}

	if err := state.WriteFile(path, append(data, '\n')); err != nil {
		return false, err
	}

	return true, nil
}

// Same reports whether the file as read (nil: none) is what p asks for.
func Same(live, want Plugins) bool {
	if len(want) == 0 {
		return live == nil
	}

	return live != nil && maps.Equal(live, want)
}
