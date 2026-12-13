package helper_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/helper"
)

func TestInstalledVersion(t *testing.T) {
	dir := t.TempDir()

	if v, err := helper.InstalledVersion(filepath.Join(dir, "missing")); v != 0 || err != nil {
		t.Errorf("InstalledVersion of a missing helper = %d, %v; want 0", v, err)
	}

	path := filepath.Join(dir, "helper")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nHELPER_VERSION=3\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if v, err := helper.InstalledVersion(path); v != 3 || err != nil {
		t.Errorf("InstalledVersion = %d, %v; want 3", v, err)
	}

	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := helper.InstalledVersion(path); err == nil {
		t.Error("InstalledVersion of a helper without a version line succeeds")
	}
}

func TestVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "helper")
	if err := os.WriteFile(path, helper.Script, 0o600); err != nil {
		t.Fatal(err)
	}

	installed, err := helper.InstalledVersion(path)
	if err != nil || installed != helper.Version || helper.Version < 1 {
		t.Errorf("the embedded helper's version reads as %d, %v; Version is %d", installed, err, helper.Version)
	}
}

func TestSudoers(t *testing.T) {
	rule, err := helper.Sudoers("alice")
	if err != nil {
		t.Fatal(err)
	}

	want := "alice ALL=(root) NOPASSWD: /usr/local/libexec/specs-agentic-mode-helper *\n"
	if !strings.HasSuffix(string(rule), want) {
		t.Errorf("Sudoers = %q, want it to end in %q", rule, want)
	}

	// The rule never names the Homebrew binary, which the user can replace.
	if strings.Contains(string(rule), "homebrew") || strings.Contains(string(rule), "/bin/") {
		t.Errorf("Sudoers = %q", rule)
	}

	for _, bad := range []string{"", "root ALL=(ALL) ALL", "a\nb", "%admin", "a b"} {
		if _, err := helper.Sudoers(bad); !errors.Is(err, helper.ErrUsername) {
			t.Errorf("Sudoers(%q) = %v, want ErrUsername", bad, err)
		}
	}
}

// The install script checks the rule before it's in place, and refuses a
// directory others can write to.
func TestInstallScript(t *testing.T) {
	for _, want := range []string{"visudo -cf", "stat -f", "-m 0440", "-m 0755", "mv -f"} {
		if !strings.Contains(helper.InstallScript, want) {
			t.Errorf("InstallScript lacks %q", want)
		}
	}

	if strings.Index(helper.InstallScript, "visudo") > strings.Index(helper.InstallScript, helper.SudoersPath) {
		t.Error("InstallScript moves the rule into place before visudo checks it")
	}
}
