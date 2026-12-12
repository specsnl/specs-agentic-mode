package helper_test

import (
	"os"
	"path/filepath"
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
