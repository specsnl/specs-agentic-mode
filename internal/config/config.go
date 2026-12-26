// Package config finds the specs-agentic-mode config file, merges it with the
// default profiles and validates it.
//
// The file is specs-agentic-mode.yml or specs-agentic-mode.yaml in
// $XDG_CONFIG_HOME/specs-agentic-mode (~/.config/specs-agentic-mode). There is
// no working-directory lookup: the settings are per Mac, and the watcher runs
// from /. Without a file, Load returns the defaults.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/specsnl/specs-agentic-mode/internal/xdg"
)

// AppName is the directory name under the XDG config home, and the config file's
// base name.
const AppName = "specs-agentic-mode"

// FileNames are the accepted config file names. A directory holding more than
// one of them is ErrAmbiguous.
var FileNames = []string{AppName + ".yml", AppName + ".yaml"}

var (
	// ErrAmbiguous is a directory holding more than one of FileNames.
	ErrAmbiguous = errors.New("more than one config file")

	// ErrInvalid is a config file that does not decode, or that fails Validate.
	ErrInvalid = errors.New("invalid config")

	// ErrUnknownProfile is a profile name the config doesn't define.
	ErrUnknownProfile = errors.New("unknown profile")

	// ErrExists is a config file that a write would overwrite.
	ErrExists = errors.New("the config file exists")
)

// Config is a decoded config file, merged with the defaults.
type Config struct {
	// FallbackProfile is where an automatic switch without a switch_to goes,
	// and the active profile after install.
	FallbackProfile string `yaml:"fallback_profile" json:"fallback_profile"`

	Watch Watch `yaml:"watch" json:"watch"`

	Profiles map[string]*Profile `yaml:"profiles" json:"profiles"`

	// Path is the file the Config was read from, for messages; empty when no
	// file was found and the Config is the defaults.
	Path string `yaml:"-" json:"-"`
}

// Watch is how often the watcher checks the Mac.
type Watch struct {
	// IntervalSeconds is the time between checks without a power event.
	IntervalSeconds int `yaml:"interval_seconds" json:"interval_seconds"`

	// AwayChecks is how many checks in a row, IntervalSeconds apart, must find
	// the Mac on battery without its adapter before away switches: one could
	// catch the adapter mid-replug.
	AwayChecks int `yaml:"away_checks" json:"away_checks"`
}

// Interval is IntervalSeconds as a duration.
func (w Watch) Interval() time.Duration {
	return time.Duration(w.IntervalSeconds) * time.Second
}

// Profile returns the named profile, or ErrUnknownProfile.
func (c Config) Profile(name string) (*Profile, error) {
	p, ok := c.Profiles[name]
	if !ok {
		return nil, fmt.Errorf("%w %q (the config has %s)", ErrUnknownProfile, name, strings.Join(c.Names(), ", "))
	}

	return p, nil
}

// Dir is $XDG_CONFIG_HOME/specs-agentic-mode, ~/.config/specs-agentic-mode by
// default.
func Dir(getenv xdg.Getenv) (string, error) {
	home, err := xdg.ConfigHome(getenv)
	if err != nil {
		return "", fmt.Errorf("find the config directory: %w", err)
	}

	return filepath.Join(home, AppName), nil
}

// Load loads the config file in Dir, or returns the defaults when it has none.
func Load(getenv xdg.Getenv) (Config, error) {
	dir, err := Dir(getenv)
	if err != nil {
		return Config{}, err
	}

	return LoadFrom(dir)
}

// LoadFrom loads the config file in dir, and returns the defaults when it has
// none.
func LoadFrom(dir string) (Config, error) {
	path, err := Find(dir)
	if err != nil {
		return Config{}, err
	}

	if path == "" {
		return Default(), nil
	}

	return LoadFile(path)
}

// LoadFile reads and decodes one config file.
func LoadFile(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read the config: %w", err)
	}

	cfg, err := Parse(data)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}

	cfg.Path = path

	return cfg, nil
}

// file is the shape of the config file, decoded strictly first so an unknown key
// is reported with its line.
type file struct {
	FallbackProfile *string             `yaml:"fallback_profile"`
	Watch           *Watch              `yaml:"watch"`
	Profiles        map[string]*Profile `yaml:"profiles"`
}

// merging is the file again, with each profile kept as YAML, so it can be
// decoded over its default.
type merging struct {
	FallbackProfile *string              `yaml:"fallback_profile"`
	Watch           yaml.Node            `yaml:"watch"`
	Profiles        map[string]yaml.Node `yaml:"profiles"`
}

// Parse decodes data over the defaults and validates the result. A profile the
// defaults have is merged with its default, key by key; a profile they don't
// have starts empty, which is the base. An unknown key is an error, so a typo
// fails instead of being ignored; an empty document is the defaults.
func Parse(data []byte) (Config, error) {
	if err := decodeStrict(data, &file{}); err != nil {
		return Config{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	var in merging
	if err := decodeStrict(data, &in); err != nil {
		return Config{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	cfg := Default()

	if in.FallbackProfile != nil {
		cfg.FallbackProfile = *in.FallbackProfile
	}

	if !in.Watch.IsZero() {
		if err := in.Watch.Decode(&cfg.Watch); err != nil {
			return Config{}, fmt.Errorf("%w: watch: %w", ErrInvalid, err)
		}
	}

	for name, node := range in.Profiles {
		p, ok := cfg.Profiles[name]
		if !ok {
			p = &Profile{}
			cfg.Profiles[name] = p
		}

		// The strict pass above has seen every key, so decoding the node, which
		// can't be strict, misses nothing.
		if err := node.Decode(p); err != nil {
			return Config{}, fmt.Errorf("%w: profile %s: %w", ErrInvalid, name, err)
		}
	}

	for _, p := range cfg.Profiles {
		p.normalize()
	}

	if err := cfg.Validate(); err != nil {
		return cfg, err
	}

	cfg.fillInSwitchTo()

	return cfg, nil
}

// fillInSwitchTo sends every automatic switch without a switch_to to
// fallback_profile, so the watcher, status and config show all see where it
// goes.
func (c Config) fillInSwitchTo() {
	for _, p := range c.Profiles {
		if p.Away != nil && p.Away.SwitchTo == "" {
			p.Away.SwitchTo = c.FallbackProfile
		}

		if p.LowBattery != nil && p.LowBattery.SwitchTo == "" {
			p.LowBattery.SwitchTo = c.FallbackProfile
		}

		for i := range p.Network {
			if p.Network[i].SwitchTo == "" {
				p.Network[i].SwitchTo = c.FallbackProfile
			}
		}
	}
}

func decodeStrict(data []byte, v any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)

	if err := dec.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return err
	}

	return nil
}

// Find returns the config file in dir, or "" when it has none.
func Find(dir string) (string, error) {
	var found []string

	for _, name := range FileNames {
		path := filepath.Join(dir, name)

		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			found = append(found, path)
		}
	}

	switch len(found) {
	case 0:
		return "", nil
	case 1:
		return found[0], nil
	default:
		return "", fmt.Errorf("%w: %s", ErrAmbiguous, strings.Join(found, " and "))
	}
}
