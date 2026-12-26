package state

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"
	"time"
)

const (
	// LockFile is locked while a sam reads the state, changes the Mac and saves
	// the state.
	LockFile = "switch.lock"

	// WatcherFile is locked by the watcher that acts, for as long as it runs.
	WatcherFile = "watcher.lock"
)

// lockPoll is the wait between two tries for a lock.
const lockPoll = 100 * time.Millisecond

// ErrLocked is a lock another process holds.
var ErrLocked = errors.New("locked by another process")

// Lock is a lock on a file in the state directory. The kernel drops it when the
// process ends, however that happens, so the file itself says nothing and stays.
//
// Go opens files close-on-exec, so a program sam starts doesn't inherit it.
type Lock struct {
	f    *os.File
	path string
}

// Lock takes the lock on the file name, and waits up to limit for it. Without a
// state directory it returns ErrNotInstalled, also when an uninstall removed the
// directory during the wait: a waiter must not put it back.
func (s Store) Lock(ctx context.Context, name string, limit time.Duration) (*Lock, error) {
	for deadline := time.Now().Add(limit); ; {
		l, err := s.TryLock(name)
		if !errors.Is(err, ErrLocked) || !time.Now().Before(deadline) {
			return l, err
		}

		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("wait for the lock: %w", context.Cause(ctx))
		case <-time.After(lockPoll):
		}
	}
}

// TryLock takes the lock on the file name, or returns ErrLocked at once when
// another process has it. Without a state directory it returns ErrNotInstalled.
func (s Store) TryLock(name string) (*Lock, error) {
	for {
		f, err := os.OpenFile(s.Path(name), os.O_RDWR|os.O_CREATE, 0o600)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNotInstalled
		}

		if err != nil {
			return nil, fmt.Errorf("open the lock: %w", err)
		}

		l := &Lock{f: f, path: s.Path(name)}

		if err := flock(f, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			f.Close() //nolint:errcheck,gosec // nothing was written

			if errors.Is(err, syscall.EWOULDBLOCK) {
				return nil, ErrLocked
			}

			return nil, fmt.Errorf("lock %s: %w", l.path, err)
		}

		if l.Current() {
			return l, nil
		}

		l.Unlock()
	}
}

// Current reports whether the locked file is still the one in the state
// directory. After an uninstall it isn't, and the next process locks another.
func (l *Lock) Current() bool {
	locked, err := l.f.Stat()
	if err != nil {
		return false
	}

	now, err := os.Stat(l.path)

	return err == nil && os.SameFile(locked, now)
}

// Owner is the process that has a lock, as it wrote it in the file.
type Owner struct {
	PID     int    `json:"pid"`
	Version string `json:"version"`
}

// SetOwner writes who has the lock in the locked file, for LoadOwner.
func (l *Lock) SetOwner(o Owner) error {
	data, err := json.Marshal(o)
	if err != nil {
		return fmt.Errorf("write %s: %w", l.path, err)
	}

	// In place: a rename would put a file there that nobody has locked.
	if err := l.f.Truncate(0); err != nil {
		return fmt.Errorf("write %s: %w", l.path, err)
	}

	if _, err := l.f.WriteAt(append(data, '\n'), 0); err != nil {
		return fmt.Errorf("write %s: %w", l.path, err)
	}

	return nil
}

// LoadOwner reads who wrote the lock file name last: the process that has the
// lock, or the one that had it last. It's zero when the file doesn't say.
func (s Store) LoadOwner(name string) Owner {
	var o Owner
	if err := s.read(name, &o); err != nil {
		return Owner{}
	}

	return o
}

// Unlock releases the lock.
func (l *Lock) Unlock() {
	// Closing alone keeps it until a program being started has closed its copy.
	_ = flock(l.f, syscall.LOCK_UN)
	_ = l.f.Close()
}

func flock(f *os.File, how int) error {
	conn, err := f.SyscallConn()
	if err != nil {
		return err
	}

	var locked error

	err = conn.Control(func(fd uintptr) {
		for {
			//nolint:gosec // a file descriptor fits an int
			if locked = syscall.Flock(int(fd), how); !errors.Is(locked, syscall.EINTR) {
				return
			}
		}
	})

	return errors.Join(err, locked)
}
