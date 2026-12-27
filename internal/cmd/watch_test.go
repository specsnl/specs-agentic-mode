package cmd

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/specsnl/specs-agentic-mode/internal/config"
	"github.com/specsnl/specs-agentic-mode/internal/infra"
	"github.com/specsnl/specs-agentic-mode/internal/infra/infratest"
	"github.com/specsnl/specs-agentic-mode/internal/launchd"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

// A power event makes the watcher check at once, and hybrid's disablesleep
// follows the source; cancelling stops it cleanly.
func TestWatch(t *testing.T) {
	h := newHarness(t)
	h.installed("hybrid")

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	checks := make(chan struct{}, 10)

	handle := h.runner.Handle
	h.runner.Handle = func(c infratest.Call) ([]byte, error) {
		if c.Command.Name == mac.Ifconfig {
			checks <- struct{}{}
		}

		return handle(c)
	}

	h.stream = func(ctx context.Context, c infra.Command, line func(string)) error {
		if c.String() != "/usr/bin/pmset -g pslog" {
			t.Errorf("stream %s", c)
		}

		<-checks // the first check is done

		h.mac.Set(func(st *mac.State) { st.Supply.Source = mac.Battery })
		line("Now drawing from 'Battery Power'")

		<-checks // the check the event caused

		cancel()
		<-ctx.Done()

		return ctx.Err()
	}

	_, stderr, err := h.runContext(ctx, "watch")
	if err != nil {
		t.Fatalf("watch: %v", err)
	}

	if want := [][]string{{"pmset", "-a", "disablesleep", "0"}}; !slices.EqualFunc(h.mac.HelperCalls(), want, slices.Equal) {
		t.Errorf("helper calls = %q, want %q", h.mac.HelperCalls(), want)
	}

	if !strings.Contains(stderr, "watching") || !strings.Contains(stderr, "on battery: disablesleep off") {
		t.Errorf("stderr = %s", stderr)
	}
}

// Unplugging a dock and plugging it back in: the lines of each power event
// cause one check, and the two don't add up to a Mac taken along. Leaving does.
func TestWatch_QuickReplug(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.writeConfig("profiles:\n  server:\n    away: { adapter_mac: \"02:00:00:00:00:99\" }\n    power_cut: null\n")
		h.installed("server")

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		var checks atomic.Int32

		handle := h.runner.Handle
		h.runner.Handle = func(c infratest.Call) ([]byte, error) {
			if c.Command.Name == mac.Ifconfig {
				checks.Add(1)
			}

			return handle(c)
		}

		active := func() string {
			a, _, err := h.store().LoadActive()
			if err != nil {
				t.Error(err)
			}

			return a.Profile
		}

		event := func(line func(string), source mac.Source) {
			h.mac.Set(func(st *mac.State) { st.Supply.Source = source })

			before := checks.Load()

			for _, l := range []string{
				"2026-12-25 12:39:46 +0100 IOPSNotificationCreateRunLoopSource",
				"Now drawing from '" + string(source) + "'",
				" -InternalBattery-0 (id=1)\t80%; present: true",
			} {
				line(l)
				time.Sleep(200 * time.Millisecond)
			}

			time.Sleep(2 * time.Second)

			if n := checks.Load() - before; n != 1 {
				t.Errorf("the event to %s caused %d checks, want 1", source, n)
			}
		}

		h.stream = func(ctx context.Context, _ infra.Command, line func(string)) error {
			time.Sleep(5 * time.Second)

			event(line, mac.Battery)
			event(line, mac.Battery)
			event(line, mac.Power)

			if got := active(); got != "server" {
				t.Errorf("a quick replug switched to %s", got)
			}

			event(line, mac.Battery)
			time.Sleep(time.Minute)

			if got := active(); got != "laptop" {
				t.Errorf("a minute after leaving, active = %s, want laptop", got)
			}

			cancel()

			return ctx.Err()
		}

		d := h.deps()
		d.now = time.Now

		root := newRootCmd(d)
		root.SetOut(io.Discard)
		root.SetErr(io.Discard)
		root.SetArgs([]string{"watch"})

		if err := root.ExecuteContext(ctx); err != nil {
			t.Fatalf("watch: %v", err)
		}
	})
}

// A misspelled key while the watcher runs: one notification, the switches go on
// with the last valid config, and the fix counts from the next check.
func TestWatch_InvalidConfig(t *testing.T) {
	h := newHarness(t)
	h.installed("hybrid")
	h.writeConfig("watch: { interval_seconds: 20 }\n")

	notified := func() []string {
		var messages []string

		for _, c := range h.runner.Calls() {
			if c.Command.Name == "/usr/bin/osascript" {
				messages = append(messages, c.Command.Args[len(c.Command.Args)-1])
			}
		}

		return messages
	}

	active := func() string {
		a, _, err := h.store().LoadActive()
		if err != nil {
			t.Error(err)
		}

		return a.Profile
	}

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		h.stream = func(ctx context.Context, _ infra.Command, _ func(string)) error {
			time.Sleep(5 * time.Second)
			h.writeConfig("profiles: { hybrid: { low_batery: null } }\n")
			time.Sleep(time.Minute)

			if got := notified(); len(got) != 1 || !strings.Contains(got[0], "last valid one") {
				t.Errorf("notified %q, want the invalid config once", got)
			}

			h.mac.Set(func(st *mac.State) {
				st.Supply.Source = mac.Battery
				st.Supply.BatteryPercent = new(19)
			})
			time.Sleep(20 * time.Second)

			if got := active(); got != "laptop" {
				t.Errorf("active on a low battery = %s, want laptop", got)
			}

			h.writeConfig("profiles: { laptop: { low_battery: { min_battery_percent: 20, switch_to: server } } }\n")
			time.Sleep(20 * time.Second)

			if got := active(); got != "server" {
				t.Errorf("active after the fix = %s, want server", got)
			}

			cancel()

			return ctx.Err()
		}

		_, stderr, err := h.runContext(ctx, "watch")
		if err != nil {
			t.Fatalf("watch: %v", err)
		}

		if n := strings.Count(stderr, "low_batery"); n != 1 {
			t.Errorf("the error is in the log %d times, want 1:\n%s", n, stderr)
		}
	})
}

// A switch back to a profile that is gone from the config: dropped from the
// state at the first check, without a change to the Mac.
func TestWatch_SwitchBackGone(t *testing.T) {
	h := newHarness(t)
	h.installed("laptop")

	active, _, err := h.store().LoadActive()
	if err != nil {
		t.Fatal(err)
	}

	want := active
	active.SwitchBack = &state.SwitchBack{To: "office", Reason: state.ReasonLowBattery}

	if err := h.store().SaveActive(active); err != nil {
		t.Fatal(err)
	}

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
		defer cancel()

		_, stderr, err := h.runContext(ctx, "watch")
		if err != nil {
			t.Fatalf("watch: %v", err)
		}

		if strings.Count(stderr, "office") != 1 {
			t.Errorf("stderr = %s, want one line about office", stderr)
		}
	})

	if got, _, err := h.store().LoadActive(); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("active = %+v, %v; want %+v", got, err, want)
	}

	if calls := h.mac.HelperCalls(); len(calls) != 0 {
		t.Errorf("helper calls = %q, want none", calls)
	}
}

// Without an installation the watcher says where it looked, once.
func TestWatch_NotInstalled(t *testing.T) {
	h := newHarness(t)

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
		defer cancel()

		_, stderr, err := h.runContext(ctx, "watch")
		if err != nil {
			t.Fatalf("watch: %v", err)
		}

		if want := "no installation in " + h.store().Dir; strings.Count(stderr, want) != 1 {
			t.Errorf("stderr = %q, want %q once", stderr, want)
		}
	})
}

// An upgrade during a switch: the watcher finishes the check, and exits after
// a later one.
func TestWatch_ExitsAfterAnUpgrade(t *testing.T) {
	h := newHarness(t)
	h.installed("hybrid")
	h.mac.Set(func(st *mac.State) { st.Supply.Source = mac.Battery })

	h.exe = filepath.Join(h.home, "specs-agentic-mode")
	if err := os.WriteFile(h.exe, []byte("old"), 0o755); err != nil { //nolint:gosec // a binary
		t.Fatal(err)
	}

	handle := h.runner.Handle
	h.runner.Handle = func(c infratest.Call) ([]byte, error) {
		if c.Command.Name == sudo {
			if err := os.WriteFile(h.exe, []byte("upgraded"), 0o755); err != nil { //nolint:gosec // a binary
				t.Error(err)
			}
		}

		return handle(c)
	}

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
		defer cancel()

		start := time.Now()

		_, stderr, err := h.runContext(ctx, "watch")
		if err != nil || ctx.Err() != nil {
			t.Fatalf("watch = %v, context %v; want it to exit by itself", err, ctx.Err())
		}

		if took := time.Since(start); took != config.Default().Watch.Interval() {
			t.Errorf("it exited after %s, want the check after the switch's", took)
		}

		if !strings.HasSuffix(stderr, "sam was replaced: exiting, launchd starts the new version\n") {
			t.Errorf("stderr = %s", stderr)
		}
	})

	if want := [][]string{{"pmset", "-a", "disablesleep", "0"}}; !slices.EqualFunc(h.mac.HelperCalls(), want, slices.Equal) {
		t.Errorf("helper calls = %q, want %q", h.mac.HelperCalls(), want)
	}
}

// The watcher trims its log before it checks, and checks also when it can't.
func TestWatch_TrimsTheLog(t *testing.T) {
	for name, prepare := range map[string]func(h *harness) (string, int64){
		"long": func(h *harness) (string, int64) {
			return h.watcherLog(strings.Repeat("line\n", launchd.LogLimit/5)), launchd.LogLimit / 2
		},
		"not a file": func(h *harness) (string, int64) {
			path := launchd.LogPath(h.home)
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatal(err)
			}

			return path, launchd.LogLimit
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.installed("server")
			path, limit := prepare(h)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			checked := false
			handle := h.runner.Handle
			h.runner.Handle = func(c infratest.Call) ([]byte, error) {
				if c.Command.Name == mac.Ifconfig {
					checked = true

					if info, err := os.Stat(path); err != nil || info.Size() >= limit {
						t.Errorf("at the check, the log is %+v, %v; want it below %d bytes", info, err, limit)
					}

					cancel()
				}

				return handle(c)
			}

			if _, _, err := h.runContext(ctx, "watch"); err != nil || !checked {
				t.Errorf("watch = %v, checked %v", err, checked)
			}
		})
	}
}

func TestWatchEnv_Notify(t *testing.T) {
	h := newHarness(t)

	root := newRootCmd(deps{runner: h.runner})

	if err := (watchEnv{d: deps{runner: h.runner}, cmd: root}).Notify(t.Context(), `Say "hi"`); err != nil {
		t.Fatal(err)
	}

	c := h.runner.Calls()[0].Command
	if c.Name != "/usr/bin/osascript" || c.Args[len(c.Args)-1] != `Say "hi"` {
		t.Errorf("notify runs %s", c)
	}
}

// The power cut is saved next to the active profile, so uninstall removes it
// with the state directory.
func TestWatchEnv_PowerCut(t *testing.T) {
	h := newHarness(t)
	h.installed("server")

	env := watchEnv{d: h.deps(), cmd: newRootCmd(h.deps())}

	if c, err := env.LoadPowerCut(); c != nil || err != nil {
		t.Errorf("LoadPowerCut without one = %+v, %v", c, err)
	}

	want := &state.PowerCut{Profile: "server", Since: h.now, Slept: true}
	if err := env.SavePowerCut(want); err != nil {
		t.Fatal(err)
	}

	if saved, err := h.store().LoadPowerCut(); err != nil || !reflect.DeepEqual(saved, want) {
		t.Errorf("saved %+v, %v; want %+v", saved, err, want)
	}

	if _, _, err := h.run("uninstall"); err != nil {
		t.Fatal(err)
	}

	if c, err := env.LoadPowerCut(); c != nil || err != nil {
		t.Errorf("LoadPowerCut after uninstall = %+v, %v", c, err)
	}
}

// The Mac was started again after a power cut in server that didn't sleep it.
func TestWatch_PowerCutBeforeAReboot(t *testing.T) {
	h := newHarness(t)
	h.installed("server")
	h.mac.Set(func(st *mac.State) { st.Supply.Source = mac.Battery })

	old := &state.PowerCut{
		Profile: "server", Since: h.now.Add(-24 * time.Hour), BootSession: "00000000-0000-4000-8000-000000000099",
	}
	if err := h.store().SavePowerCut(old); err != nil {
		t.Fatal(err)
	}

	// The limit only counts when the watcher never gets to the new cut.
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	handle := h.runner.Handle
	h.runner.Handle = func(c infratest.Call) ([]byte, error) {
		// The notification about the new cut comes after it's saved.
		if c.Command.Name == "/usr/bin/osascript" {
			cancel()
		}

		return handle(c)
	}

	_, stderr, err := h.runContext(ctx, "watch")
	if err != nil {
		t.Fatalf("watch: %v", err)
	}

	if !strings.Contains(stderr, "dropping the power cut in server") {
		t.Errorf("stderr = %s", stderr)
	}

	saved, err := h.store().LoadPowerCut()
	if err != nil || saved == nil || !saved.Since.Equal(h.now) || saved.BootSession != h.mac.BootSession {
		t.Errorf("saved %+v, %v; want a cut from %s in %s", saved, err, h.now, h.mac.BootSession)
	}

	if calls := h.mac.HelperCalls(); len(calls) != 0 {
		t.Errorf("helper calls = %q, want none", calls)
	}
}

func TestWatchEnv_Idle(t *testing.T) {
	h := newHarness(t)
	h.mac.Idle = time.Minute

	idle, err := watchEnv{d: h.deps(), cmd: newRootCmd(h.deps())}.Idle(t.Context())
	if err != nil || idle != time.Minute {
		t.Errorf("Idle = %v, %v; want 1m", idle, err)
	}
}

func TestWatchEnv_ExternalScreen(t *testing.T) {
	h := newHarness(t)
	h.mac.Screen = true

	screen, err := watchEnv{d: h.deps(), cmd: newRootCmd(h.deps())}.ExternalScreen(t.Context())
	if err != nil || !screen {
		t.Errorf("ExternalScreen = %v, %v; want true", screen, err)
	}
}

func TestInstall_StartsTheWatcher(t *testing.T) {
	h := newHarness(t)

	if _, _, err := h.run("install"); err != nil {
		t.Fatal(err)
	}

	var launchctl []string

	for _, c := range h.runner.Calls() {
		if c.Command.Name == mac.Launchctl && c.Command.Args[0] != "print" {
			launchctl = append(launchctl, strings.Join(c.Command.Args, " "))
		}
	}

	want := []string{
		"bootout gui/501/nl.specs.agentic-mode.watch",
		"bootstrap gui/501 " + h.home + "/Library/LaunchAgents/nl.specs.agentic-mode.watch.plist",
	}
	if !slices.Equal(launchctl, want) {
		t.Errorf("launchctl %q, want %q", launchctl, want)
	}
}

// A switch by the watcher with switch_back on is saved with the active
// profile, status shows it, and a use by hand drops it.
func TestWatchEnv_SwitchBack(t *testing.T) {
	h := newHarness(t)
	h.installed("server")

	d := h.deps()
	root := newRootCmd(d)
	root.SetContext(t.Context())

	back := &state.SwitchBack{To: "server", Reason: state.ReasonAway}
	if _, err := (watchEnv{d: d, cmd: root}).Switch(t.Context(), config.Default(), "laptop", back); err != nil {
		t.Fatal(err)
	}

	active, ok, err := h.store().LoadActive()
	if err != nil || !ok || active.Profile != "laptop" || !reflect.DeepEqual(active.SwitchBack, back) {
		t.Fatalf("active = %+v, %v, %v", active, ok, err)
	}

	stdout, _, err := h.run("status")
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(stdout, "  switch back:  to server once on power with its adapter\n") {
		t.Errorf("status doesn't show the switch back:\n%s", stdout)
	}

	if _, _, err := h.run("use", "hybrid"); err != nil {
		t.Fatal(err)
	}

	if active, _, err := h.store().LoadActive(); err != nil || active.SwitchBack != nil {
		t.Errorf("after use, active = %+v, %v", active, err)
	}
}
