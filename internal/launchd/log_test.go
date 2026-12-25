package launchd_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/launchd"
)

func TestTrimLog(t *testing.T) {
	const line = "2026-12-01 09:00:00 on battery: disablesleep off\n"

	long := strings.Repeat(line, launchd.LogLimit/len(line)+1)

	for _, tt := range []struct {
		name string
		log  string
		want func(got string) bool
	}{
		{"short", line, func(got string) bool { return got == line }},
		{"long", long + "last\n", func(got string) bool {
			return len(got) < launchd.LogLimit/2 && len(got) > launchd.LogLimit/8 &&
				strings.HasPrefix(got, line) && strings.HasSuffix(got, line+"last\n")
		}},
		{"half a line at the end", long + "half", func(got string) bool {
			return strings.HasPrefix(got, line) && strings.HasSuffix(got, line+"half")
		}},
		{"one line without an end", strings.Repeat("x", launchd.LogLimit), func(got string) bool { return got == "" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "watch.log")
			if err := os.WriteFile(path, []byte(tt.log), 0o600); err != nil {
				t.Fatal(err)
			}

			if err := launchd.TrimLog(path); err != nil {
				t.Fatal(err)
			}

			got, err := os.ReadFile(path)
			if err != nil || !tt.want(string(got)) {
				t.Errorf("%v; %d bytes left, from %.60q to %q", err, len(got), got, got[max(0, len(got)-60):])
			}
		})
	}
}

// The watcher writes through the descriptor launchd opened, to append: it stays
// below the limit and in order, with the newest lines there.
func TestTrimLog_WhileOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "watch.log")

	log, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	defer log.Close() //nolint:errcheck // only a test's log

	const lines = 40_000

	for i := range lines {
		fmt.Fprintf(log, "line %d, long enough to go over the limit a few times\n", i)

		if i%100 != 0 && i != lines-1 {
			continue
		}

		if err := launchd.TrimLog(path); err != nil {
			t.Fatal(err)
		}

		if info, err := os.Stat(path); err != nil || info.Size() >= launchd.LogLimit {
			t.Fatalf("after line %d the log is %d bytes, %v", i, info.Size(), err)
		}
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	got := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	for i, line := range got {
		if want := fmt.Sprintf("line %d, ", lines-len(got)+i); !strings.HasPrefix(line, want) {
			t.Fatalf("line %d of %d = %q, want %q...", i, len(got), line, want)
		}
	}
}

func TestTrimLog_Fails(t *testing.T) {
	dir := t.TempDir()

	if err := launchd.TrimLog(filepath.Join(dir, "watch.log")); err != nil {
		t.Errorf("without a log: %v", err)
	}

	if err := launchd.TrimLog(dir); err == nil {
		t.Error("a directory is no log, want an error")
	}
}
