package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/specsnl/specs-agentic-mode/internal/config"
	"github.com/specsnl/specs-agentic-mode/internal/launchd"
	"github.com/specsnl/specs-agentic-mode/internal/state"
	"github.com/specsnl/specs-agentic-mode/internal/watch"
)

// turnPoll is how often a waiting watcher looks whether the lock is free.
const turnPoll = time.Second

// errReplaced ends the wait of a watcher whose binary was replaced.
var errReplaced = errors.New("sam was replaced")

// turn is a watcher's place among the watchers with the same state directory:
// the one with the lock acts, and the others wait until it's gone.
type turn struct {
	d      deps
	cmd    *cobra.Command
	binary *launchd.Binary

	env *watchEnv
	w   *watch.Watcher

	// lock makes this the watcher that acts; nil while it isn't.
	lock *state.Lock

	// started runs once, when this watcher first acts.
	started func()
}

func (d deps) newTurn(cmd *cobra.Command, binary *launchd.Binary, started func()) *turn {
	t := &turn{d: d, cmd: cmd, binary: binary, env: &watchEnv{d: d, cmd: cmd}, started: started}
	t.w = t.watcher()

	return t
}

func (t *turn) watcher() *watch.Watcher {
	return &watch.Watcher{Env: t.env, Now: t.d.clock, Log: t.cmd.ErrOrStderr()}
}

func (t *turn) logf(format string, args ...any) {
	fmt.Fprintf(t.cmd.ErrOrStderr(), "%s %s\n", t.d.clock().Format(time.DateTime), fmt.Sprintf(format, args...))
}

// check waits until this is the watcher that acts, and runs one check with the
// state locked, so a switch by hand comes before or after it, never halfway.
func (t *turn) check(ctx context.Context) error {
	for {
		if t.lock == nil {
			if err := t.await(ctx); err != nil || ctx.Err() != nil {
				return err
			}
		}

		t.d.trimLog()

		if t.env.unlocked = t.lock == nil; t.env.unlocked {
			return t.w.Check(ctx)
		}

		unlock, err := t.d.lockState(ctx)

		switch {
		case ctx.Err() != nil && err != nil:
			return nil
		case err != nil && !errors.Is(err, state.ErrNotInstalled):
			return err
		case err == nil && t.lock.Current():
			defer unlock()

			ctx, cancel := context.WithTimeout(ctx, checkTimeout)
			defer cancel()

			return t.w.Check(ctx)
		case err == nil:
			unlock()
		}

		// An uninstall removed the state directory with the lock in it. After a
		// new install the lock is another file, which another watcher may have.
		t.end()
	}
}

// await returns once this watcher has the lock, or without it when there is no
// state directory: then nothing is installed, so there is nothing to do either.
// It does nothing else until then, but still stops when its binary was replaced.
func (t *turn) await(ctx context.Context) error {
	store, err := state.Open(t.d.env)
	if err != nil {
		return err
	}

	var said string

	for looked := time.Now(); ; {
		t.lock, err = store.TryLock(state.WatcherFile)

		switch {
		case err == nil:
			t.begin()

			return nil
		case errors.Is(err, state.ErrNotInstalled):
			return nil
		case !errors.Is(err, state.ErrLocked):
			return err
		}

		if by := ownerText(store.LoadOwner(state.WatcherFile)); by != said {
			said = by
			t.logf("waiting: %s is the watcher, and this one takes over when it stops", by)
		}

		// Replaced takes a new file found by two looks in a row, so not too close
		// together.
		if time.Since(looked) >= config.Default().Watch.Interval() {
			looked = time.Now()

			if t.binary.Replaced() {
				return errReplaced
			}
		}

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(turnPoll):
		}
	}
}

// begin makes this the watcher that acts, with nothing remembered from an
// installation before this one.
func (t *turn) begin() {
	t.w = t.watcher()

	if err := t.lock.SetOwner(state.Owner{PID: os.Getpid(), Version: Version}); err != nil {
		t.logf("%v", err)
	}

	t.logf("watching, version %s", Version)

	if t.started != nil {
		t.started()
		t.started = nil
	}
}

// end gives up the lock, if this watcher has it.
func (t *turn) end() {
	if t.lock != nil {
		t.lock.Unlock()
		t.lock = nil
	}
}

func ownerText(o state.Owner) string {
	if o.PID == 0 {
		return "another process"
	}

	return fmt.Sprintf("process %d, version %s,", o.PID, o.Version)
}
