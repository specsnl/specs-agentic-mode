package cmd

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/specsnl/specs-agentic-mode/internal/state"
)

const (
	// lockTimeout is how long a command waits for another sam to finish. A
	// switch takes a few seconds, and up to about 15 when macOS is slow to turn
	// SSH on or off.
	lockTimeout = 30 * time.Second

	// checkTimeout ends a check of the watcher that hangs on a program, so it
	// doesn't keep the lock.
	checkTimeout = time.Minute
)

// ErrBusy is another sam that kept the state locked for all of lockTimeout.
var ErrBusy = errors.New("another sam is still changing the settings")

// lockState takes the lock that everything holds from reading the state until
// it's saved. A command that calls it reads the state after it, and only once:
// taking it again would wait for itself. Without a state directory it returns
// state.ErrNotInstalled.
func (d deps) lockState(ctx context.Context) (unlock func(), err error) {
	store, err := state.Open(d.env)
	if err != nil {
		return nil, err
	}

	l, err := store.Lock(ctx, state.LockFile, lockTimeout)
	if errors.Is(err, state.ErrLocked) {
		return nil, fmt.Errorf("%w after %s: try again once it's done", ErrBusy, lockTimeout)
	}

	if err != nil {
		return nil, err
	}

	return l.Unlock, nil
}

// lockNewState is lockState for install, which makes the state directory.
func (d deps) lockNewState(ctx context.Context) (unlock func(), err error) {
	store, err := state.Open(d.env)
	if err != nil {
		return nil, err
	}

	for {
		if err := store.Create(); err != nil {
			return nil, err
		}

		// An uninstall that had the lock removed the directory: make it again.
		if unlock, err = d.lockState(ctx); !errors.Is(err, state.ErrNotInstalled) {
			return unlock, err
		}
	}
}
