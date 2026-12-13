package cmd

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the testdata/*.golden files from the current output")

// AssertGolden is assertGolden for the external tests in cmd_test.
var AssertGolden = assertGolden

// assertGolden compares got with testdata/<name>.golden. `task test:update`
// rewrites the file instead; read the diff before committing it, because a
// golden that changed is either the change you meant or a regression.
func assertGolden(t *testing.T, name, got string) {
	t.Helper()

	path := filepath.Join("testdata", name+".golden")

	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}

		return
	}

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v (run task test:update to create it)", path, err)
	}

	if got != string(want) {
		t.Errorf("output differs from %s (run task test:update if the change is meant)\n--- got ---\n%s\n--- want ---\n%s", path, got, want)
	}
}
