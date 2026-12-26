package cmd

import (
	"context"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/specsnl/specs-agentic-mode/internal/config"
	"github.com/specsnl/specs-agentic-mode/internal/infra"
	"github.com/specsnl/specs-agentic-mode/internal/infra/infratest"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

// slowHelper makes every helper call take a second, so what runs at the same
// time gets in between, unless it waits for the lock.
func (h *harness) slowHelper() {
	handle := h.runner.Handle
	h.runner.Handle = func(c infratest.Call) ([]byte, error) {
		if c.Command.Name == sudo {
			time.Sleep(time.Second)
		}

		return handle(c)
	}
}

// consistent fails the test unless the Mac has the settings of the active
// profile, and returns its name.
func (h *harness) consistent() string {
	h.t.Helper()

	stdout, _, err := h.run("status")
	if err != nil || !strings.Contains(stdout, "The live settings are as expected.") {
		h.t.Errorf("status = %v:\n%s", err, stdout)
	}

	active, _, err := h.store().LoadActive()
	if err != nil {
		h.t.Error(err)
	}

	return active.Profile
}

// holdLock takes the lock as another sam would.
func (h *harness) holdLock() *state.Lock {
	h.t.Helper()

	l, err := h.store().TryLock(state.LockFile)
	if err != nil {
		h.t.Fatal(err)
	}

	return l
}

func TestLock_TwoSwitches(t *testing.T) {
	for _, tt := range []struct {
		name, active string
		first        []string
		second       []string
		want         string
	}{
		{"use and use", "laptop", []string{"use", "server"}, []string{"use", "hybrid"}, "hybrid"},
		{"use and base save", "laptop", []string{"use", "server"}, []string{"base", "save"}, "server"},
		{"use and install", "laptop", []string{"use", "server"}, []string{"install"}, "server"},
		{"install and use", "", []string{"install"}, []string{"use", "server"}, "server"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			if tt.active != "" {
				h.installed(tt.active)
			}

			base := h.mac.State().Settings

			h.slowHelper()

			synctest.Test(t, func(t *testing.T) {
				go func() {
					if _, _, err := h.run(tt.first...); err != nil {
						t.Errorf("%q = %v", tt.first, err)
					}
				}()

				time.Sleep(500 * time.Millisecond)

				if _, _, err := h.run(tt.second...); err != nil {
					t.Errorf("%q = %v", tt.second, err)
				}
			})

			if got := h.consistent(); got != tt.want {
				t.Errorf("the active profile is %s, want %s", got, tt.want)
			}

			if saved, err := h.store().LoadBase(); err != nil || !reflect.DeepEqual(saved.Settings, base) {
				t.Errorf("the base is %+v, %v; want %+v", saved.Settings, err, base)
			}
		})
	}
}

// A use while the watcher switches: it waits, and has the last word.
func TestLock_UseDuringAnAutomaticSwitch(t *testing.T) {
	h := newHarness(t)
	h.installed("hybrid")
	h.mac.Set(func(st *mac.State) {
		st.Supply = mac.Supply{Source: mac.Battery, BatteryPercent: new(5)}
		st.Settings.DisableSleep = false
	})
	h.slowHelper()

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go func() {
			time.Sleep(500 * time.Millisecond)

			if _, _, err := h.run("use", "--force", "server"); err != nil {
				t.Errorf("use = %v", err)
			}

			cancel()
		}()

		if _, stderr, err := h.runContext(ctx, "watch"); err != nil || !strings.Contains(stderr, "switching to laptop") {
			t.Errorf("watch = %v, %s; want a switch", err, stderr)
		}
	})

	if got := h.consistent(); got != "server" {
		t.Errorf("the active profile is %s, want server", got)
	}
}

func TestLock_Busy(t *testing.T) {
	for _, args := range [][]string{{"use", "server"}, {"base", "save"}, {"install"}, {"uninstall"}} {
		t.Run(args[0], func(t *testing.T) {
			h := newHarness(t)
			h.installed("laptop")

			synctest.Test(t, func(t *testing.T) {
				defer h.holdLock().Unlock()

				if _, _, err := h.run(args...); !errors.Is(err, ErrBusy) {
					t.Errorf("%q = %v, want ErrBusy", args, err)
				}

				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()

				start := time.Now()

				if _, _, err := h.runContext(ctx, args...); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != time.Second {
					t.Errorf("cancelled, %q = %v after %s", args, err, time.Since(start))
				}
			})

			if h.changes() != nil || !h.watching {
				t.Errorf("without the lock it did %q", h.changes())
			}
		})
	}
}

// Reading takes no lock.
func TestLock_Status(t *testing.T) {
	h := newHarness(t)
	h.installed("server")

	defer h.holdLock().Unlock()

	h.consistent()
}

// An uninstall that was first removes the state for good: what waited finds
// nothing installed.
func TestLock_UseAfterAnUninstall(t *testing.T) {
	h := newHarness(t)
	h.installed("server")
	h.slowHelper()

	synctest.Test(t, func(t *testing.T) {
		go func() {
			if _, _, err := h.run("uninstall"); err != nil {
				t.Errorf("uninstall = %v", err)
			}
		}()

		time.Sleep(500 * time.Millisecond)

		if _, _, err := h.run("use", "hybrid"); !errors.Is(err, state.ErrNotInstalled) {
			t.Errorf("use = %v, want ErrNotInstalled", err)
		}
	})

	if _, err := os.Stat(h.store().Dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the state directory is back: %v", err)
	}
}

// uninstall and install stop the watcher while they have the lock, so one that
// waits for it has to stop at once.
func TestLock_WatcherStopsWhileWaiting(t *testing.T) {
	h := newHarness(t)
	h.installed("hybrid")
	h.mac.Set(func(st *mac.State) { st.Supply.Source = mac.Battery })

	synctest.Test(t, func(t *testing.T) {
		defer h.holdLock().Unlock()

		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()

		start := time.Now()

		_, stderr, err := h.runContext(ctx, "watch")
		if took := time.Since(start); err != nil || took != 10*time.Second {
			t.Errorf("watch = %v after %s", err, took)
		}

		if !strings.HasSuffix(stderr, " watching, version "+Version+"\n") {
			t.Errorf("stderr = %q, want nothing after the start", stderr)
		}
	})

	if h.changes() != nil {
		t.Errorf("without the lock the watcher did %q", h.changes())
	}
}

// A watcher that can't get the lock says so, and checks once it's free.
func TestLock_WatcherGoesOn(t *testing.T) {
	h := newHarness(t)
	h.installed("hybrid")
	h.mac.Set(func(st *mac.State) { st.Supply.Source = mac.Battery })

	synctest.Test(t, func(t *testing.T) {
		held := h.holdLock()

		go func() {
			time.Sleep(lockTimeout + time.Second)
			held.Unlock()
		}()

		ctx, cancel := context.WithTimeout(t.Context(), 3*lockTimeout)
		defer cancel()

		_, stderr, err := h.runContext(ctx, "watch")
		if err != nil || strings.Count(stderr, ErrBusy.Error()) != 1 {
			t.Errorf("watch = %v, %s", err, stderr)
		}
	})

	if got := h.mac.State().Settings.DisableSleep; got {
		t.Error("the watcher didn't check after the lock was free")
	}
}

// hangingRunner never answers a notification.
type hangingRunner struct{ infra.Runner }

func (r hangingRunner) Output(ctx context.Context, c infra.Command) ([]byte, error) {
	if c.Name == "/usr/bin/osascript" {
		<-ctx.Done()

		return nil, ctx.Err()
	}

	return r.Runner.Output(ctx, c)
}

func TestLock_CheckThatHangs(t *testing.T) {
	h := newHarness(t)
	h.installed("hybrid")
	h.mac.Set(func(st *mac.State) { st.Supply = mac.Supply{Source: mac.Battery, BatteryPercent: new(5)} })

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go func() {
			time.Sleep(checkTimeout + time.Second)
			h.holdLock().Unlock()
			cancel()
		}()

		d := h.deps()
		d.runner = hangingRunner{h.runner}

		root := newRootCmd(d)
		root.SetOut(io.Discard)
		root.SetErr(io.Discard)
		root.SetArgs([]string{"watch"})

		if err := root.ExecuteContext(ctx); err != nil {
			t.Errorf("watch = %v", err)
		}
	})
}

// The state directory was missing when the check began, so it has no lock, and
// what an install has written since isn't to act on.
func TestWatchEnv_LoadUnlocked(t *testing.T) {
	h := newHarness(t)
	h.installed("server")

	snap, err := watchEnv{d: h.deps(), cmd: newRootCmd(h.deps()), unlocked: true}.Load(t.Context(), config.Default())
	if err != nil || snap.Active != nil || snap.NotInstalledIn != h.store().Dir {
		t.Errorf("Load = %+v, %v; want nothing installed", snap, err)
	}
}
