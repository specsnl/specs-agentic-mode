// Package state is sam's state directory, $XDG_STATE_HOME/specs-agentic-mode:
// the base, the active profile, the power cut the watcher is riding out, and
// the Claude Code plugins sam set.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/specsnl/specs-agentic-mode/internal/config"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/xdg"
)

// The files in the state directory.
const (
	BaseFile   = "base.json"
	ActiveFile = "active.json"

	// PowerCutFile is the power cut the watcher is riding out, while there is
	// one.
	PowerCutFile = "power-cut.json"

	// ClaudeFile is the Claude Code plugin entries sam set, and their values
	// from before.
	ClaudeFile = "claude-plugins.json"
)

// ErrNotInstalled is a state directory without a base: `sam install` hasn't run.
var ErrNotInstalled = errors.New("not installed: run `sam install` first")

// Store is the state directory.
type Store struct {
	Dir string
}

// Open returns the Store in $XDG_STATE_HOME/specs-agentic-mode.
func Open(getenv xdg.Getenv) (Store, error) {
	home, err := xdg.StateHome(getenv)
	if err != nil {
		return Store{}, fmt.Errorf("find the state directory: %w", err)
	}

	return Store{Dir: filepath.Join(home, config.AppName)}, nil
}

// Base is the Mac's own settings, saved by install.
type Base struct {
	Settings mac.Settings `json:"settings"`
	SavedAt  time.Time    `json:"saved_at"`
}

// Active is the profile `use` applied last, and what it applied.
type Active struct {
	Profile string `json:"profile"`

	// Hash is the hash of Applied, from the config at the time.
	Hash string `json:"hash"`

	// Applied is the profile's settings as they were applied, so a profile
	// that changed since is compared with what the Mac got.
	Applied config.Settings `json:"applied"`

	Since time.Time `json:"since"`

	// SwitchBack is set when the watcher switched to this profile with
	// switch_back on, to undo it once the reason is gone; a `use` drops it.
	SwitchBack *SwitchBack `json:"switch_back,omitempty"`
}

// The automatic switches a SwitchBack undoes.
const (
	ReasonAway       = "away"
	ReasonLowBattery = "low_battery"
)

// SwitchBack is an automatic switch to undo: back to To, once the reason for
// switching is gone.
type SwitchBack struct {
	To     string `json:"to"`
	Reason string `json:"reason"`
}

// PowerCut is a power cut the watcher rides out, from the first check on
// battery until the power is back, another profile is active, the profile has
// no power_cut any more, or the Mac starts again without having slept in it.
type PowerCut struct {
	// Profile is the profile whose power_cut started it.
	Profile string `json:"profile"`

	Since time.Time `json:"since"`

	// Slept is set once the cut sends the Mac to sleep, with a wake-up
	// scheduled and lid-closed sleep on: both have to be undone at its end.
	Slept bool `json:"slept"`

	// BootSession is the start of the Mac the cut was seen in; empty when that
	// couldn't be read.
	BootSession string `json:"boot_session,omitempty"`
}

// Path is the path of a file in the state directory.
func (s Store) Path(name string) string { return filepath.Join(s.Dir, name) }

// LoadBase reads the base; ErrNotInstalled without one.
func (s Store) LoadBase() (Base, error) {
	var b Base

	if err := s.read(BaseFile, &b); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Base{}, ErrNotInstalled
		}

		return Base{}, err
	}

	return b, nil
}

// SaveBase writes the base.
func (s Store) SaveBase(b Base) error { return s.write(BaseFile, b) }

// LoadActive reads the active profile; false when none was applied.
func (s Store) LoadActive() (Active, bool, error) {
	var a Active

	if err := s.read(ActiveFile, &a); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Active{}, false, nil
		}

		return Active{}, false, err
	}

	return a, true, nil
}

// SaveActive writes the active profile.
func (s Store) SaveActive(a Active) error { return s.write(ActiveFile, a) }

// DropSwitchBack removes back from the active profile, and leaves the rest. It
// changes nothing when another switch replaced it in the meantime.
func (s Store) DropSwitchBack(back SwitchBack) error {
	a, ok, err := s.LoadActive()
	if err != nil || !ok || a.SwitchBack == nil || *a.SwitchBack != back {
		return err
	}

	a.SwitchBack = nil

	return s.SaveActive(a)
}

// LoadPowerCut reads the power cut; nil without one.
func (s Store) LoadPowerCut() (*PowerCut, error) {
	var c PowerCut

	if err := s.read(PowerCutFile, &c); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}

		return nil, err
	}

	return &c, nil
}

// SavePowerCut writes the power cut, or removes it when c is nil.
func (s Store) SavePowerCut(c *PowerCut) error {
	if c != nil {
		return s.write(PowerCutFile, c)
	}

	if err := os.Remove(s.Path(PowerCutFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove the power cut: %w", err)
	}

	return nil
}

// Create makes the state directory, for install.
func (s Store) Create() error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return fmt.Errorf("create the state directory: %w", err)
	}

	return nil
}

// Remove deletes the state directory. It goes in one step, by a rename: a
// process that waits for a lock in it never finds it half removed, with room for
// a new lock file.
func (s Store) Remove() error {
	old := s.Dir + ".removed"

	// One that couldn't be deleted the last time.
	if err := os.RemoveAll(old); err != nil {
		return fmt.Errorf("remove the state: %w", err)
	}

	if err := os.Rename(s.Dir, old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove the state: %w", err)
	}

	if err := os.RemoveAll(old); err != nil {
		return fmt.Errorf("remove the state: %w", err)
	}

	return nil
}

func (s Store) read(name string, v any) error {
	data, err := os.ReadFile(s.Path(name))
	if err != nil {
		return fmt.Errorf("read the state: %w", err)
	}

	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("read the state: %s: %w", s.Path(name), err)
	}

	return nil
}

// write replaces the file in one step, so a reader never sees half of it.
func (s Store) write(name string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("write the state: %w", err)
	}

	return WriteFile(s.Path(name), append(data, '\n'))
}

// WriteFile writes data to path through a temporary file in the same
// directory, creating the directory when it's missing.
func WriteFile(path string, data []byte) error { return WriteFileMode(path, data, 0o600) }

// WriteFileMode is WriteFile for a file with mode perm.
func WriteFileMode(path string, data []byte, perm fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	defer os.Remove(tmp.Name()) //nolint:errcheck // gone after the rename

	if err := tmp.Chmod(perm); err != nil {
		tmp.Close() //nolint:errcheck,gosec // the chmod error is the one to report

		return fmt.Errorf("write %s: %w", path, err)
	}

	if _, err := tmp.Write(data); err != nil {
		tmp.Close() //nolint:errcheck,gosec // the write error is the one to report

		return fmt.Errorf("write %s: %w", path, err)
	}

	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	return nil
}
