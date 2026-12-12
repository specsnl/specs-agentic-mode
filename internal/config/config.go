// Package config finds the specs-agentic-mode config file and decodes it.
//
// The file is specs-agentic-mode.yml or specs-agentic-mode.yaml, looked for in the working
// directory, then in $XDG_CONFIG_HOME/specs-agentic-mode (~/.config/specs-agentic-mode). The first
// directory that has one wins; without one anywhere, Load returns the defaults.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/adrg/xdg"
	"gopkg.in/yaml.v3"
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
)

// Config is a decoded config file.
type Config struct {
	// Greeting is an example setting; replace it with the project's own.
	Greeting string `yaml:"greeting"`

	// Path is the file the Config was read from, for messages; empty when no
	// file was found and the Config is the defaults.
	Path string `yaml:"-"`
}

// Default is the Config before a file has said anything: Parse decodes over it,
// so a key the file leaves out keeps its default.
func Default() Config {
	return Config{Greeting: "Hello"}
}

// Validate checks what the decoder can't: values out of range, and settings that
// contradict each other.
func (c Config) Validate() error {
	if strings.TrimSpace(c.Greeting) == "" {
		return fmt.Errorf("%w: greeting is empty", ErrInvalid)
	}

	return nil
}

// Dir is $XDG_CONFIG_HOME/specs-agentic-mode, ~/.config/specs-agentic-mode by default.
func Dir() string {
	return filepath.Join(xdg.ConfigHome, AppName)
}

// Load looks for the config file in the working directory, then in Dir.
func Load() (Config, error) {
	wd, err := os.Getwd()
	if err != nil {
		return Config{}, fmt.Errorf("resolve the working directory: %w", err)
	}

	return LoadFrom(wd, Dir())
}

// LoadFrom loads the config file of the first of dirs that has one, and returns
// the defaults when none has.
func LoadFrom(dirs ...string) (Config, error) {
	for _, dir := range dirs {
		path, err := findIn(dir)
		if err != nil {
			return Config{}, err
		}

		if path != "" {
			return LoadFile(path)
		}
	}

	return Default(), nil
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

// Parse decodes data over the defaults and validates the result. An unknown key
// is an error, so a typo fails instead of being ignored; an empty document is
// the defaults.
func Parse(data []byte) (Config, error) {
	cfg := Default()

	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)

	if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
		return Config{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	return cfg, cfg.Validate()
}

// findIn returns the config file in dir, or "" when it has none.
func findIn(dir string) (string, error) {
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
