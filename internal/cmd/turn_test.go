package cmd

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/specsnl/specs-agentic-mode/internal/infra/infratest"
	"github.com/specsnl/specs-agentic-mode/internal/launchd"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

// other is another sam on the same Mac, with its own record of what it ran.
func (h *harness) other() *harness {
	o := *h
	o.runner = &infratest.Runner{Handle: h.runner.Handle}

	return &o
}

// checked reports whether the watcher looked for the adapters, which only a
// check on an installed profile does.
func (h *harness) checked() bool {
	return slices.ContainsFunc(h.runner.Calls(), func(c infratest.Call) bool { return c.Command.Name == mac.Ifconfig })
}

// startWatch starts sam watch, and returns a function that stops it and returns
// what it wrote.
func (h *harness) startWatch(t *testing.T) (stop func() string) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan string)

	go func() {
		_, stderr, err := h.runContext(ctx, "watch")
		if err != nil {
			t.Errorf("watch = %v", err)
		}

		done <- stderr
	}()

	return func() string {
		cancel()

		return <-done
	}
}

// holdTurn takes the lock as another watcher would.
func (h *harness) holdTurn(o state.Owner) *state.Lock {
	h.t.Helper()

	l, err := h.store().TryLock(state.WatcherFile)
	if err != nil {
		h.t.Fatal(err)
	}

	if err := l.SetOwner(o); err != nil {
		h.t.Fatal(err)
	}

	return l
}

func (h *harness) setSource(s mac.Source) {
	h.mac.Set(func(st *mac.State) { st.Supply.Source = s })
}

// Two watchers: the first acts, the second only once the first is gone.
func TestTurn_TwoWatchers(t *testing.T) {
	first := newHarness(t)
	first.installed("hybrid")

	second := first.other()

	synctest.Test(t, func(t *testing.T) {
		stopFirst := first.startWatch(t)

		time.Sleep(time.Second)

		if o, want := first.store().LoadOwner(state.WatcherFile), (state.Owner{PID: os.Getpid(), Version: Version}); o != want {
			t.Errorf("the lock file says %+v, want %+v", o, want)
		}

		stopSecond := second.startWatch(t)

		first.setSource(mac.Battery)
		time.Sleep(5 * time.Minute)

		off := []string{"pmset -a disablesleep 0"}
		if !slices.Equal(first.changes(), off) || second.changes() != nil || second.checked() {
			t.Errorf("the first did %q, the second %q and checked %v; want only the first to act",
				first.changes(), second.changes(), second.checked())
		}

		// Between two checks of the first, so the second finds it.
		first.setSource(mac.Power)
		stopFirst()
		time.Sleep(2 * turnPoll)

		if on := []string{"pmset -a disablesleep 1"}; !slices.Equal(second.changes(), on) {
			t.Errorf("after the first stopped the second did %q, want %q", second.changes(), on)
		}

		stderr := stopSecond()
		if strings.Count(stderr, "waiting: process ") != 1 || strings.Count(stderr, "watching, version") != 1 {
			t.Errorf("the second says %s, want that it waits, and then watches", stderr)
		}
	})
}

// While another process is the watcher, this one says which one once, leaves
// the log alone, and stops at once.
func TestTurn_Waits(t *testing.T) {
	h := newHarness(t)
	h.installed("hybrid")
	h.setSource(mac.Battery)

	log := h.watcherLog(strings.Repeat("line\n", launchd.LogLimit/5))

	synctest.Test(t, func(t *testing.T) {
		defer h.holdTurn(state.Owner{PID: 924, Version: "0.2.0"}).Unlock()

		stop := h.startWatch(t)

		time.Sleep(5 * time.Minute)

		start := time.Now()
		stderr := stop()

		if took := time.Since(start); took != 0 {
			t.Errorf("it took %s to stop", took)
		}

		if want := "waiting: process 924, version 0.2.0, is the watcher"; strings.Count(stderr, want) != 1 ||
			strings.Contains(stderr, "watching") {
			t.Errorf("stderr = %s, want %q once", stderr, want)
		}
	})

	if h.changes() != nil || h.checked() {
		t.Errorf("while it waited it did %q, and checked %v", h.changes(), h.checked())
	}

	if info, err := os.Stat(log); err != nil || info.Size() < launchd.LogLimit-5 {
		t.Errorf("while it waited it trimmed the log to %+v, %v", info, err)
	}
}

// A lock file that a killed watcher left says nothing.
func TestTurn_LeftoverFile(t *testing.T) {
	h := newHarness(t)
	h.installed("hybrid")
	h.setSource(mac.Battery)

	for _, content := range []string{`{"pid":924,"version":"a much longer version than this one"}`, "half a li"} {
		if err := os.WriteFile(h.store().Path(state.WatcherFile), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}

		synctest.Test(t, func(t *testing.T) {
			stop := h.startWatch(t)

			time.Sleep(time.Second)

			if o := h.store().LoadOwner(state.WatcherFile); o.PID != os.Getpid() || o.Version != Version {
				t.Errorf("after %q the lock file says %+v", content, o)
			}

			if stderr := stop(); strings.Contains(stderr, "waiting") {
				t.Errorf("after %q: %s", content, stderr)
			}
		})
	}

	if h.changes() == nil {
		t.Error("the watcher did nothing")
	}
}

// Otherwise launchd's watcher could wait on as the old version after an upgrade.
func TestTurn_ReplacedWhileWaiting(t *testing.T) {
	h := newHarness(t)
	h.installed("hybrid")

	h.exe = h.home + "/specs-agentic-mode"
	if err := os.WriteFile(h.exe, []byte("old"), 0o755); err != nil { //nolint:gosec // a binary
		t.Fatal(err)
	}

	synctest.Test(t, func(t *testing.T) {
		defer h.holdTurn(state.Owner{PID: 924, Version: "0.2.0"}).Unlock()

		go func() {
			time.Sleep(time.Minute)

			if err := os.WriteFile(h.exe, []byte("upgraded"), 0o755); err != nil { //nolint:gosec // a binary
				t.Error(err)
			}
		}()

		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
		defer cancel()

		_, stderr, err := h.runContext(ctx, "watch")
		if err != nil || ctx.Err() != nil || !strings.HasSuffix(stderr, "sam was replaced: exiting, launchd starts the new version\n") {
			t.Errorf("watch = %v, context %v: %s; want it to exit by itself", err, ctx.Err(), stderr)
		}
	})
}

// A watcher launchd didn't start lives through an uninstall and a new install.
// Its lock is on a file that's gone, so it's the next one that acts.
func TestTurn_Reinstalled(t *testing.T) {
	for _, gone := range []time.Duration{0, 5 * time.Minute} {
		t.Run(gone.String(), func(t *testing.T) {
			h := newHarness(t)
			h.installed("hybrid")

			synctest.Test(t, func(t *testing.T) {
				stop := h.startWatch(t)

				time.Sleep(time.Second)

				if err := h.store().Remove(); err != nil {
					t.Fatal(err)
				}

				time.Sleep(gone)

				if _, err := os.Stat(h.store().Dir); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("the watcher put the state directory back: %v", err)
				}

				h.installed("hybrid")
				h.setSource(mac.Battery)

				held := h.holdTurn(state.Owner{PID: 924, Version: "0.2.0"})

				time.Sleep(5 * time.Minute)

				if h.changes() != nil {
					t.Errorf("without the new lock it did %q", h.changes())
				}

				held.Unlock()
				time.Sleep(2 * turnPoll)

				if h.changes() == nil {
					t.Error("it didn't take over")
				}

				stderr := stop()

				for want, times := range map[string]int{
					"no installation in ": min(1, int(gone)), "waiting: process 924": 1, "watching, version ": 2,
				} {
					if n := strings.Count(stderr, want); n != times {
						t.Errorf("stderr has %q %d times, want %d:\n%s", want, n, times, stderr)
					}
				}
			})
		})
	}
}
