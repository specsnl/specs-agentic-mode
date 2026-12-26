package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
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

// Processes as ps shows them: started by hand, and of another user.
const (
	byHand    = " 1200   501 specs-agentic-mo sam watch"
	otherUser = " 1300   502 specs-agentic-mo /opt/homebrew/bin/sam watch"
)

func TestStatus_Watcher(t *testing.T) {
	const missing = "your watcher doesn't run"

	for _, tt := range []struct {
		name         string
		notInstalled bool
		prepare      func(h *harness)
		wantLine     string
		want         statusWatcher
		wantWarnings []string
	}{
		{
			name:     "running",
			wantLine: "running, version dev (process 924)",
			want:     statusWatcher{Running: true, PID: 924, Version: Version},
		},
		{
			name:         "none",
			prepare:      func(h *harness) { h.watching = false },
			wantLine:     "not running",
			wantWarnings: []string{missing},
		},
		{
			name:         "none, before install",
			notInstalled: true,
			wantLine:     "not running",
		},
		{
			name:     "two",
			prepare:  func(h *harness) { h.processes = []string{byHand} },
			wantLine: "running, version dev (process 924)",
			want:     statusWatcher{Running: true, PID: 924, Version: Version, Others: []statusProcess{{PID: 1200}}},
			wantWarnings: []string{
				"2 watchers run (process 924, process 1200): stop the ones that `sam install` didn't start",
			},
		},
		{
			name:     "one of another user as well",
			prepare:  func(h *harness) { h.processes = []string{otherUser} },
			wantLine: "running, version dev (process 924)",
			want:     statusWatcher{Running: true, PID: 924, Version: Version, Others: []statusProcess{{PID: 1300, OtherUser: true}}},
			wantWarnings: []string{
				"2 watchers run (process 924, process 1300 of another user): only one user of a Mac should have sam installed",
			},
		},
		{
			name:         "only another user's",
			prepare:      func(h *harness) { h.watching, h.processes = false, []string{otherUser} },
			wantLine:     "not running",
			want:         statusWatcher{Others: []statusProcess{{PID: 1300, OtherUser: true}}},
			wantWarnings: []string{missing},
		},
		{
			name: "another version",
			prepare: func(h *harness) {
				h.version = "0.2.0"
				h.writeOwner()
			},
			wantLine:     "running, version 0.2.0 (process 924)",
			want:         statusWatcher{Running: true, PID: 924, Version: "0.2.0"},
			wantWarnings: []string{"the watcher (process 924) runs version 0.2.0, and this sam is dev: after an upgrade it restarts by itself"},
		},
		{
			name: "from before the lock",
			prepare: func(h *harness) {
				if err := os.Remove(h.store().Path(state.WatcherFile)); err != nil {
					t.Fatal(err)
				}
			},
			wantLine:     "running, version unknown (process 924)",
			want:         statusWatcher{Running: true, PID: 924},
			wantWarnings: []string{"the version of the watcher (process 924) is unknown"},
		},
		{
			name: "the one by hand has the lock",
			prepare: func(h *harness) {
				h.processes = []string{byHand}
				h.holdTurn(state.Owner{PID: 1200, Version: Version}).Unlock()
			},
			wantLine:     "running, version dev (process 1200)",
			want:         statusWatcher{Running: true, PID: 1200, Version: Version, Others: []statusProcess{{PID: 924}}},
			wantWarnings: []string{"2 watchers run (process 924, process 1200)"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			if !tt.notInstalled {
				h.installed("hybrid")
			}

			if tt.prepare != nil {
				tt.prepare(h)
			}

			stdout, _, err := h.run("status")
			if err != nil || !strings.Contains(stdout, "Watcher:         "+tt.wantLine+"\n") {
				t.Errorf("status = %v, want the watcher %s:\n%s", err, tt.wantLine, stdout)
			}

			asJSON, _, err := h.run("status", "--json")
			if err != nil {
				t.Fatal(err)
			}

			var got status
			if err := json.Unmarshal([]byte(asJSON), &got); err != nil {
				t.Fatal(err)
			}

			if tt.want.Others == nil {
				tt.want.Others = []statusProcess{}
			}

			if got.Watcher == nil || !reflect.DeepEqual(*got.Watcher, tt.want) {
				t.Errorf("watcher = %+v, want %+v", got.Watcher, tt.want)
			}

			if !slices.EqualFunc(got.Warnings, tt.wantWarnings, strings.HasPrefix) {
				t.Errorf("warnings = %q, want %q", got.Warnings, tt.wantWarnings)
			}

			for _, warning := range got.Warnings {
				if !strings.Contains(stdout, "warning: "+warning+"\n") {
					t.Errorf("status doesn't warn %q:\n%s", warning, stdout)
				}
			}
		})
	}
}

// failPS makes ps fail.
func (h *harness) failPS() {
	handle := h.runner.Handle
	h.runner.Handle = func(c infratest.Call) ([]byte, error) {
		if c.Command.Name == mac.PS {
			return nil, errors.New("boom")
		}

		return handle(c)
	}
}

// The Herdr mod shows the first warning only, so the watcher's comes before
// what else there is.
func TestStatus_ProcessesUnreadable(t *testing.T) {
	h := newHarness(t)
	h.installed("server") // warns about the adapter_mac
	h.failPS()

	stdout, _, err := h.run("status", "--json")
	if err != nil {
		t.Fatal(err)
	}

	var got status
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatal(err)
	}

	if got.Watcher != nil || len(got.Warnings) != 2 || !strings.HasPrefix(got.Warnings[0], "whether the watcher runs is unknown: ") {
		t.Errorf("watcher = %+v, warnings %q", got.Watcher, got.Warnings)
	}

	if text, _, err := h.run("status"); err != nil || !strings.Contains(text, "Watcher:         unknown\n") {
		t.Errorf("status = %v:\n%s", err, text)
	}
}

func TestInstall_ChecksTheWatcher(t *testing.T) {
	const runs = "The watcher runs, version dev (process 924).\n"

	for _, tt := range []struct {
		name       string
		prepare    func(h *harness)
		took       time.Duration
		wantStderr string // the start of it, and nothing when empty
	}{
		{name: "at once"},
		{
			name: "after a second",
			prepare: func(h *harness) {
				h.onBootstrap(func() {})

				looks := 0
				handle := h.runner.Handle
				h.runner.Handle = func(c infratest.Call) ([]byte, error) {
					if c.Command.Name == mac.PS {
						looks++
					}

					if looks == 5 && !h.watching {
						if err := h.launchctl("bootstrap"); err != nil {
							return nil, err
						}
					}

					return handle(c)
				}
			},
			took: time.Second,
		},
		{
			name:       "it doesn't run",
			prepare:    func(h *harness) { h.onBootstrap(func() {}) },
			took:       watcherStart,
			wantStderr: "warning: your watcher doesn't run",
		},
		{
			name:       "it isn't the only one",
			prepare:    func(h *harness) { h.processes = []string{byHand} },
			took:       watcherStart,
			wantStderr: "warning: 2 watchers run (process 924, process 1200)",
		},
		{
			name:       "another version",
			prepare:    func(h *harness) { h.version = "0.2.0" },
			took:       watcherStart,
			wantStderr: "warning: the watcher (process 924) runs version 0.2.0",
		},
		{
			name:       "ps fails",
			prepare:    func(h *harness) { h.failPS() },
			wantStderr: "warning: whether the watcher runs is unknown: read the processes: boom",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t)
				if tt.prepare != nil {
					tt.prepare(h)
				}

				start := time.Now()

				stdout, stderr, err := h.run("install")
				if err != nil || !strings.HasSuffix(stdout, "switches.\n") {
					t.Errorf("install = %v, %s", err, stdout)
				}

				if took := time.Since(start); took != tt.took {
					t.Errorf("it took %s, want %s", took, tt.took)
				}

				if !strings.HasPrefix(stderr, tt.wantStderr) || (stderr == "") != (tt.wantStderr == "") ||
					strings.Contains(stdout, runs) != (tt.wantStderr == "") {
					t.Errorf("stderr = %q, want %q; stdout:\n%s", stderr, tt.wantStderr, stdout)
				}
			})
		})
	}
}

// onBootstrap replaces what launchd does when it loads the agent.
func (h *harness) onBootstrap(start func()) {
	handle := h.runner.Handle
	h.runner.Handle = func(c infratest.Call) ([]byte, error) {
		if c.Command.Name == mac.Launchctl && c.Command.Args[0] == "bootstrap" {
			start()

			return nil, nil
		}

		return handle(c)
	}
}

func TestInstall_CheckStopsOnCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.onBootstrap(func() {})

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		if _, _, err := h.runContext(ctx, "install"); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("install = %v, want it to stop", err)
		}
	})
}

// uninstall stops launchd's watcher only, and names the others.
func TestUninstall_WatchersLeft(t *testing.T) {
	h := newHarness(t)
	h.installed("server")
	h.processes = []string{byHand, otherUser}

	_, stderr, err := h.run("uninstall")
	if want := "warning: a watcher still runs (process 1200, process 1300 of another user): "; err != nil || !strings.Contains(stderr, want) {
		t.Errorf("uninstall = %v, %q; want %q", err, stderr, want)
	}

	for _, c := range h.runner.Calls() {
		if c.Command.Name == mac.Launchctl && c.Command.Args[0] == "bootout" && c.Command.Args[1] != launchd.Target(h.uid) ||
			strings.Contains(c.Command.Name, "kill") {
			t.Errorf("it ran %s", c.Command)
		}
	}
}

func TestUninstall_ProcessesUnreadable(t *testing.T) {
	h := newHarness(t)
	h.installed("server")
	h.failPS()

	if _, stderr, err := h.run("uninstall"); err != nil || !strings.Contains(stderr, "warning: whether a watcher still runs is unknown: ") {
		t.Errorf("uninstall = %v, %q", err, stderr)
	}
}
