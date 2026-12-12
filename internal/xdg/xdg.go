// Package xdg resolves the XDG base directories the way the shell function in
// the docs does: the variable when it holds an absolute path, else the default
// under the home directory. The macOS defaults of other XDG libraries
// (~/Library/Application Support) are not used, so the paths are the same for
// sam and for the shell.
package xdg

import (
	"errors"
	"path/filepath"
)

// ErrNoHome is a HOME that is unset or not absolute.
var ErrNoHome = errors.New("HOME is not set to an absolute path")

// Getenv reads an environment variable; os.Getenv in production.
type Getenv func(key string) string

// ConfigHome is $XDG_CONFIG_HOME, ~/.config by default.
func ConfigHome(getenv Getenv) (string, error) {
	return dir(getenv, "XDG_CONFIG_HOME", ".config")
}

// StateHome is $XDG_STATE_HOME, ~/.local/state by default.
func StateHome(getenv Getenv) (string, error) {
	return dir(getenv, "XDG_STATE_HOME", filepath.Join(".local", "state"))
}

// Home is $HOME.
func Home(getenv Getenv) (string, error) {
	home := getenv("HOME")
	if !filepath.IsAbs(home) {
		return "", ErrNoHome
	}

	return home, nil
}

func dir(getenv Getenv, key, fallback string) (string, error) {
	if value := getenv(key); filepath.IsAbs(value) {
		return value, nil
	}

	home, err := Home(getenv)
	if err != nil {
		return "", err
	}

	return filepath.Join(home, fallback), nil
}
