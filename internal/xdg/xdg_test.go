package xdg_test

import (
	"errors"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/xdg"
)

func env(vars map[string]string) xdg.Getenv {
	return func(key string) string { return vars[key] }
}

func TestDirs(t *testing.T) {
	tests := []struct {
		name                  string
		vars                  map[string]string
		wantConfig, wantState string
	}{
		{"defaults", map[string]string{"HOME": "/Users/me"}, "/Users/me/.config", "/Users/me/.local/state"},
		{
			"set",
			map[string]string{"HOME": "/Users/me", "XDG_CONFIG_HOME": "/cfg", "XDG_STATE_HOME": "/state"},
			"/cfg", "/state",
		},
		// The spec ignores a relative value.
		{
			"relative",
			map[string]string{"HOME": "/Users/me", "XDG_CONFIG_HOME": "cfg", "XDG_STATE_HOME": "state"},
			"/Users/me/.config", "/Users/me/.local/state",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config, err := xdg.ConfigHome(env(tt.vars))
			if err != nil || config != tt.wantConfig {
				t.Errorf("ConfigHome = %q, %v; want %q", config, err, tt.wantConfig)
			}

			state, err := xdg.StateHome(env(tt.vars))
			if err != nil || state != tt.wantState {
				t.Errorf("StateHome = %q, %v; want %q", state, err, tt.wantState)
			}
		})
	}
}

func TestNoHome(t *testing.T) {
	if _, err := xdg.ConfigHome(env(nil)); !errors.Is(err, xdg.ErrNoHome) {
		t.Errorf("ConfigHome without HOME = %v, want ErrNoHome", err)
	}
}
