package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adrg/xdg"

	"github.com/specsnl/specs-agentic-mode/internal/config"
)

// write puts a config file named name with content in dir, and returns its path.
func write(t *testing.T, dir, name, content string) string {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestLoadFrom_Found(t *testing.T) {
	for _, name := range config.FileNames {
		t.Run(name, func(t *testing.T) {
			empty, dir := t.TempDir(), t.TempDir()
			path := write(t, dir, name, "greeting: Hoi\n")

			cfg, err := config.LoadFrom(empty, dir)
			if err != nil {
				t.Fatalf("LoadFrom: %v", err)
			}

			if cfg.Greeting != "Hoi" || cfg.Path != path {
				t.Errorf("LoadFrom = %+v, want greeting Hoi from %s", cfg, path)
			}
		})
	}
}

// The working directory comes before the XDG directory: the first file wins.
func TestLoadFrom_FirstDirectoryWins(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	want := write(t, first, config.FileNames[0], "greeting: first\n")
	write(t, second, config.FileNames[0], "greeting: second\n")

	cfg, err := config.LoadFrom(first, second)
	if err != nil || cfg.Path != want || cfg.Greeting != "first" {
		t.Errorf("LoadFrom = %+v, %v; want the file in the first directory", cfg, err)
	}
}

func TestLoadFrom_NotFoundIsTheDefaults(t *testing.T) {
	cfg, err := config.LoadFrom(t.TempDir(), filepath.Join(t.TempDir(), "missing"))
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}

	if cfg != config.Default() || cfg.Path != "" {
		t.Errorf("LoadFrom = %+v, want the defaults and no path", cfg)
	}
}

func TestLoadFrom_Ambiguous(t *testing.T) {
	dir := t.TempDir()
	for _, name := range config.FileNames {
		write(t, dir, name, "")
	}

	if _, err := config.LoadFrom(dir); !errors.Is(err, config.ErrAmbiguous) {
		t.Errorf("LoadFrom = %v, want ErrAmbiguous", err)
	}
}

// A typo is an error rather than a setting that silently does nothing.
func TestLoadFile_UnknownKey(t *testing.T) {
	path := write(t, t.TempDir(), config.FileNames[0], "greting: Hoi\n")

	_, err := config.LoadFile(path)
	if !errors.Is(err, config.ErrInvalid) || !strings.Contains(err.Error(), "greting") || !strings.Contains(err.Error(), path) {
		t.Errorf("LoadFile = %v, want ErrInvalid naming the key and the file", err)
	}
}

func TestParse_Defaults(t *testing.T) {
	for name, content := range map[string]string{
		"empty file":    "",
		"comments only": "# nothing set\n",
		"empty mapping": "{}\n",
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := config.Parse([]byte(content))
			if err != nil || cfg != config.Default() {
				t.Errorf("Parse = %+v, %v; want the defaults", cfg, err)
			}
		})
	}
}

func TestParse_Invalid(t *testing.T) {
	for name, content := range map[string]string{
		"fails Validate": "greeting: ''\n",
		"wrong type":     "greeting: [a, b]\n",
		"not YAML":       "greeting: [\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := config.Parse([]byte(content)); !errors.Is(err, config.ErrInvalid) {
				t.Errorf("Parse = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestLoad_SearchesTheWorkingDirectoryThenXDG(t *testing.T) {
	wd, home := t.TempDir(), t.TempDir()
	t.Chdir(wd)
	t.Setenv("XDG_CONFIG_HOME", home)
	xdg.Reload()
	t.Cleanup(xdg.Reload)

	if got, want := config.Dir(), filepath.Join(home, config.AppName); got != want {
		t.Errorf("Dir() = %q, want %q", got, want)
	}

	if err := os.MkdirAll(config.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}

	write(t, config.Dir(), config.FileNames[0], "greeting: xdg\n")

	if cfg, err := config.Load(); err != nil || cfg.Greeting != "xdg" {
		t.Errorf("Load = %+v, %v; want the file under XDG_CONFIG_HOME", cfg, err)
	}

	write(t, wd, config.FileNames[0], "greeting: wd\n")

	if cfg, err := config.Load(); err != nil || cfg.Greeting != "wd" {
		t.Errorf("Load = %+v, %v; want the file in the working directory", cfg, err)
	}
}
