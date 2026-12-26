package state_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/specsnl/specs-agentic-mode/internal/infra"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

func lockStore(t *testing.T) state.Store {
	t.Helper()

	s := state.Store{Dir: t.TempDir() + "/state"}
	if err := s.Create(); err != nil {
		t.Fatal(err)
	}

	return s
}

func tryLock(t *testing.T, s state.Store) *state.Lock {
	t.Helper()

	l, err := s.TryLock(state.LockFile)
	if err != nil {
		t.Fatal(err)
	}

	return l
}

func TestLock(t *testing.T) {
	s := lockStore(t)
	l := tryLock(t, s)

	if _, err := s.TryLock(state.LockFile); !errors.Is(err, state.ErrLocked) {
		t.Errorf("a second TryLock = %v, want ErrLocked", err)
	}

	l.Unlock()
	tryLock(t, s).Unlock()
}

func TestLock_NoStateDirectory(t *testing.T) {
	s := state.Store{Dir: t.TempDir() + "/state"}

	if _, err := s.Lock(t.Context(), state.LockFile, time.Minute); !errors.Is(err, state.ErrNotInstalled) {
		t.Errorf("Lock = %v, want ErrNotInstalled", err)
	}

	if _, err := os.Stat(s.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Lock made the state directory: %v", err)
	}
}

func TestLock_Waits(t *testing.T) {
	stop := errors.New("stop")

	for _, tt := range []struct {
		name  string
		after func(l *state.Lock, cancel context.CancelCauseFunc)
		want  error
		took  time.Duration
	}{
		{"until it's free", func(l *state.Lock, _ context.CancelCauseFunc) { l.Unlock() }, nil, time.Second},
		{"until Ctrl-C", func(_ *state.Lock, cancel context.CancelCauseFunc) { cancel(stop) }, stop, time.Second},
		{"up to the limit", func(*state.Lock, context.CancelCauseFunc) {}, state.ErrLocked, 5 * time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := lockStore(t)

			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancelCause(t.Context())
				defer cancel(nil)

				held := tryLock(t, s)
				defer held.Unlock()

				start := time.Now()

				go func() {
					time.Sleep(time.Second)
					tt.after(held, cancel)
				}()

				l, err := s.Lock(ctx, state.LockFile, 5*time.Second)
				if !errors.Is(err, tt.want) {
					t.Errorf("Lock = %v, want %v", err, tt.want)
				}

				if l != nil {
					l.Unlock()
				}

				if took := time.Since(start); took < tt.took || took > tt.took+200*time.Millisecond {
					t.Errorf("it took %s, want %s", took, tt.took)
				}
			})
		})
	}
}

// An uninstall removes the locked file while another process waits for it: the
// waiter must not end up with a lock nobody else sees, or put the directory back.
func TestLock_WaitsThroughAnUninstall(t *testing.T) {
	for _, reinstalled := range []bool{false, true} {
		t.Run(fmt.Sprintf("reinstalled %v", reinstalled), func(t *testing.T) {
			s := lockStore(t)

			synctest.Test(t, func(t *testing.T) {
				held := tryLock(t, s)

				go func() {
					// Between two tries, so none comes before Create.
					time.Sleep(1050 * time.Millisecond)

					if err := s.Remove(); err != nil {
						t.Error(err)
					}

					if held.Current() {
						t.Error("the lock is current after Remove")
					}

					if reinstalled {
						if err := s.Create(); err != nil {
							t.Error(err)
						}
					}

					held.Unlock()
				}()

				l, err := s.Lock(t.Context(), state.LockFile, 5*time.Second)

				if !reinstalled {
					if _, stat := os.Stat(s.Dir); !errors.Is(err, state.ErrNotInstalled) || !errors.Is(stat, os.ErrNotExist) {
						t.Errorf("Lock = %v, the directory: %v; want ErrNotInstalled and none", err, stat)
					}

					return
				}

				if err != nil {
					t.Fatal(err)
				}

				defer l.Unlock()

				if _, err := s.TryLock(state.LockFile); !errors.Is(err, state.ErrLocked) {
					t.Errorf("a new process gets %v, want ErrLocked", err)
				}
			})
		})
	}
}

// lockHelper is the state directory TestLockHelper locks, in a process of its own.
const lockHelper = "SAM_TEST_LOCK_HELPER"

// TestLockHelper is no test: it's sam in the tests below. It takes the lock,
// starts a program, prints that one's process ID and is killed.
func TestLockHelper(t *testing.T) {
	dir := os.Getenv(lockHelper)
	if dir == "" {
		t.Skip("run by the other tests")
	}

	tryLock(t, state.Store{Dir: dir})

	err := infra.ExecRunner{}.Stream(t.Context(), infra.Command{
		Name: "/bin/sh", Args: []string{"-c", "echo $$; exec sleep 60"},
	}, func(pid string) {
		fmt.Println("pid", pid)

		_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
	})
	t.Errorf("Stream = %v, want to be killed before it returns", err)
}

// A killed sam leaves the file but not the lock, also while a program it
// started still runs, as pmset -g pslog does under the watcher.
func TestLock_AfterAKill(t *testing.T) {
	s := lockStore(t)
	t.Setenv(lockHelper, s.Dir)

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	out, err := infra.ExecRunner{Stderr: t.Output()}.Output(t.Context(), infra.Command{Name: exe, Args: []string{"-test.run=^TestLockHelper$"}})
	if err == nil {
		t.Fatalf("the helper wasn't killed: %s", out)
	}

	_, after, _ := strings.Cut(string(out), "pid ")
	line, _, _ := strings.Cut(after, "\n")

	pid, err := strconv.Atoi(line)
	if err != nil {
		t.Fatalf("no process ID in %q", out)
	}

	defer syscall.Kill(pid, syscall.SIGKILL) //nolint:errcheck // it may be gone

	if _, err := os.Stat(s.Path(state.LockFile)); err != nil {
		t.Errorf("the lock file is gone: %v", err)
	}

	l, err := s.TryLock(state.LockFile)
	if err != nil {
		t.Fatalf("TryLock after the kill = %v", err)
	}
	defer l.Unlock()

	if err := syscall.Kill(pid, 0); err != nil {
		t.Errorf("the program the helper started is gone, so this proves nothing: %v", err)
	}
}

// What an earlier Remove left behind goes with the next one.
func TestRemove_Leftover(t *testing.T) {
	s := lockStore(t)

	if err := os.MkdirAll(s.Dir+".removed/x", 0o700); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if err := s.Remove(); err != nil {
			t.Fatal(err)
		}
	}

	for _, dir := range []string{s.Dir, s.Dir + ".removed"} {
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is still there: %v", dir, err)
		}
	}
}
