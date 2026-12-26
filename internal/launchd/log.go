package launchd

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// LogLimit is the size in bytes the watcher's log stays below. TrimLog cuts at
// half of it, so what the watcher writes between two trims fits as well.
const LogLimit = 1 << 20

const (
	trimAbove = LogLimit / 2
	trimTo    = LogLimit / 4
)

// LogDir is the directory the agent's log is in, which holds nothing else.
func LogDir(home string) string { return filepath.Dir(LogPath(home)) }

// TrimLog shortens the log at path to its most recent whole lines, once it's
// over half of LogLimit. A missing log is fine.
//
// It rewrites the file in place: launchd opened it for the watcher, which
// would keep writing to a renamed one. launchd opens it to append, so the next
// line goes after what's left.
func TrimLog(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("trim the log: %w", err)
	}

	defer f.Close() //nolint:errcheck // the writes report their own errors

	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("trim the log: %w", err)
	}

	if !info.Mode().IsRegular() || info.Size() <= trimAbove {
		return nil
	}

	tail := make([]byte, trimTo)
	if _, err := f.ReadAt(tail, info.Size()-trimTo); err != nil {
		return fmt.Errorf("trim the log: %w", err)
	}

	_, lines, _ := bytes.Cut(tail, []byte("\n"))

	if _, err := f.WriteAt(lines, 0); err != nil {
		return fmt.Errorf("trim the log: %w", err)
	}

	if err := f.Truncate(int64(len(lines))); err != nil {
		return fmt.Errorf("trim the log: %w", err)
	}

	return nil
}
