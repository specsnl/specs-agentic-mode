package launchd_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/launchd"
)

func write(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func replaced(t *testing.T, b *launchd.Binary, when string, want ...bool) {
	t.Helper()

	for i, w := range want {
		if got := b.Replaced(); got != w {
			t.Errorf("%s: Replaced = %v at look %d, want %v", when, got, i+1, w)
		}
	}
}

// Homebrew removes the link and the old version, and links the new one.
func TestBinary_Upgrade(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "bin", "sam")
	v1, v2 := filepath.Join(dir, "Caskroom", "1", "sam"), filepath.Join(dir, "Caskroom", "2", "sam")

	write(t, v1, "one", 0o755)
	write(t, v2, "two", 0o755)

	if err := os.Mkdir(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}

	relink := func(target string) {
		t.Helper()

		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	remove := func(path string) {
		t.Helper()

		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}

	relink(v1)

	b := launchd.RunningBinary(link)
	replaced(t, b, "before", false, false)

	remove(link)
	replaced(t, b, "without the link", false, false, false)

	relink(v1)
	replaced(t, b, "an upgrade that was undone", false, false)

	remove(v1)
	replaced(t, b, "a link to nothing", false, false)

	remove(link)
	relink(v2)
	replaced(t, b, "after", false, true)

	replaced(t, launchd.RunningBinary(link), "the new version", false, false, false)
}

// A build overwrites the file, for a while with an unfinished one.
func TestBinary_LocalBuild(t *testing.T) {
	path := filepath.Join(t.TempDir(), "specs-agentic-mode")
	write(t, path, "one", 0o755)

	b := launchd.RunningBinary(path)

	write(t, path, "tw", 0o755)
	replaced(t, b, "half written", false)

	write(t, path, "two, longer", 0o755)
	replaced(t, b, "written", false, true)

	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}

	replaced(t, b, "not executable", false, false)
}

func TestBinary_Unknown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sam")
	b := launchd.RunningBinary(path)

	write(t, path, "two", 0o755)
	replaced(t, b, "missing at the start", false, false, false)
}
