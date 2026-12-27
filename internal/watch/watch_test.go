package watch_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/specsnl/specs-agentic-mode/internal/config"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/mac/mactest"
	"github.com/specsnl/specs-agentic-mode/internal/profile"
	"github.com/specsnl/specs-agentic-mode/internal/state"
	"github.com/specsnl/specs-agentic-mode/internal/watch"
)

const adapter = "aa:bb:cc:dd:ee:ff"

// env is a fake Mac with a profile applied; applied is that profile once it's
// gone from the config.
type env struct {
	t *testing.T

	cfg config.Config

	// cfgErr fails reading the config, and liveErr reading the Mac.
	cfgErr, liveErr error

	base     mac.Settings
	active   string
	applied  *config.Profile
	back     *state.SwitchBack
	live     mac.State
	adapters []string
	gateways []string

	// idle is the time since the last input, and idleErr fails reading it.
	idle      time.Duration
	idleErr   error
	idleReads int

	// screen is whether an external screen is attached, and screenErr fails
	// reading it.
	screen      bool
	screenErr   error
	screenReads int

	// boot is this start of the Mac, and bootErr fails reading it.
	boot      string
	bootErr   error
	bootReads int

	// cut is the saved power cut; loadErr and saveErr fail reading and saving
	// it.
	cut              *state.PowerCut
	loadErr, saveErr error

	// failing are the helper calls and switches that fail, by how they start.
	failing []string

	// calls holds every helper call, switch and notification, in order.
	calls []string
}

// call records a call, and fails it when it's one of failing.
func (e *env) call(call string) error {
	for _, f := range e.failing {
		if strings.HasPrefix(call, f) {
			e.calls = append(e.calls, "failed "+call)

			return errors.New(call + " failed")
		}
	}

	e.calls = append(e.calls, call)

	return nil
}

func newEnv(t *testing.T, yaml, active string) *env {
	t.Helper()

	cfg, err := config.Parse([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}

	e := &env{t: t, cfg: cfg, base: mactest.Laptop().Settings, live: mactest.Laptop(), adapters: []string{adapter}, boot: "first"}
	e.apply(active)
	e.calls = nil

	return e
}

func (e *env) apply(name string) mac.Settings {
	e.active = name
	e.live.Settings = profile.Expect(e.base, e.cfg.Profiles[name].Settings(), e.live.Supply.Source).Settings

	return e.live.Settings
}

func (e *env) LoadConfig() (config.Config, error) {
	if e.cfgErr != nil {
		return config.Config{}, e.cfgErr
	}

	return e.cfg, nil
}

func (e *env) Load(_ context.Context, cfg config.Config) (watch.Snapshot, error) {
	if e.liveErr != nil {
		return watch.Snapshot{}, e.liveErr
	}

	p, applied := cfg.Profiles[e.active], e.applied
	if p != nil {
		applied = p
	}

	a := &state.Active{Profile: e.active, Hash: applied.Hash(), Applied: applied.Settings(), SwitchBack: e.back}

	return watch.Snapshot{
		Active: a, Live: e.live,
		Diffs: profile.Compare(e.live, e.base, a, p),
	}, nil
}

func (e *env) LoadPowerCut() (*state.PowerCut, error) {
	if e.loadErr != nil || e.cut == nil {
		return nil, e.loadErr
	}

	c := *e.cut

	return &c, nil
}

func (e *env) SavePowerCut(c *state.PowerCut) error {
	if e.saveErr != nil {
		return e.saveErr
	}

	e.cut = nil

	if c != nil {
		saved := *c
		e.cut = &saved
	}

	return nil
}

func (e *env) DropSwitchBack(back state.SwitchBack) error {
	if err := e.call("drop the switch back to " + back.To); err != nil {
		return err
	}

	e.back = nil

	return nil
}

func (e *env) Adapters(context.Context) ([]string, error) { return e.adapters, nil }

func (e *env) BootSession(context.Context) (string, error) {
	e.bootReads++

	if e.bootErr != nil {
		return "", e.bootErr
	}

	return e.boot, nil
}

func (e *env) Idle(context.Context) (time.Duration, error) {
	e.idleReads++

	return e.idle, e.idleErr
}

func (e *env) ExternalScreen(context.Context) (bool, error) {
	e.screenReads++

	return e.screen && e.screenErr == nil, e.screenErr
}

func (e *env) Gateways(context.Context) ([]string, error) { return e.gateways, nil }

func (e *env) Switch(_ context.Context, cfg config.Config, name string, back *state.SwitchBack) (mac.Settings, error) {
	call := "switch " + name
	if back != nil {
		call += fmt.Sprintf(", back to %s after %s", back.To, back.Reason)
	}

	if err := e.call(call); err != nil {
		return mac.Settings{}, err
	}

	if _, err := cfg.Profile(name); err != nil {
		return mac.Settings{}, err
	}

	e.back = back

	return e.apply(name), nil
}

func (e *env) Helper(_ context.Context, args ...string) error {
	if err := e.call("helper " + strings.Join(args, " ")); err != nil {
		return err
	}

	if args[0] == "pmset" && args[2] == profile.DisableSleep {
		e.live.Settings.DisableSleep = args[3] == "1"
	}

	return nil
}

func (e *env) Notify(_ context.Context, message string) error {
	e.calls = append(e.calls, "notify "+message)

	return nil
}

// clock is a fake clock.
type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

func (c *clock) advance(d time.Duration) { c.now = c.now.Add(d) }

func newWatcher(e *env) (*watch.Watcher, *clock, *bytes.Buffer) {
	c := &clock{now: time.Date(2026, 12, 31, 22, 0, 0, 0, time.Local)}

	var log bytes.Buffer

	return &watch.Watcher{Env: e, Now: c.Now, Log: &log}, c, &log
}

func check(t *testing.T, w *watch.Watcher, e *env, want ...string) {
	t.Helper()

	e.calls = nil

	if err := w.Check(t.Context()); err != nil {
		t.Fatalf("Check: %v", err)
	}

	e.did(t, want)
}

// checkFails is check for one that returns an error.
func checkFails(t *testing.T, w *watch.Watcher, e *env, want ...string) {
	t.Helper()

	e.calls = nil

	if err := w.Check(t.Context()); err == nil {
		t.Error("Check returned no error")
	}

	e.did(t, want)
}

func (e *env) did(t *testing.T, want []string) {
	t.Helper()

	if !reflect.DeepEqual(e.calls, want) && (len(e.calls) != 0 || len(want) != 0) {
		t.Errorf("Check did\n  %q\nwant\n  %q", e.calls, want)
	}
}

const serverWithAdapter = "profiles:\n  server:\n    away: { adapter_mac: \"" + adapter + "\" }\n"

func TestAway_TakenAlong(t *testing.T) {
	e := newEnv(t, serverWithAdapter, "server")
	w, c, _ := newWatcher(e)

	check(t, w, e)

	// Unplugged and taken along: on battery, no adapter, twice in a row.
	e.live.Supply.Source = mac.Battery
	e.adapters = []string{"11:22:33:44:55:66"}

	check(t, w, e)

	c.advance(30 * time.Second)
	check(t, w, e,
		"switch laptop",
		"notify Switched to laptop: on battery without its adapter: taken along.",
	)

	if e.active != "laptop" {
		t.Errorf("active = %s", e.active)
	}
}

func TestAway_Checks(t *testing.T) {
	for _, checks := range []int{1, 3} {
		t.Run(fmt.Sprint(checks), func(t *testing.T) {
			e := newEnv(t, fmt.Sprintf("watch: { away_checks: %d }\n", checks)+serverWithAdapter, "server")
			w, c, _ := newWatcher(e)

			check(t, w, e)

			e.live.Supply.Source = mac.Battery
			e.adapters = nil

			for range checks - 1 {
				check(t, w, e)
				c.advance(30 * time.Second)
			}

			check(t, w, e,
				"switch laptop",
				"notify Switched to laptop: on battery without its adapter: taken along.",
			)
		})
	}
}

// The checks of a power event, right after each other, count once; the ones
// interval_seconds apart count whatever comes in between.
func TestAway_ChecksRightAfterEachOther(t *testing.T) {
	e := newEnv(t, "watch: { interval_seconds: 20 }\n"+serverSwitchesBack, "server")
	w, c, _ := newWatcher(e)

	check(t, w, e)

	e.live.Supply.Source = mac.Battery
	e.adapters = nil

	for range 4 {
		check(t, w, e)
		c.advance(6 * time.Second)
	}

	if e.active != "server" {
		t.Fatalf("switched to %s within interval_seconds", e.active)
	}

	check(t, w, e,
		"switch laptop, back to server after away",
		"notify Switched to laptop: on battery without its adapter: taken along.",
	)

	// Switching back counts the same way.
	e.live.Supply.Source = mac.Power
	e.adapters = []string{adapter}

	for range 4 {
		check(t, w, e)
		c.advance(6 * time.Second)
	}

	check(t, w, e,
		"switch server",
		"notify Switched to server: back on power with its adapter.",
	)
}

func TestWatcher_Interval(t *testing.T) {
	e := newEnv(t, "watch: { interval_seconds: 10 }\n", "laptop")
	w, _, _ := newWatcher(e)

	if got := w.Interval(); got != 30*time.Second {
		t.Errorf("Interval before a check = %v, want the default 30s", got)
	}

	check(t, w, e)

	if got := w.Interval(); got != 10*time.Second {
		t.Errorf("Interval = %v, want 10s from the config", got)
	}

	// A changed config counts from the next check.
	e.cfg.Watch.IntervalSeconds = 60

	check(t, w, e)

	if got := w.Interval(); got != time.Minute {
		t.Errorf("Interval after a change = %v, want 1m", got)
	}
}

// The adapter back between the two checks: no switch.
func TestAway_StreakResets(t *testing.T) {
	e := newEnv(t, serverWithAdapter, "server")
	w, c, _ := newWatcher(e)

	check(t, w, e)

	e.live.Supply.Source = mac.Battery
	e.adapters = nil

	check(t, w, e)
	c.advance(30 * time.Second)

	e.adapters = []string{adapter}

	check(t, w, e, "notify Power cut: running on battery for up to 240 minutes.")
	c.advance(30 * time.Second)

	e.adapters = nil

	check(t, w, e)

	if e.active != "server" {
		t.Errorf("switched to %s on a broken streak", e.active)
	}
}

// Unplugged at the desk, still on AC: nothing.
func TestAway_AdapterGoneOnPower(t *testing.T) {
	e := newEnv(t, serverWithAdapter, "server")
	w, c, _ := newWatcher(e)
	e.adapters = nil

	check(t, w, e)
	c.advance(30 * time.Second)
	check(t, w, e)
	c.advance(30 * time.Second)
	check(t, w, e)
}

// Without adapter_mac, away does nothing.
func TestAway_WithoutAdapterMAC(t *testing.T) {
	e := newEnv(t, "profiles:\n  server:\n    power_cut: null\n", "server")
	w, c, _ := newWatcher(e)
	e.live.Supply.Source = mac.Battery
	e.adapters = nil

	check(t, w, e)
	c.advance(30 * time.Second)
	check(t, w, e)
	c.advance(30 * time.Second)
	check(t, w, e)
}

// A closed lid in a profile that sleeps with the lid closed: sleep after the switch.
func TestSwitch_SleepsWithTheLidClosed(t *testing.T) {
	e := newEnv(t, serverWithAdapter, "server")
	w, c, _ := newWatcher(e)

	e.live.Supply.Source = mac.Battery
	e.live.Lid.Closed = true
	e.adapters = nil

	check(t, w, e)

	c.advance(30 * time.Second)
	check(t, w, e,
		"switch laptop",
		"notify Switched to laptop: on battery without its adapter: taken along.",
		"helper sleepnow",
	)
}

const serverWithPowerCut = serverWithAdapter + "    power_cut: { max_minutes: 60, min_battery_percent: 20, wake_every_minutes: 30 }\n"

func TestPowerCut(t *testing.T) {
	e := newEnv(t, serverWithPowerCut, "server")
	e.live.Lid.Closed = true
	w, c, log := newWatcher(e)

	check(t, w, e)

	// The router is off too: on battery, the adapter is still there.
	e.live.Supply.Source = mac.Battery

	check(t, w, e, "notify Power cut: running on battery for up to 60 minutes.")

	c.advance(59 * time.Minute)
	check(t, w, e)

	// After max_minutes: a wake-up in 30 minutes, lid-closed sleep back on, and sleep.
	c.advance(time.Minute)
	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 12/31/26 23:30:00",
		"helper pmset -a disablesleep 0",
		"helper sleepnow",
	)

	// Woken up, still on battery: the next wake-up, and sleep again.
	c.advance(30 * time.Minute)
	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 01/01/27 00:00:00",
		"helper sleepnow",
	)

	// Woken up with the power back: cancel, and apply the profile again.
	c.advance(30 * time.Minute)

	e.live.Supply.Source = mac.Power

	check(t, w, e,
		"switch server",
		"helper wake-cancel",
		"notify The power is back: server again.",
	)

	if !e.live.Settings.DisableSleep {
		t.Error("disablesleep is not back on")
	}

	// Back to normal: nothing.
	check(t, w, e)

	if !strings.Contains(log.String(), "power cut: sleeping, waking every 30 minutes") {
		t.Errorf("log = %s", log)
	}
}

func TestPowerCut_LowBatteryFirst(t *testing.T) {
	e := newEnv(t, serverWithAdapter, "server")
	e.live.Lid.Closed = true
	w, _, _ := newWatcher(e)

	e.live.Supply.Source = mac.Battery
	check(t, w, e, "notify Power cut: running on battery for up to 240 minutes.")

	e.live.Supply.BatteryPercent = new(19)
	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 12/31/26 22:30:00",
		"helper pmset -a disablesleep 0",
		"helper sleepnow",
	)
}

// The power back before the Mac slept: nothing to undo.
func TestPowerCut_ShortCut(t *testing.T) {
	e := newEnv(t, serverWithAdapter, "server")
	w, c, _ := newWatcher(e)

	e.live.Supply.Source = mac.Battery
	check(t, w, e, "notify Power cut: running on battery for up to 240 minutes.")

	c.advance(10 * time.Minute)

	e.live.Supply.Source = mac.Power
	check(t, w, e)

	// A later cut starts counting again.
	e.live.Supply.Source = mac.Battery
	check(t, w, e, "notify Power cut: running on battery for up to 240 minutes.")
}

// asleep takes a server with its lid closed into a power cut that has sent it
// to sleep at 23:00, with a wake-up at 23:30.
func asleep(t *testing.T, yaml string) (*env, *watch.Watcher, *clock) {
	t.Helper()

	e := newEnv(t, yaml, "server")
	e.live.Lid.Closed = true
	w, c, _ := newWatcher(e)

	check(t, w, e)

	e.live.Supply.Source = mac.Battery
	check(t, w, e, "notify Power cut: running on battery for up to 60 minutes.")

	c.advance(time.Hour)
	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 12/31/26 23:30:00",
		"helper pmset -a disablesleep 0",
		"helper sleepnow",
	)

	return e, w, c
}

// Somebody opened the lid and uses the Mac: it stays awake, with a wake-up
// pending for when the lid closes, which sleeps it before the watcher sees it.
func TestPowerCut_LidOpenedWhileAsleep(t *testing.T) {
	e, w, c := asleep(t, serverWithPowerCut)

	c.advance(10 * time.Minute)

	e.live.Lid.Closed = false

	check(t, w, e)

	c.advance(20 * time.Minute)
	check(t, w, e, "helper wake-cancel", "helper wake-at 01/01/27 00:00:00")

	c.advance(time.Minute)
	check(t, w, e)

	// Closed again in the same cut: back to sleep.
	e.live.Lid.Closed = true

	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 01/01/27 00:01:00",
		"helper sleepnow",
	)

	e.live.Lid.Closed = false
	e.live.Supply.Source = mac.Power

	check(t, w, e,
		"switch server",
		"helper wake-cancel",
		"notify The power is back: server again.",
	)
	check(t, w, e)
}

// watchFor checks every 30 seconds for d, and fails when a check does
// something.
func watchFor(t *testing.T, w *watch.Watcher, e *env, c *clock, d time.Duration) {
	t.Helper()

	for range d / (30 * time.Second) {
		c.advance(30 * time.Second)
		check(t, w, e)
	}
}

// asleepOpen is asleep for a server with its lid open that nobody uses.
func asleepOpen(t *testing.T) (*env, *watch.Watcher, *clock) {
	t.Helper()

	e := newEnv(t, serverWithPowerCut, "server")
	e.idle = 24 * time.Hour
	w, c, _ := newWatcher(e)

	check(t, w, e)

	e.live.Supply.Source = mac.Battery
	check(t, w, e, "notify Power cut: running on battery for up to 60 minutes.")
	watchFor(t, w, e, c, time.Hour-30*time.Second)

	if e.idleReads != 0 {
		t.Errorf("read the last input %d times before the cut was over", e.idleReads)
	}

	c.advance(30 * time.Second)
	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 12/31/26 23:30:00",
		"helper pmset -a disablesleep 0",
		"helper sleepnow",
	)

	return e, w, c
}

// With the lid open and nobody there, a cut goes as with the lid closed.
func TestPowerCut_LidOpenUnused(t *testing.T) {
	e, w, c := asleepOpen(t)

	// The check comes up to interval_seconds after the scheduled wake-up.
	c.advance(30*time.Minute + 20*time.Second)
	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 01/01/27 00:00:20",
		"helper sleepnow",
	)

	c.advance(30 * time.Minute)

	e.live.Supply.Source = mac.Power

	check(t, w, e,
		"switch server",
		"helper wake-cancel",
		"notify The power is back: server again.",
	)
}

// Input after the Mac slept keeps it awake, with a wake-up pending; 5 minutes
// after the last input it sleeps again.
func TestPowerCut_UsedAfterSleeping(t *testing.T) {
	e, w, c := asleepOpen(t)

	c.advance(30 * time.Minute)

	e.idle = 0

	check(t, w, e, "helper wake-cancel", "helper wake-at 01/01/27 00:00:00")
	watchFor(t, w, e, c, 10*time.Minute)

	e.idle = 5*time.Minute - time.Second

	check(t, w, e)

	e.idle = 5 * time.Minute

	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 01/01/27 00:10:00",
		"helper sleepnow",
	)
}

// in_use_minutes counts for input and for opening the lid, and a changed config
// from the next check.
func TestPowerCut_InUseMinutes(t *testing.T) {
	const inUse = "wake_every_minutes: 30, in_use_minutes: "

	e, w, c := asleep(t, strings.Replace(serverWithPowerCut, "wake_every_minutes: 30", inUse+"20", 1))
	e.idle = 24 * time.Hour

	c.advance(5 * time.Minute)

	e.live.Lid.Closed = false

	check(t, w, e)
	watchFor(t, w, e, c, 20*time.Minute-30*time.Second)

	e.idle = 20*time.Minute - time.Second

	c.advance(time.Minute)
	check(t, w, e)

	e.cfg = newEnv(t, strings.Replace(serverWithPowerCut, "wake_every_minutes: 30", inUse+"10", 1), "server").cfg

	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 12/31/26 23:55:30",
		"helper sleepnow",
	)
}

// A lid that closes and opens again while the Mac sleeps shows only in when the
// Mac woke, before or after its scheduled wake-up.
func TestPowerCut_WokenBySomebody(t *testing.T) {
	for _, tt := range []struct {
		after time.Duration
		want  []string
	}{
		{10 * time.Second, nil},
		{10 * time.Minute, nil},
		{2 * time.Hour, []string{"helper wake-cancel", "helper wake-at 01/01/27 01:30:00"}},
	} {
		t.Run(tt.after.String(), func(t *testing.T) {
			e, w, c := asleepOpen(t)

			c.advance(tt.after)
			check(t, w, e, tt.want...)
			watchFor(t, w, e, c, 5*time.Minute-30*time.Second)

			c.advance(30 * time.Second)
			check(t, w, e,
				"helper wake-cancel",
				"helper wake-at "+c.now.Add(30*time.Minute).Format(watch.WakeLayout),
				"helper sleepnow",
			)
		})
	}
}

// A check that still runs while the Mac falls asleep doesn't hide that somebody
// woke it later.
func TestPowerCut_WokenAfterALateCheck(t *testing.T) {
	e, w, c := asleepOpen(t)

	c.advance(2 * time.Second)
	check(t, w, e)

	c.advance(10 * time.Minute)
	check(t, w, e)
	watchFor(t, w, e, c, 4*time.Minute)
}

// Opening the lid counts for 5 minutes, also without any input.
func TestPowerCut_LidOpenedWithoutInput(t *testing.T) {
	e, w, c := asleep(t, serverWithPowerCut)
	e.idle = 24 * time.Hour

	c.advance(30 * time.Minute)

	e.live.Lid.Closed = false

	check(t, w, e, "helper wake-cancel", "helper wake-at 01/01/27 00:00:00")
	watchFor(t, w, e, c, 5*time.Minute-30*time.Second)

	c.advance(30 * time.Second)
	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 01/01/27 00:05:00",
		"helper sleepnow",
	)
}

// A new watcher can't know whether somebody just opened the lid.
func TestPowerCut_RestartWithTheLidOpen(t *testing.T) {
	e, _, c := asleepOpen(t)

	c.advance(30 * time.Minute)

	w := restarted(e, c)

	check(t, w, e, "helper wake-cancel", "helper wake-at 01/01/27 00:00:00")
	watchFor(t, w, e, c, 5*time.Minute-30*time.Second)

	c.advance(30 * time.Second)
	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 01/01/27 00:05:00",
		"helper sleepnow",
	)
}

// Without the time of the last input, an open lid counts as use; the log says
// why once, until it can be read again.
func TestPowerCut_LastInputUnknown(t *testing.T) {
	e := newEnv(t, serverWithPowerCut, "server")
	e.idleErr = errors.New("ioreg failed")
	w, c, log := newWatcher(e)

	e.live.Supply.Source = mac.Battery
	check(t, w, e, "notify Power cut: running on battery for up to 60 minutes.")
	watchFor(t, w, e, c, 2*time.Hour)

	if n := strings.Count(log.String(), "staying awake while the lid is open: ioreg failed"); n != 1 {
		t.Errorf("logged the failure %d times:\n%s", n, log)
	}

	e.idle, e.idleErr = 24*time.Hour, nil

	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 01/01/27 00:30:00",
		"helper pmset -a disablesleep 0",
		"helper sleepnow",
	)
}

// cutOver checks a power cut that is over, on a Mac with its lid closed that
// hasn't slept yet.
func cutOver(t *testing.T, e *env, want ...string) (*watch.Watcher, *clock, *bytes.Buffer) {
	t.Helper()

	e.live.Lid.Closed = true
	w, c, log := newWatcher(e)

	e.live.Supply.Source = mac.Battery
	check(t, w, e, "notify Power cut: running on battery for up to 60 minutes.")

	if e.idleReads != 0 || e.screenReads != 0 {
		t.Errorf("read the last input %d and the screen %d times before the cut was over", e.idleReads, e.screenReads)
	}

	c.advance(time.Hour)
	check(t, w, e, want...)

	return w, c, log
}

var cutSleeps = []string{
	"helper wake-cancel",
	"helper wake-at 12/31/26 23:30:00",
	"helper pmset -a disablesleep 0",
	"helper sleepnow",
}

// With the lid closed, only input together with an external screen is use.
func TestPowerCut_LidClosed(t *testing.T) {
	failed := errors.New("ioreg failed")

	for _, tt := range []struct {
		name      string
		idle      time.Duration
		screen    bool
		idleErr   error
		screenErr error
		want      []string
		log       string
	}{
		{name: "used with a screen", idle: 5*time.Minute - time.Second, screen: true},
		{name: "unused with a screen", idle: 5 * time.Minute, screen: true, want: cutSleeps},
		{name: "just closed, without a screen", want: cutSleeps},
		{name: "unknown input", screen: true, idleErr: failed, want: cutSleeps, log: "a closed Mac counts as not in use: ioreg failed"},
		{name: "unknown screen", screen: true, screenErr: failed, want: cutSleeps, log: "a closed Mac counts as not in use: ioreg failed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t, serverWithPowerCut, "server")
			e.idle, e.idleErr, e.screen, e.screenErr = tt.idle, tt.idleErr, tt.screen, tt.screenErr

			w, c, log := cutOver(t, e, tt.want...)

			if tt.log == "" {
				logged(t, log, "a closed Mac counts as not in use", 0)

				return
			}

			// Once, not at every wake-up.
			c.advance(30 * time.Minute)
			check(t, w, e, "helper wake-cancel", "helper wake-at 01/01/27 00:00:00", "helper sleepnow")
			logged(t, log, tt.log, 1)
		})
	}
}

// A closed Mac that somebody works on sleeps once they stop, or once the screen
// is gone; also when the battery is low.
func TestPowerCut_ClosedUntilUnused(t *testing.T) {
	for name, stop := range map[string]func(e *env){
		"no input":  func(e *env) { e.idle = 5 * time.Minute },
		"no screen": func(e *env) { e.screen = false },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, serverWithPowerCut, "server")
			e.screen = true

			w, c, _ := cutOver(t, e)
			e.live.Supply.BatteryPercent = new(10)
			watchFor(t, w, e, c, 10*time.Minute)

			stop(e)
			check(t, w, e,
				"helper wake-cancel",
				"helper wake-at 12/31/26 23:40:00",
				"helper pmset -a disablesleep 0",
				"helper sleepnow",
			)
		})
	}
}

// Somebody who wakes a closed Mac with an external keyboard keeps it, with a
// wake-up pending for when macOS sleeps it.
func TestPowerCut_ClosedUsedAfterSleeping(t *testing.T) {
	e, w, c := asleep(t, serverWithPowerCut)
	e.screen = true

	c.advance(10 * time.Minute)
	check(t, w, e)

	c.advance(20 * time.Minute)
	check(t, w, e, "helper wake-cancel", "helper wake-at 01/01/27 00:00:00")

	e.idle = 5 * time.Minute

	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 01/01/27 00:00:00",
		"helper sleepnow",
	)
}

// Only a power cut waits for use: a switch by low_battery sleeps a closed Mac
// with a screen at once.
func TestSwitch_SleepsWithAScreen(t *testing.T) {
	e := newEnv(t, "profiles:\n  server:\n    power_cut: null\n    low_battery: { min_battery_percent: 50, switch_to: laptop }\n", "server")
	e.live.Lid.Closed = true
	e.screen = true
	w, _, _ := newWatcher(e)

	check(t, w, e)

	e.live.Supply.Source = mac.Battery
	e.live.Supply.BatteryPercent = new(40)

	check(t, w, e,
		"switch laptop",
		"notify Switched to laptop: the battery is below 50%.",
		"helper sleepnow",
	)

	if e.screenReads != 0 {
		t.Errorf("read the screen %d times", e.screenReads)
	}
}

// max_minutes and min_battery_percent wait while somebody uses the Mac.
func TestPowerCut_LidOpen(t *testing.T) {
	e := newEnv(t, serverWithPowerCut, "server")
	w, c, _ := newWatcher(e)

	e.live.Supply.Source = mac.Battery
	check(t, w, e, "notify Power cut: running on battery for up to 60 minutes.")

	c.advance(time.Hour)

	e.live.Supply.BatteryPercent = new(10)

	check(t, w, e)

	e.live.Lid.Closed = true

	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 12/31/26 23:30:00",
		"helper pmset -a disablesleep 0",
		"helper sleepnow",
	)
}

// A use of the same profile turns lid-closed sleep off again.
func TestPowerCut_ReappliedByHand(t *testing.T) {
	e, w, _ := asleep(t, serverWithPowerCut)

	e.apply("server")

	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 12/31/26 23:30:00",
		"helper pmset -a disablesleep 0",
		"helper sleepnow",
	)
}

// A use of another profile ends the cut, whatever the lid does.
func TestPowerCut_SwitchedByHand(t *testing.T) {
	e, w, c := asleep(t, serverWithPowerCut)

	e.apply("laptop")

	check(t, w, e, "helper wake-cancel")

	c.advance(time.Hour)
	check(t, w, e)

	e.live.Supply.Source = mac.Power

	check(t, w, e)

	if e.active != "laptop" {
		t.Errorf("active = %s", e.active)
	}

	// Back in server, a power cut counts from its own start.
	e.apply("server")
	check(t, w, e)

	e.live.Supply.Source = mac.Battery

	check(t, w, e, "notify Power cut: running on battery for up to 60 minutes.")
	check(t, w, e)
}

// A switch by hand before the cut slept the Mac: nothing to cancel.
func TestPowerCut_SwitchedByHandBeforeSleeping(t *testing.T) {
	e := newEnv(t, serverWithPowerCut, "server")
	w, _, _ := newWatcher(e)

	e.live.Supply.Source = mac.Battery
	check(t, w, e, "notify Power cut: running on battery for up to 60 minutes.")

	e.apply("laptop")
	check(t, w, e)
}

// Taken along while asleep: away switches, and its wake-ups go before the Mac
// sleeps in its bag.
func TestPowerCut_TakenAlongWhileAsleep(t *testing.T) {
	e, w, c := asleep(t, serverWithPowerCut)

	c.advance(30 * time.Minute)

	e.adapters = nil

	// Awake for the next check, with a wake-up in case it falls asleep first.
	check(t, w, e, "helper wake-cancel", "helper wake-at 01/01/27 00:00:00")

	c.advance(30 * time.Second)
	check(t, w, e,
		"switch laptop",
		"notify Switched to laptop: on battery without its adapter: taken along.",
		"helper wake-cancel",
		"helper sleepnow",
	)

	c.advance(30 * time.Minute)
	check(t, w, e)
}

// An adapter that is only gone for one check doesn't restart max_minutes.
func TestPowerCut_AdapterBack(t *testing.T) {
	e := newEnv(t, serverWithPowerCut, "server")
	e.live.Lid.Closed = true
	w, c, _ := newWatcher(e)

	e.live.Supply.Source = mac.Battery
	check(t, w, e, "notify Power cut: running on battery for up to 60 minutes.")

	c.advance(30 * time.Minute)

	e.adapters = nil

	check(t, w, e)

	c.advance(30 * time.Minute)

	e.adapters = []string{adapter}

	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 12/31/26 23:30:00",
		"helper pmset -a disablesleep 0",
		"helper sleepnow",
	)
}

// power_cut turned off in the config during a cut: the profile as it is without.
func TestPowerCut_TurnedOff(t *testing.T) {
	e, w, _ := asleep(t, serverWithPowerCut)

	e.cfg.Profiles["server"].PowerCut = nil

	check(t, w, e, "switch server", "helper wake-cancel")

	if !e.live.Settings.DisableSleep {
		t.Error("disablesleep is not back on")
	}

	check(t, w, e)
}

// restarted is a new watcher on the same Mac and the same clock.
func restarted(e *env, c *clock) *watch.Watcher {
	return &watch.Watcher{Env: e, Now: c.Now}
}

// The watcher restarts while the Mac sleeps in a power cut, and the power is
// back before it runs again.
func TestPowerCut_RestartPowerBack(t *testing.T) {
	e, _, c := asleep(t, serverWithPowerCut)

	c.advance(10 * time.Minute)

	e.live.Supply.Source = mac.Power
	w := restarted(e, c)

	check(t, w, e,
		"switch server",
		"helper wake-cancel",
		"notify The power is back: server again.",
	)

	if !e.live.Settings.DisableSleep {
		t.Error("disablesleep is not back on")
	}

	if e.cut != nil {
		t.Errorf("the power cut is still saved: %+v", e.cut)
	}

	check(t, w, e)
	check(t, restarted(e, c), e)
}

// Still on battery, the new watcher counts from the start of the cut, without
// telling about it again.
func TestPowerCut_RestartOnBattery(t *testing.T) {
	e := newEnv(t, serverWithPowerCut, "server")
	e.live.Lid.Closed = true
	w, c, _ := newWatcher(e)

	e.live.Supply.Source = mac.Battery
	check(t, w, e, "notify Power cut: running on battery for up to 60 minutes.")

	c.advance(59 * time.Minute)

	w = restarted(e, c)

	check(t, w, e)

	c.advance(time.Minute)
	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 12/31/26 23:30:00",
		"helper pmset -a disablesleep 0",
		"helper sleepnow",
	)

	// And again while it sleeps, now with the lid open: awake, with a wake-up.
	c.advance(time.Minute)

	e.live.Lid.Closed = false
	w = restarted(e, c)

	check(t, w, e, "helper wake-cancel", "helper wake-at 12/31/26 23:31:00")
	check(t, w, e)

	e.live.Lid.Closed = true

	check(t, restarted(e, c), e,
		"helper wake-cancel",
		"helper wake-at 12/31/26 23:31:00",
		"helper sleepnow",
	)
}

// The power back before the Mac slept: a new watcher has nothing to undo.
func TestPowerCut_RestartBeforeSleeping(t *testing.T) {
	e := newEnv(t, serverWithPowerCut, "server")
	w, c, _ := newWatcher(e)

	e.live.Supply.Source = mac.Battery
	check(t, w, e, "notify Power cut: running on battery for up to 60 minutes.")

	e.live.Supply.Source = mac.Power

	check(t, restarted(e, c), e)

	if e.cut != nil {
		t.Errorf("the power cut is still saved: %+v", e.cut)
	}
}

const cutStarted = "notify Power cut: running on battery for up to 60 minutes."

// cutBeforeReboot is a power cut that hasn't slept the Mac, with its lid
// closed, and a new watcher on the same Mac a day later.
func cutBeforeReboot(t *testing.T) (*env, *watch.Watcher, *clock, *bytes.Buffer) {
	t.Helper()

	e := newEnv(t, serverWithPowerCut, "server")
	e.live.Lid.Closed = true
	w, c, _ := newWatcher(e)

	e.live.Supply.Source = mac.Battery
	check(t, w, e, cutStarted)

	c.advance(24 * time.Hour)

	var log bytes.Buffer

	return e, &watch.Watcher{Env: e, Now: c.Now, Log: &log}, c, &log
}

const dropped = "dropping the power cut in server since 2026-12-31 22:00:00: the Mac was started again, and it hadn't slept in it"

// The time the Mac was off doesn't count: a new cut starts, with the full
// max_minutes, which another restart of only the watcher continues.
func TestPowerCut_RebootOnBattery(t *testing.T) {
	e, w, c, log := cutBeforeReboot(t)
	e.boot = "second"

	check(t, w, e, cutStarted)
	logged(t, log, dropped, 1)

	if want := (&state.PowerCut{Profile: "server", Since: c.now, BootSession: "second"}); !reflect.DeepEqual(e.cut, want) {
		t.Errorf("saved %+v, want %+v", e.cut, want)
	}

	c.advance(59 * time.Minute)
	check(t, w, e)

	w = restarted(e, c)
	check(t, w, e)

	c.advance(time.Minute)
	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 01/01/27 23:30:00",
		"helper pmset -a disablesleep 0",
		"helper sleepnow",
	)
}

// Started again on power, or in another profile, there is nothing left of it.
func TestPowerCut_RebootWithoutAPowerCut(t *testing.T) {
	for name, change := range map[string]func(e *env){
		"on power":            func(e *env) { e.live.Supply.Source = mac.Power },
		"in another profile":  func(e *env) { e.apply("laptop") },
		"without its adapter": func(e *env) { e.adapters = nil },
		"power_cut off":       func(e *env) { e.cfg.Profiles["server"].PowerCut = nil },
	} {
		t.Run(name, func(t *testing.T) {
			e, w, _, log := cutBeforeReboot(t)
			e.boot = "second"
			change(e)

			check(t, w, e)
			logged(t, log, dropped, 1)
			logged(t, log, "the power is back", 0)

			if e.cut != nil {
				t.Errorf("the power cut is still saved: %+v", e.cut)
			}
		})
	}
}

// A cut that slept the Mac is finished after a reboot, whatever there is now:
// its wake-ups and disablesleep are still there.
func TestPowerCut_RebootAfterSleeping(t *testing.T) {
	back := []string{"switch server", "helper wake-cancel", "notify The power is back: server again."}

	for _, tt := range []struct {
		name   string
		change func(e *env)
		want   []string
	}{
		{"on power", func(e *env) { e.live.Supply.Source = mac.Power }, back},
		{"on battery", func(*env) {}, []string{
			"helper wake-cancel", "helper wake-at 01/01/27 23:30:00", "helper sleepnow",
		}},
		{"in another profile", func(e *env) { e.apply("laptop") }, []string{"helper wake-cancel"}},
		{"unreadable", func(e *env) {
			e.live.Supply.Source = mac.Power
			e.loadErr = errors.New("unexpected end of JSON input")
		}, back},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e, _, c := asleep(t, serverWithPowerCut)
			e.boot = "second"
			tt.change(e)

			c.advance(24 * time.Hour)
			check(t, restarted(e, c), e, tt.want...)
		})
	}
}

// Without knowing whether the Mac was started again the cut goes on from its
// saved start, and the log says why once.
func TestPowerCut_RebootUnknown(t *testing.T) {
	slept := []string{
		"helper wake-cancel",
		"helper wake-at 01/01/27 22:30:00",
		"helper pmset -a disablesleep 0",
		"helper sleepnow",
	}

	t.Run("now", func(t *testing.T) {
		e, w, _, log := cutBeforeReboot(t)
		e.boot, e.bootErr = "second", errors.New("sysctl failed")

		check(t, w, e, slept...)
		logged(t, log, "a power cut goes on after a reboot too: sysctl failed", 1)
		logged(t, log, "dropping the power cut", 0)
	})

	t.Run("not saved", func(t *testing.T) {
		e, w, _, log := cutBeforeReboot(t)
		e.boot, e.cut.BootSession = "second", ""

		check(t, w, e, slept...)
		logged(t, log, "the saved power cut doesn't say which start of the Mac it's from: going on with it", 1)
	})
}

// A start of the Mac that can't be read when the cut begins is saved as soon as
// it can be, and then not read again.
func TestPowerCut_BootSessionLater(t *testing.T) {
	e := newEnv(t, serverWithPowerCut, "server")
	e.bootErr = errors.New("sysctl failed")
	w, c, log := newWatcher(e)

	check(t, w, e)

	if e.bootReads != 0 {
		t.Errorf("read the start of the Mac %d times without a power cut", e.bootReads)
	}

	e.live.Supply.Source = mac.Battery
	check(t, w, e, cutStarted)

	if e.bootReads != 1 {
		t.Errorf("read the start of the Mac %d times in one check", e.bootReads)
	}

	check(t, w, e)
	logged(t, log, "sysctl failed", 1)

	if e.cut == nil || e.cut.BootSession != "" {
		t.Errorf("saved %+v, want a cut without a start of the Mac", e.cut)
	}

	since := e.cut.Since
	e.bootErr = nil

	c.advance(time.Minute)
	check(t, w, e)

	reads := e.bootReads

	check(t, w, e)

	if e.bootReads != reads {
		t.Error("read the start of the Mac again")
	}

	if want := (&state.PowerCut{Profile: "server", Since: since, BootSession: "first"}); !reflect.DeepEqual(e.cut, want) {
		t.Errorf("saved %+v, want %+v", e.cut, want)
	}
}

// Another profile was picked while no watcher ran.
func TestPowerCut_RestartInAnotherProfile(t *testing.T) {
	for _, source := range []mac.Source{mac.Battery, mac.Power} {
		t.Run(string(source), func(t *testing.T) {
			e, _, c := asleep(t, serverWithPowerCut)

			e.live.Supply.Source = source
			e.apply("laptop")

			w := restarted(e, c)

			check(t, w, e, "helper wake-cancel")
			check(t, w, e)

			if e.cut != nil {
				t.Errorf("the power cut is still saved: %+v", e.cut)
			}
		})
	}
}

// The profile of the cut is gone from the config: it can't be applied again,
// but the Mac mustn't be left able to sleep.
func TestPowerCut_ProfileGone(t *testing.T) {
	e, _, c := asleep(t, serverWithPowerCut)
	server := e.cfg.Profiles["server"]
	e.applied = server
	delete(e.cfg.Profiles, "server")

	w := restarted(e, c)

	check(t, w, e, "notify "+serverGone)

	e.live.Supply.Source = mac.Power

	check(t, w, e, "helper pmset -a disablesleep 1", "helper wake-cancel")
	check(t, w, e)

	if e.cut != nil {
		t.Errorf("the power cut is still saved: %+v", e.cut)
	}
}

// A file that can't be read may be of a cut that slept the Mac.
func TestPowerCut_Unreadable(t *testing.T) {
	e, _, c := asleep(t, serverWithPowerCut)
	e.loadErr = errors.New("unexpected end of JSON input")

	e.live.Supply.Source = mac.Power
	w := restarted(e, c)

	check(t, w, e,
		"switch server",
		"helper wake-cancel",
		"notify The power is back: server again.",
	)
	check(t, w, e)

	if e.cut != nil {
		t.Errorf("the power cut is still saved: %+v", e.cut)
	}
}

// A state directory that can't be written: the watcher works from memory, logs
// it once, and saves the cut as soon as it can.
func TestPowerCut_Unwritable(t *testing.T) {
	e := newEnv(t, serverWithPowerCut, "server")
	e.live.Lid.Closed = true
	e.saveErr = errors.New("no space left on device")
	w, c, log := newWatcher(e)

	e.live.Supply.Source = mac.Battery
	check(t, w, e, "notify Power cut: running on battery for up to 60 minutes.")
	check(t, w, e)

	c.advance(time.Hour)
	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 12/31/26 23:30:00",
		"helper pmset -a disablesleep 0",
		"helper sleepnow",
	)

	if n := strings.Count(log.String(), "no space left on device"); n != 1 {
		t.Errorf("logged the failure %d times:\n%s", n, log)
	}

	e.saveErr = nil
	e.live.Lid.Closed = false

	check(t, w, e)

	if e.cut == nil || !e.cut.Slept {
		t.Errorf("saved %+v, want the cut that slept the Mac", e.cut)
	}

	// A cut that is over but couldn't be removed goes at a later check.
	e.saveErr = errors.New("no space left on device")
	e.live.Supply.Source = mac.Power

	check(t, w, e,
		"switch server",
		"helper wake-cancel",
		"notify The power is back: server again.",
	)

	e.saveErr = nil

	check(t, w, e)

	if e.cut != nil {
		t.Errorf("the power cut is still saved: %+v", e.cut)
	}
}

// A clock set back during a cut doesn't stretch it.
func TestPowerCut_ClockSetBack(t *testing.T) {
	e := newEnv(t, serverWithPowerCut, "server")
	e.live.Lid.Closed = true
	w, c, _ := newWatcher(e)

	e.live.Supply.Source = mac.Battery
	check(t, w, e, "notify Power cut: running on battery for up to 60 minutes.")

	c.advance(-24 * time.Hour)
	check(t, w, e)

	c.advance(time.Hour)
	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 12/30/26 23:30:00",
		"helper pmset -a disablesleep 0",
		"helper sleepnow",
	)
}

func TestLowBattery(t *testing.T) {
	e := newEnv(t, "", "hybrid")
	w, _, _ := newWatcher(e)

	e.live.Supply.Source = mac.Battery
	e.live.Supply.BatteryPercent = new(25)

	check(t, w, e, "helper pmset -a disablesleep 0")

	e.live.Supply.BatteryPercent = new(19)

	check(t, w, e,
		"switch laptop",
		"notify Switched to laptop: the battery is below 20%.",
	)
}

const serverSwitchesBack = "profiles:\n  server:\n    away: { adapter_mac: \"" + adapter + "\", switch_back: true }\n"

// Taken along and brought back: away switches to laptop, and back to server
// once the Mac is on power with its adapter, at away_checks checks in a row.
func TestSwitchBack_Away(t *testing.T) {
	e := newEnv(t, serverSwitchesBack, "server")
	w, c, _ := newWatcher(e)

	check(t, w, e)

	e.live.Supply.Source = mac.Battery
	e.adapters = nil

	check(t, w, e)

	c.advance(30 * time.Second)
	check(t, w, e,
		"switch laptop, back to server after away",
		"notify Switched to laptop: on battery without its adapter: taken along.",
	)

	// Power alone isn't home: the adapter stays at the desk.
	e.live.Supply.Source = mac.Power

	check(t, w, e)
	c.advance(30 * time.Second)
	check(t, w, e)

	e.adapters = []string{adapter}

	check(t, w, e)
	check(t, w, e)

	c.advance(30 * time.Second)
	check(t, w, e,
		"switch server",
		"notify Switched to server: back on power with its adapter.",
	)

	if e.back != nil {
		t.Errorf("the switch back is still pending: %+v", e.back)
	}
}

// The adapter without power: a power cut at home, not back at the desk.
func TestSwitchBack_AwayNeedsPower(t *testing.T) {
	e := newEnv(t, serverSwitchesBack, "laptop")
	e.back = &state.SwitchBack{To: "server", Reason: state.ReasonAway}
	w, c, _ := newWatcher(e)

	e.live.Supply.Source = mac.Battery

	check(t, w, e)
	c.advance(30 * time.Second)
	check(t, w, e)
	c.advance(30 * time.Second)
	check(t, w, e)

	if e.active != "laptop" {
		t.Errorf("active = %s", e.active)
	}
}

// The switch back is in the state, so a restarted watcher still does it.
func TestSwitchBack_AfterARestart(t *testing.T) {
	e := newEnv(t, serverSwitchesBack, "laptop")
	e.back = &state.SwitchBack{To: "server", Reason: state.ReasonAway}

	w, c, _ := newWatcher(e)

	check(t, w, e)

	c.advance(30 * time.Second)
	check(t, w, e,
		"switch server",
		"notify Switched to server: back on power with its adapter.",
	)
}

// A use by hand saves the active profile without the switch back.
func TestSwitchBack_DroppedByUse(t *testing.T) {
	e := newEnv(t, serverSwitchesBack, "laptop")
	w, c, _ := newWatcher(e)

	check(t, w, e)
	c.advance(30 * time.Second)
	check(t, w, e)

	if e.active != "laptop" {
		t.Errorf("active = %s", e.active)
	}
}

func TestSwitchBack_LowBattery(t *testing.T) {
	e := newEnv(t, "profiles:\n  hybrid:\n    low_battery: { switch_back: true }\n", "hybrid")
	w, _, _ := newWatcher(e)

	e.live.Supply.Source = mac.Battery
	e.live.Supply.BatteryPercent = new(19)

	check(t, w, e,
		"helper pmset -a disablesleep 0",
		"switch laptop, back to hybrid after low_battery",
		"notify Switched to laptop: the battery is below 20%.",
	)

	check(t, w, e)

	// On power: back at once, whatever the battery.
	e.live.Supply.Source = mac.Power

	check(t, w, e,
		"switch hybrid",
		"notify Switched to hybrid: back on power.",
	)
}

// Without switch_back, nothing switches back.
func TestSwitchBack_Off(t *testing.T) {
	e := newEnv(t, "", "hybrid")
	w, _, _ := newWatcher(e)

	e.live.Supply.Source = mac.Battery
	e.live.Supply.BatteryPercent = new(19)

	check(t, w, e,
		"helper pmset -a disablesleep 0",
		"switch laptop",
		"notify Switched to laptop: the battery is below 20%.",
	)

	e.live.Supply.Source = mac.Power

	check(t, w, e)

	if e.active != "laptop" {
		t.Errorf("active = %s", e.active)
	}
}

const (
	home   = "00:00:5e:00:53:a1"
	office = "00:00:5e:00:53:a2"
	studio = "00:00:5e:00:53:a3"

	laptopNetworks = "profiles:\n  laptop:\n    network:\n" +
		"      - { gateway_mac: \"" + office + "\", switch_to: hybrid }\n" +
		"      - { gateway_mac: \"" + studio + "\", switch_to: hybrid }\n" +
		"      - { gateway_mac: \"" + home + "\", switch_to: server }\n"
)

// Arriving at the office: the Mac leaves home's network and joins the office's.
func TestNetwork_Joined(t *testing.T) {
	e := newEnv(t, laptopNetworks, "laptop")
	e.gateways = nil
	w, _, _ := newWatcher(e)

	check(t, w, e)

	e.gateways = []string{office}

	check(t, w, e,
		"switch hybrid",
		"notify Switched to hybrid: joined the network of router "+office+".",
	)
}

// Every listed network switches to its own profile, also several to one.
func TestNetwork_Several(t *testing.T) {
	for _, tt := range []struct{ gateway, want string }{{office, "hybrid"}, {studio, "hybrid"}, {home, "server"}} {
		t.Run(tt.gateway, func(t *testing.T) {
			e := newEnv(t, laptopNetworks, "laptop")
			w, _, _ := newWatcher(e)

			check(t, w, e)

			e.gateways = []string{tt.gateway}

			if err := w.Check(t.Context()); err != nil {
				t.Fatal(err)
			}

			if e.active != tt.want {
				t.Errorf("active = %s, want %s", e.active, tt.want)
			}
		})
	}
}

// The first check only notes the networks: a restart at the office, or a use
// by hand there, sticks. Leaving and joining again switches.
func TestNetwork_OnlyOnJoining(t *testing.T) {
	e := newEnv(t, laptopNetworks, "laptop")
	e.gateways = []string{office}
	w, _, _ := newWatcher(e)

	check(t, w, e)
	check(t, w, e)

	e.gateways = nil

	check(t, w, e)

	e.gateways = []string{office}

	check(t, w, e,
		"switch hybrid",
		"notify Switched to hybrid: joined the network of router "+office+".",
	)
}

// An unknown network, or none, does nothing; nor does a profile without
// networks read them.
func TestNetwork_Unknown(t *testing.T) {
	e := newEnv(t, laptopNetworks, "laptop")
	w, _, _ := newWatcher(e)

	check(t, w, e)

	e.gateways = []string{"00:00:5e:00:53:ff"}

	check(t, w, e)

	if e.active != "laptop" {
		t.Errorf("active = %s", e.active)
	}
}

// Taken along on a low battery: low_battery doesn't wait for away_checks, so
// it goes first unless one check is enough. config.Validate counts on it when it
// looks for circles.
func TestLowBattery_AndAway(t *testing.T) {
	for checks, want := range map[int]string{1: "server", 2: "laptop"} {
		t.Run(fmt.Sprint(checks), func(t *testing.T) {
			e := newEnv(t, fmt.Sprintf("watch: { away_checks: %d }\nprofiles:\n  office:\n"+
				"    away: { adapter_mac: %q, switch_to: server }\n"+
				"    low_battery: { min_battery_percent: 50, switch_to: laptop }\n", checks, adapter), "office")
			w, _, _ := newWatcher(e)

			e.live.Supply.Source = mac.Battery
			e.live.Supply.BatteryPercent = new(49)
			e.adapters = nil

			if err := w.Check(t.Context()); err != nil {
				t.Fatal(err)
			}

			if e.active != want {
				t.Errorf("active = %s, want %s", e.active, want)
			}
		})
	}
}

// A switch without a switch_to goes to fallback_profile.
func TestLowBattery_ToTheFallback(t *testing.T) {
	e := newEnv(t, "fallback_profile: hybrid\nprofiles:\n  office:\n    low_battery: { min_battery_percent: 50 }\n", "office")
	w, _, _ := newWatcher(e)

	e.live.Supply.Source = mac.Battery
	e.live.Supply.BatteryPercent = new(49)

	check(t, w, e,
		"switch hybrid",
		"notify Switched to hybrid: the battery is below 50%.",
	)
}

// hybrid's disablesleep follows the power source, and the Mac sleeps when it
// goes to battery with the lid closed.
func TestAwakeOnPower(t *testing.T) {
	e := newEnv(t, "", "hybrid")
	w, _, _ := newWatcher(e)

	check(t, w, e)

	e.live.Supply.Source = mac.Battery
	check(t, w, e, "helper pmset -a disablesleep 0")

	// No repeat while the source stays the same.
	check(t, w, e)

	e.live.Supply.Source = mac.Power
	check(t, w, e, "helper pmset -a disablesleep 1")

	e.live.Lid.Closed = true
	e.live.Supply.Source = mac.Battery
	check(t, w, e, "helper pmset -a disablesleep 0", "helper sleepnow")
}

// disablesleep follows the source at every check, not only when it changes.
func TestAwakeOnPower_ChangedByHand(t *testing.T) {
	e := newEnv(t, "", "hybrid")
	w, _, _ := newWatcher(e)

	check(t, w, e)

	e.live.Settings.DisableSleep = false
	check(t, w, e, "helper pmset -a disablesleep 1")
	check(t, w, e)
}

// To battery with the lid closed while the helper fails: the next check that
// it works in turns lid-closed sleep on and sleeps the Mac.
func TestRetry_AwakeOnPower(t *testing.T) {
	e := newEnv(t, "", "hybrid")
	w, _, _ := newWatcher(e)

	check(t, w, e)

	e.live.Supply.Source = mac.Battery
	e.live.Lid.Closed = true
	e.failing = []string{"helper"}

	checkFails(t, w, e, "failed helper pmset -a disablesleep 0")
	checkFails(t, w, e, "failed helper pmset -a disablesleep 0")

	e.failing = []string{"helper sleepnow"}

	checkFails(t, w, e, "helper pmset -a disablesleep 0", "failed helper sleepnow")
	checkFails(t, w, e, "failed helper sleepnow")

	e.failing = nil

	check(t, w, e, "helper sleepnow")

	// Woken up without the lid opening: macOS decides.
	check(t, w, e)
}

// The lid opened before the sleep could be tried again: somebody is there.
func TestRetry_SleepUntilTheLidOpens(t *testing.T) {
	e := newEnv(t, "", "hybrid")
	w, _, _ := newWatcher(e)

	check(t, w, e)

	e.live.Supply.Source = mac.Battery
	e.live.Lid.Closed = true
	e.failing = []string{"helper sleepnow"}

	checkFails(t, w, e, "helper pmset -a disablesleep 0", "failed helper sleepnow")

	e.failing = nil
	e.live.Lid.Closed = false

	check(t, w, e)

	e.live.Lid.Closed = true

	check(t, w, e)
}

func TestRetry_PowerBack(t *testing.T) {
	e, w, c := asleep(t, serverWithPowerCut)

	c.advance(30 * time.Minute)

	e.live.Supply.Source = mac.Power
	e.failing = []string{"switch"}

	// disablesleep is still off, so the Mac gets a wake-up in case it sleeps.
	checkFails(t, w, e,
		"failed switch server",
		"helper wake-cancel",
		"helper wake-at 01/01/27 00:00:00",
	)
	checkFails(t, w, e, "failed switch server")

	// A new watcher tries again too.
	w = restarted(e, c)
	e.failing = []string{"switch", "helper"}

	checkFails(t, w, e,
		"failed switch server",
		"failed helper wake-cancel",
		"failed helper wake-at 01/01/27 00:00:00",
	)

	e.failing = nil

	check(t, w, e,
		"switch server",
		"helper wake-cancel",
		"notify The power is back: server again.",
	)

	if !e.live.Settings.DisableSleep || e.cut != nil {
		t.Errorf("disablesleep = %v, the saved cut = %+v", e.live.Settings.DisableSleep, e.cut)
	}

	check(t, w, e)
}

// The power gone again while the profile couldn't be applied: the same cut.
func TestRetry_PowerBackAndGoneAgain(t *testing.T) {
	e, w, _ := asleep(t, serverWithPowerCut)

	e.live.Supply.Source = mac.Power
	e.failing = []string{"switch"}

	checkFails(t, w, e, "failed switch server")

	e.live.Supply.Source = mac.Battery
	e.failing = nil

	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 12/31/26 23:30:00",
		"helper sleepnow",
	)
}

func TestRetry_Joined(t *testing.T) {
	e := newEnv(t, laptopNetworks, "laptop")
	w, _, _ := newWatcher(e)

	check(t, w, e)

	e.gateways = []string{office}
	e.failing = []string{"switch"}

	checkFails(t, w, e, "failed switch hybrid")
	checkFails(t, w, e, "failed switch hybrid")

	e.failing = nil

	check(t, w, e,
		"switch hybrid",
		"notify Switched to hybrid: joined the network of router "+office+".",
	)
	check(t, w, e)
}

// A failed switch doesn't start counting away_checks again.
func TestRetry_Away(t *testing.T) {
	e := newEnv(t, serverWithAdapter, "server")
	e.live.Lid.Closed = true
	w, c, _ := newWatcher(e)

	e.live.Supply.Source = mac.Battery
	e.adapters = nil

	check(t, w, e)

	c.advance(30 * time.Second)

	e.failing = []string{"switch"}

	checkFails(t, w, e, "failed switch laptop")

	e.failing = []string{"helper sleepnow"}

	check(t, w, e,
		"switch laptop",
		"notify Switched to laptop: on battery without its adapter: taken along.",
		"failed helper sleepnow",
	)

	e.failing = nil

	check(t, w, e, "helper sleepnow")
	check(t, w, e)
}

// Wake-ups that can't be cancelled stop nothing, and are tried again.
func TestRetry_CancelWakeUps(t *testing.T) {
	e, w, _ := asleep(t, serverWithPowerCut)

	e.apply("hybrid")
	e.live.Supply.Source = mac.Power
	e.failing = []string{"helper wake-cancel"}

	check(t, w, e, "failed helper wake-cancel", "helper pmset -a disablesleep 1")
	check(t, w, e, "failed helper wake-cancel")

	e.failing = nil

	check(t, w, e, "helper wake-cancel")
	check(t, w, e)
}

// A power cut whose sleep fails half way goes on at the next check.
func TestRetry_PowerCut(t *testing.T) {
	e := newEnv(t, serverWithPowerCut, "server")
	e.live.Lid.Closed = true
	w, c, _ := newWatcher(e)

	e.live.Supply.Source = mac.Battery
	check(t, w, e, "notify Power cut: running on battery for up to 60 minutes.")

	c.advance(time.Hour)

	// Without a wake-up it doesn't sleep.
	e.failing = []string{"helper wake-at"}

	checkFails(t, w, e, "helper wake-cancel", "failed helper wake-at 12/31/26 23:30:00")

	e.failing = nil

	check(t, w, e,
		"helper wake-cancel",
		"helper wake-at 12/31/26 23:30:00",
		"helper pmset -a disablesleep 0",
		"helper sleepnow",
	)
}

// The watcher tells once when the live settings differ.
func TestDifferences(t *testing.T) {
	e := newEnv(t, "", "laptop")
	w, _, _ := newWatcher(e)

	check(t, w, e)

	e.live.Settings.Power[mac.Power]["displaysleep"] = 1

	check(t, w, e, "notify The live settings differ from laptop: see sam status.")
	check(t, w, e)
}

const serverNotBack = "notify The config has no server any more, so sam doesn't switch back to it."

// A switch back to a profile that is gone is dropped once, and the other
// automatic switches work in the same check.
func TestSwitchBack_ProfileGone(t *testing.T) {
	for _, reason := range []string{state.ReasonLowBattery, state.ReasonAway} {
		for _, source := range []mac.Source{mac.Power, mac.Battery} {
			t.Run(reason+" on "+string(source), func(t *testing.T) {
				e := newEnv(t, laptopNetworks, "laptop")
				e.back = &state.SwitchBack{To: "server", Reason: reason}
				e.live.Supply.Source = mac.Battery
				w, _, log := newWatcher(e)

				check(t, w, e)

				e.live.Supply.Source = source
				delete(e.cfg.Profiles, "server")

				e.gateways = []string{office}

				check(t, w, e,
					"drop the switch back to server",
					serverNotBack,
					"switch hybrid",
					"notify Switched to hybrid: joined the network of router "+office+".",
				)

				check(t, w, e)
				logged(t, log, "not switching back to it", 1)
			})
		}
	}
}

// While the state can't be written the other switches work all the same, and
// the user is told once it's gone.
func TestSwitchBack_ProfileGoneUnwritable(t *testing.T) {
	e := newEnv(t, laptopNetworks, "laptop")
	e.back = &state.SwitchBack{To: "server", Reason: state.ReasonLowBattery}
	delete(e.cfg.Profiles, "server")

	e.failing = []string{"drop"}
	w, _, log := newWatcher(e)

	check(t, w, e, "failed drop the switch back to server")
	check(t, w, e, "failed drop the switch back to server")
	logged(t, log, "is still there", 1)

	e.failing = nil

	check(t, w, e, "drop the switch back to server", serverNotBack)
	check(t, w, e)
}

// An invalid config doesn't tell that a profile is gone: the last valid one
// decides, and without one the switch back stays.
func TestSwitchBack_InvalidConfig(t *testing.T) {
	const yaml = "profiles:\n  hybrid:\n    low_battery: { switch_back: true }\n"

	invalid := errors.New("line 3: field sssh not found")

	t.Run("after a valid one", func(t *testing.T) {
		e := newEnv(t, yaml, "laptop")
		e.back = &state.SwitchBack{To: "hybrid", Reason: state.ReasonLowBattery}
		e.live.Supply.Source = mac.Battery
		w, _, _ := newWatcher(e)

		check(t, w, e)

		e.cfgErr = invalid

		check(t, w, e, "notify "+lastValid)

		e.live.Supply.Source = mac.Power

		check(t, w, e, "switch hybrid", "notify Switched to hybrid: back on power.")
	})

	t.Run("at the start", func(t *testing.T) {
		e := newEnv(t, yaml, "laptop")
		e.applied = e.cfg.Profiles["laptop"]
		e.back = &state.SwitchBack{To: "hybrid", Reason: state.ReasonLowBattery}
		e.cfgErr = invalid
		w, _, _ := newWatcher(e)

		check(t, w, e, "notify "+noneValid)
		check(t, w, e)

		e.cfgErr = nil

		check(t, w, e, "switch hybrid", "notify Switched to hybrid: back on power.")
	})
}

const (
	lastValid  = "The config can't be used, so sam goes on with the last valid one: see sam status."
	noneValid  = "The config can't be used, so nothing switches automatically: see sam status."
	serverGone = "The config has no server any more, so nothing switches automatically: see sam status."
)

// logged fails when line isn't in the log n times.
func logged(t *testing.T, log *bytes.Buffer, line string, n int) {
	t.Helper()

	if got := strings.Count(log.String(), line); got != n {
		t.Errorf("the log has %q %d times, want %d:\n%s", line, got, n, log)
	}
}

// An invalid config notifies once per error, and the automatic switches go on
// with the last valid one.
func TestInvalidConfig(t *testing.T) {
	e := newEnv(t, "watch: { interval_seconds: 10 }\n", "hybrid")
	w, _, log := newWatcher(e)

	check(t, w, e)

	e.cfgErr = errors.New("line 3: field low_batery not found")

	check(t, w, e, "notify "+lastValid)
	check(t, w, e)

	if got := w.Interval(); got != 10*time.Second {
		t.Errorf("Interval = %v, want the last valid config's 10s", got)
	}

	e.cfgErr = errors.New("line 4: field sssh not found")

	check(t, w, e, "notify "+lastValid)
	check(t, w, e)

	e.live.Supply.Source = mac.Battery
	e.live.Supply.BatteryPercent = new(19)

	check(t, w, e,
		"helper pmset -a disablesleep 0",
		"switch laptop",
		"notify Switched to laptop: the battery is below 20%.",
	)

	logged(t, log, "low_batery", 1)
	logged(t, log, "sssh", 1)
}

// The config counts again from the check after the fix, and an error that comes
// back notifies again.
func TestInvalidConfig_Fixed(t *testing.T) {
	e := newEnv(t, "", "laptop")
	w, _, log := newWatcher(e)

	check(t, w, e)

	e.cfgErr = errors.New("line 3: field sssh not found")
	e.cfg.Watch.IntervalSeconds = 60

	check(t, w, e, "notify "+lastValid)

	broken := e.cfgErr
	e.cfgErr = nil

	check(t, w, e)
	logged(t, log, "the config is valid again", 1)

	if got := w.Interval(); got != time.Minute {
		t.Errorf("Interval after the fix = %v, want 1m", got)
	}

	e.cfgErr = broken

	check(t, w, e, "notify "+lastValid)
}

// A watcher that starts with an invalid config has no last valid one: it says
// so, does nothing, and works from the check after the fix.
func TestInvalidConfig_AtTheStart(t *testing.T) {
	e := newEnv(t, "", "hybrid")
	e.applied = e.cfg.Profiles["hybrid"]
	e.back = &state.SwitchBack{To: "server", Reason: state.ReasonLowBattery}
	e.cfgErr = errors.New("line 3: field sssh not found")
	e.live.Supply.Source = mac.Battery
	e.live.Supply.BatteryPercent = new(19)
	w, _, log := newWatcher(e)

	check(t, w, e, "notify "+noneValid)
	check(t, w, e)
	logged(t, log, "sssh", 1)

	if got := w.Interval(); got != 30*time.Second {
		t.Errorf("Interval = %v, want the default 30s", got)
	}

	e.cfgErr = nil

	check(t, w, e,
		"helper pmset -a disablesleep 0",
		"switch laptop",
		"notify Switched to laptop: the battery is below 20%.",
	)
}

// A power cut an earlier watcher left still ends when the power is back.
func TestInvalidConfig_AtTheStartOfAPowerCut(t *testing.T) {
	e, _, c := asleep(t, serverWithPowerCut)
	e.applied = e.cfg.Profiles["server"]
	e.cfgErr = errors.New("line 3: field sssh not found")

	w := restarted(e, c)

	check(t, w, e, "notify "+noneValid)

	e.live.Supply.Source = mac.Power

	check(t, w, e, "helper pmset -a disablesleep 1", "helper wake-cancel")

	e.cfgErr = nil

	check(t, w, e)
}

// A Mac that can't be read fails every check, whatever the config.
func TestLiveStateUnreadable(t *testing.T) {
	e := newEnv(t, "", "hybrid")
	w, _, _ := newWatcher(e)

	e.liveErr = errors.New("pmset failed")

	checkFails(t, w, e)
	checkFails(t, w, e)

	e.cfgErr = errors.New("line 3: field sssh not found")

	checkFails(t, w, e, "notify "+lastValid)
	checkFails(t, w, e)
}

// An active profile that is gone from the config notifies once, and again when
// it goes after it was back.
func TestProfileGone(t *testing.T) {
	e := newEnv(t, "", "server")
	server := e.cfg.Profiles["server"]
	e.applied = server
	w, _, log := newWatcher(e)

	check(t, w, e)

	delete(e.cfg.Profiles, "server")

	check(t, w, e, "notify "+serverGone)
	check(t, w, e)

	// An error in between says nothing about the profile.
	e.cfgErr = errors.New("line 3: field sssh not found")

	check(t, w, e, "notify "+lastValid)

	e.cfgErr = nil

	check(t, w, e)
	logged(t, log, "the config has no server any more", 1)

	e.cfg.Profiles["server"] = server

	check(t, w, e)

	delete(e.cfg.Profiles, "server")

	check(t, w, e, "notify "+serverGone)
}

type notInstalled struct{ env }

func (notInstalled) Load(context.Context, config.Config) (watch.Snapshot, error) {
	return watch.Snapshot{}, nil
}

func TestNotInstalled(t *testing.T) {
	e := &notInstalled{env{t: t}}
	w := &watch.Watcher{Env: e, Now: time.Now}

	if err := w.Check(t.Context()); err != nil || e.calls != nil {
		t.Errorf("Check before install = %v, %q", err, e.calls)
	}
}
