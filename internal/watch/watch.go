// Package watch is the watcher's logic: what `sam watch` does on every power
// event and every watch.interval_seconds. It reaches the Mac only through Env,
// so the tests drive it with fakes and a fake clock.
package watch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/specsnl/specs-agentic-mode/internal/config"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/profile"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

// WakeLayout is the date pmset schedule wake takes: MM/dd/yy HH:mm:ss.
const WakeLayout = "01/02/06 15:04:05"

// checkSlack is how much later than planned a check, or earlier a scheduled
// wake-up, can come.
const checkSlack = 30 * time.Second

// Snapshot is what a check works from.
type Snapshot struct {
	// Active is the active profile; nil before install.
	Active *state.Active

	// NotInstalledIn is the state directory when it holds no installation;
	// empty when it does.
	NotInstalledIn string

	Live  mac.State
	Diffs []profile.Difference
}

// Env is everything the watcher does to the Mac.
type Env interface {
	// LoadConfig reads the config.
	LoadConfig() (config.Config, error)

	// Load reads the active profile, the live state and the differences from
	// what cfg asks.
	Load(ctx context.Context, cfg config.Config) (Snapshot, error)

	// LoadPowerCut reads the power cut an earlier watcher saved; nil without
	// one.
	LoadPowerCut() (*state.PowerCut, error)

	// SavePowerCut saves the power cut, or removes it when it's nil.
	SavePowerCut(c *state.PowerCut) error

	// DropSwitchBack removes back from the saved active profile, without
	// changing anything on the Mac.
	DropSwitchBack(back state.SwitchBack) error

	// Adapters returns the MAC addresses of the network interfaces there are.
	Adapters(ctx context.Context) ([]string, error)

	// Gateways returns the MAC addresses of the routers of the networks the
	// Mac is on.
	Gateways(ctx context.Context) ([]string, error)

	// BootSession returns a value that is different after every start of the Mac.
	BootSession(ctx context.Context) (string, error)

	// Idle returns the time since the last keyboard, mouse or trackpad input.
	Idle(ctx context.Context) (time.Duration, error)

	// ExternalScreen reports whether an external screen is attached, also one in
	// standby.
	ExternalScreen(ctx context.Context) (bool, error)

	// Switch applies a profile of cfg, as `sam use --force` does, and returns
	// the settings the Mac now has. back is the switch to undo later, or nil.
	Switch(ctx context.Context, cfg config.Config, name string, back *state.SwitchBack) (mac.Settings, error)

	// Helper runs the root helper.
	Helper(ctx context.Context, args ...string) error

	// Notify shows a macOS notification.
	Notify(ctx context.Context, message string) error
}

// Watcher keeps what a check needs to remember between checks.
type Watcher struct {
	Env Env
	Now func() time.Time

	// Log takes a line per thing the watcher does.
	Log io.Writer

	// cfg is the last valid config; without profiles before there was one.
	// cfgErr is why the config can't be used now; empty when it can.
	cfg    config.Config
	cfgErr string

	// gone is the active profile the config no longer had at the last check;
	// empty when it had it.
	gone string

	// undropped is set while the switch back to a profile that is gone couldn't
	// be removed from the state.
	undropped bool

	// lastSource is the power source the last check acted on.
	lastSource mac.Source

	// awayStreak counts the checks that found the Mac on battery without its
	// adapter, and backStreak the ones that found it on power with it again,
	// for switching back after away.
	awayStreak, backStreak streak

	// gateways are the routers the last check found, for telling when the Mac
	// joins a network; nil before a check that read them. Without the ones of a
	// network whose switch failed, so the next check finds it joined again.
	gateways []string

	// interval is the config's watch.interval_seconds at the last check.
	interval time.Duration

	// cut is the power cut the active profile is riding out; nil without one.
	// It's also in the state directory, for the next watcher, which resumes it
	// at its first check.
	cut     *state.PowerCut
	resumed bool

	// unsaved is set while the state directory doesn't have cut as it is.
	unsaved bool

	// boot is the start of the Mac this watcher runs in; empty until it's read.
	// bootUnknown is set once reading it failed.
	boot        string
	bootUnknown bool

	// wakeAt is when the wake-up scheduled last is due.
	wakeAt time.Time

	// cancelDue is set while the pending wake-ups couldn't be cancelled.
	cancelDue bool

	// sleepDue is the profile that asked to sleep the closed Mac, until that
	// succeeded; empty without one.
	sleepDue string

	// lastCheck is when the last check began, lidOpen whether it found the lid
	// open, and asleep whether it slept the Mac for a power cut.
	lastCheck time.Time
	lidOpen   bool
	asleep    bool

	// usedAt is when a check last saw that somebody came to the Mac, apart from
	// input, which macOS keeps the time of.
	usedAt time.Time

	// idleUnknown is set while the time since the last input can't be read.
	idleUnknown bool

	// closedUnknown is set while it can't be read whether somebody uses the Mac
	// with its lid closed.
	closedUnknown bool

	lastDiffs string

	// notInstalledIn is the last check's Snapshot.NotInstalledIn, to log it once.
	notInstalledIn string
}

// streak counts checks in a row that found the same.
type streak struct {
	count int
	last  time.Time
}

// add counts a check at now, unless it comes within gap of the last one that
// counted: a power event brings checks closer together than interval_seconds,
// and those say nothing about the Mac a while later.
func (s *streak) add(now time.Time, gap time.Duration) int {
	if s.count == 0 || now.Sub(s.last) >= gap {
		s.count++
		s.last = now
	}

	return s.count
}

// Check looks at the Mac once and does what the active profile asks.
func (w *Watcher) Check(ctx context.Context) error {
	w.readConfig(ctx)

	snap, err := w.Env.Load(ctx, w.cfg)
	if err != nil {
		return err
	}

	w.noteUse(snap.Live.Lid)
	w.interval = w.cfg.Watch.Interval()

	if dir := snap.NotInstalledIn; dir != w.notInstalledIn {
		w.notInstalledIn = dir

		if dir != "" {
			w.logf("no installation in %s: doing nothing until `sam install` has run", dir)
		}
	}

	if snap.Active == nil {
		w.resetStreaks()
		w.cut = nil
		w.unsaved = false
		w.resumed = false
		w.cancelDue = false
		w.sleepDue = ""

		return nil
	}

	if !w.resumed {
		w.resume(ctx, snap.Active.Profile)
	} else if w.unsaved {
		w.saveCut()
	}

	if w.cut != nil && w.cut.Profile != snap.Active.Profile {
		w.logf("%s is active: the power cut in %s is over", snap.Active.Profile, w.cut.Profile)

		w.dropCut(ctx)
	} else if w.cancelDue && w.cut == nil {
		w.cancelWakeUps(ctx)
	}

	live := snap.Live
	onBattery := live.Supply.OnBattery()

	p, ok := w.cfg.Profiles[snap.Active.Profile]
	w.noteGone(ctx, snap.Active.Profile, ok)

	if !ok {
		if w.cut != nil && !onBattery {
			return w.powerBackWithoutProfile(ctx, snap.Active, live)
		}

		return nil
	}

	w.dropSwitchBack(ctx, snap.Active)

	if w.cut != nil && !onBattery {
		w.lastSource = live.Supply.Source

		err := w.powerBack(ctx, snap.Active)
		if err != nil && p.PowerCut != nil {
			// A closed Mac may sleep again before the next check tries again.
			return errors.Join(err, w.keepWakeUp(ctx, p.PowerCut))
		}

		return err
	}

	if w.cut != nil && p.PowerCut == nil {
		w.logf("%s has no power_cut any more", snap.Active.Profile)

		return w.endCut(ctx, snap.Active)
	}

	// What this check changes itself isn't a difference to report.
	var acted bool

	if p.LidClosed == config.LidClosedAwakeOnPower {
		if acted, err = w.followPower(ctx, snap.Active.Profile, live); err != nil {
			return err
		}

		live.Settings.DisableSleep = !onBattery
	}

	w.lastSource = live.Supply.Source

	if w.sleepDue == snap.Active.Profile && onBattery && live.Lid.Closed && !live.Settings.DisableSleep {
		w.logf("on battery with the lid closed: sleeping")

		return w.sleepNow(ctx)
	}

	w.sleepDue = ""

	adapters, err := w.Env.Adapters(ctx)
	if err != nil {
		return err
	}

	if back := snap.Active.SwitchBack; back != nil {
		if w.reasonGone(back, onBattery, adapters) {
			why := "back on power"
			if back.Reason == state.ReasonAway {
				why = "back on power with its adapter"
			}

			return w.switchTo(ctx, back.To, why, live, nil)
		}
	}

	before := w.gateways

	if n, err := w.joined(ctx, p.Network); err != nil || n != nil {
		if err != nil {
			return err
		}

		if err := w.switchTo(ctx, n.SwitchTo, "joined the network of router "+n.GatewayMAC, live, nil); err != nil {
			w.gateways = before

			return err
		}

		return nil
	}

	if a := p.Away; a != nil && a.AdapterMAC != "" && onBattery && !slices.Contains(adapters, a.AdapterMAC) {
		if w.awayStreak.add(w.Now(), w.cfg.Watch.Interval()) >= w.cfg.Watch.AwayChecks {
			back := switchBack(a.SwitchBack, snap.Active.Profile, state.ReasonAway)

			return w.switchTo(ctx, a.SwitchTo, "on battery without its adapter: taken along", live, back)
		}
	} else {
		w.awayStreak = streak{}
	}

	if lb := p.LowBattery; lb != nil && onBattery && below(live.Supply, lb.MinBatteryPercent) {
		back := switchBack(lb.SwitchBack, snap.Active.Profile, state.ReasonLowBattery)

		return w.switchTo(ctx, lb.SwitchTo, fmt.Sprintf("the battery is below %d%%", lb.MinBatteryPercent), live, back)
	}

	if pc := p.PowerCut; pc != nil && onBattery && adapterThere(p.Away, adapters) {
		return w.powerCut(ctx, snap.Active.Profile, pc, live)
	}

	// The adapter is gone during a power cut: away decides, at the next checks.
	if w.cut != nil {
		return w.keepWakeUp(ctx, p.PowerCut)
	}

	if !acted {
		w.reportDiffs(ctx, snap)
	}

	return nil
}

// Interval is how long to wait for the next check without a power event: the
// config's at the last check, which a failed load leaves unchanged.
func (w *Watcher) Interval() time.Duration {
	if w.interval == 0 {
		return config.Default().Watch.Interval()
	}

	return w.interval
}

// readConfig reads the config, and keeps the last valid one when that fails. It
// tells the user once per error.
func (w *Watcher) readConfig(ctx context.Context) {
	cfg, err := w.Env.LoadConfig()
	if err == nil {
		if w.cfgErr != "" {
			w.logf("the config is valid again")
		}

		w.cfg, w.cfgErr = cfg, ""

		return
	}

	if err.Error() == w.cfgErr {
		return
	}

	w.cfgErr = err.Error()

	if w.cfg.Profiles == nil {
		w.logf("no automatic switches until the config is fixed: %v", err)
		w.notify(ctx, "The config can't be used, so nothing switches automatically: see sam status.")

		return
	}

	w.logf("going on with the last valid config: %v", err)
	w.notify(ctx, "The config can't be used, so sam goes on with the last valid one: see sam status.")
}

// noteGone tells the user once when the config no longer has the active
// profile. An invalid config says nothing about that.
func (w *Watcher) noteGone(ctx context.Context, name string, there bool) {
	if there {
		w.gone = ""

		return
	}

	if w.cfgErr != "" || w.gone == name {
		return
	}

	w.gone = name

	w.logf("the config has no %s any more: no automatic switches until another profile is active", name)
	w.notify(ctx, fmt.Sprintf("The config has no %s any more, so nothing switches automatically: see sam status.", name))
}

// dropSwitchBack drops a switch back to a profile the config no longer has, so
// it doesn't fail at every check. This check goes on without it, also when the
// state can't be written; the next one tries that again.
func (w *Watcher) dropSwitchBack(ctx context.Context, active *state.Active) {
	back := active.SwitchBack
	if back == nil {
		return
	}

	if _, ok := w.cfg.Profiles[back.To]; ok {
		return
	}

	active.SwitchBack = nil
	w.backStreak = streak{}

	if err := w.Env.DropSwitchBack(*back); err != nil {
		if !w.undropped {
			w.logf("the switch back to %s, which the config no longer has, is still there: %v", back.To, err)
		}

		w.undropped = true

		return
	}

	w.undropped = false

	w.logf("the config has no %s any more: not switching back to it", back.To)
	w.notify(ctx, fmt.Sprintf("The config has no %s any more, so sam doesn't switch back to it.", back.To))
}

// reasonGone reports whether the reason for an automatic switch is gone: the
// Mac is on power, and after away it has its adapter again, at
// watch.away_checks checks in a row, watch.interval_seconds apart.
func (w *Watcher) reasonGone(back *state.SwitchBack, onBattery bool, adapters []string) bool {
	if onBattery {
		w.backStreak = streak{}

		return false
	}

	if back.Reason != state.ReasonAway {
		return true
	}

	from, ok := w.cfg.Profiles[back.To]
	if !ok || from.Away == nil || !slices.Contains(adapters, from.Away.AdapterMAC) {
		w.backStreak = streak{}

		return false
	}

	return w.backStreak.add(w.Now(), w.cfg.Watch.Interval()) >= w.cfg.Watch.AwayChecks
}

// joined returns the first of networks whose router wasn't there at the last
// check and is now: the Mac joined it. The first check only notes the routers,
// so a restart of the watcher doesn't switch. A profile without networks reads
// nothing.
func (w *Watcher) joined(ctx context.Context, networks []config.Network) (*config.Network, error) {
	if len(networks) == 0 {
		w.gateways = nil

		return nil, nil
	}

	gateways, err := w.Env.Gateways(ctx)
	if err != nil {
		return nil, err
	}

	before := w.gateways
	w.gateways = append([]string{}, gateways...)

	if before == nil {
		return nil, nil
	}

	for i, n := range networks {
		if slices.Contains(gateways, n.GatewayMAC) && !slices.Contains(before, n.GatewayMAC) {
			return &networks[i], nil
		}
	}

	return nil, nil
}

// switchBack is the switch to undo later when switch_back is on; nil when off.
func switchBack(on bool, from, reason string) *state.SwitchBack {
	if !on {
		return nil
	}

	return &state.SwitchBack{To: from, Reason: reason}
}

func (w *Watcher) resetStreaks() {
	w.awayStreak = streak{}
	w.backStreak = streak{}
}

// wall is the time without Go's monotonic reading, which may stand still while
// the Mac sleeps: a power cut lasts through its sleeps.
func (w *Watcher) wall() time.Time { return w.Now().Round(0) }

// followPower makes lid_closed: awake_on_power follow the power source, and
// asks to sleep a Mac that went to battery with the lid closed. It reports
// whether it changed disablesleep.
func (w *Watcher) followPower(ctx context.Context, name string, live mac.State) (bool, error) {
	want := !live.Supply.OnBattery()
	acted := live.Settings.DisableSleep != want

	if acted {
		w.logf("on %s: disablesleep %s", live.Supply.Source, profile.OnOff(want))

		if err := w.Env.Helper(ctx, "pmset", "-a", profile.DisableSleep, b2i(want)); err != nil {
			return false, err
		}
	}

	if acted || w.lastSource != live.Supply.Source {
		w.sleepDue = name
	}

	return acted, nil
}

// sleepNow sleeps the Mac for the profile in sleepDue. While that fails, the
// next checks try again, as long as the Mac is closed and on battery.
func (w *Watcher) sleepNow(ctx context.Context) error {
	if err := w.Env.Helper(ctx, "sleepnow"); err != nil {
		return err
	}

	w.sleepDue = ""

	return nil
}

// switchTo switches profiles, tells the user, and sleeps the Mac when its lid
// is closed and the new profile lets it sleep that way. It only fails when the
// switch did, and then the next check has to switch again.
func (w *Watcher) switchTo(ctx context.Context, name, why string, live mac.State, back *state.SwitchBack) error {
	w.logf("switching to %s: %s", name, why)

	settings, err := w.Env.Switch(ctx, w.cfg, name, back)
	if err != nil {
		return err
	}

	w.resetStreaks()
	w.notify(ctx, fmt.Sprintf("Switched to %s: %s.", name, why))
	w.dropCut(ctx)

	if live.Lid.Closed && !settings.DisableSleep {
		w.logf("the lid is closed and %s sleeps with it closed: sleeping", name)

		w.sleepDue = name
		if err := w.sleepNow(ctx); err != nil {
			w.logf("%v", err)
		}
	}

	return nil
}

// powerCut keeps the Mac running on battery until max_minutes have passed or
// the battery runs below min_battery_percent, then sleeps it with a wake-up, at
// every check that finds it awake again. While somebody uses it, it stays awake.
func (w *Watcher) powerCut(ctx context.Context, name string, pc *config.PowerCut, live mac.State) error {
	now := w.wall()

	if w.cut == nil {
		w.cut = &state.PowerCut{Profile: name, Since: now, BootSession: w.bootSession(ctx)}
		w.saveCut()
		w.logf("power cut: running on battery for up to %d minutes", pc.MaxMinutes)
		w.notify(ctx, fmt.Sprintf("Power cut: running on battery for up to %d minutes.", pc.MaxMinutes))
	} else if !w.cut.Slept && w.cut.BootSession == "" {
		// It couldn't be read before, or the file didn't have it.
		if boot := w.bootSession(ctx); boot != "" {
			w.cut.BootSession = boot
			w.saveCut()
		}
	}

	// The clock was set back: count from now, not from a time still to come.
	if now.Before(w.cut.Since) {
		w.cut.Since = now
		w.saveCut()
	}

	over := now.Sub(w.cut.Since) >= time.Duration(pc.MaxMinutes)*time.Minute || below(live.Supply, pc.MinBatteryPercent)
	if !w.cut.Slept && !over {
		return nil
	}

	if w.inUse(ctx, pc, live.Lid) {
		return w.keepWakeUp(ctx, pc)
	}

	if w.cut.Slept {
		w.logf("still on battery: sleeping again")
	} else {
		w.logf("power cut: sleeping, waking every %d minutes to check for power", pc.WakeEveryMinutes)

		// Before anything changes, so a watcher that starts after a crash undoes it.
		w.cut.Slept = true
		w.saveCut()
	}

	// First: a closed Mac may sleep as soon as disablesleep is off.
	if err := w.scheduleWakeUp(ctx, pc); err != nil {
		return err
	}

	if live.Settings.DisableSleep {
		if err := w.Env.Helper(ctx, "pmset", "-a", profile.DisableSleep, "0"); err != nil {
			return err
		}
	}

	if err := w.Env.Helper(ctx, "sleepnow"); err != nil {
		return err
	}

	w.asleep = true

	return nil
}

// noteUse notes in usedAt that somebody came to the Mac: they opened the lid,
// or woke the Mac. Neither has to count as input. A new watcher doesn't know
// what came before it, so an open lid at its first check counts too.
func (w *Watcher) noteUse(lid mac.Lid) {
	now := w.wall()

	// A lid that closed and opened again while the Mac slept shows no change.
	slept := w.asleep || now.Sub(w.lastCheck) > w.Interval()+checkSlack
	scheduled := !now.Before(w.wakeAt.Add(-checkSlack)) && !now.After(w.wakeAt.Add(w.Interval()+checkSlack))

	if !lid.Closed && (!w.lidOpen || slept && !scheduled) {
		w.usedAt = now
	}

	w.lastCheck = now
	w.lidOpen = !lid.Closed
	w.asleep = false
}

// inUse reports whether somebody is at the Mac: the lid is open, with a sign of
// use in the last in_use_minutes. An open lid alone isn't one: it also cools
// better. When the last input can't be read, an open lid counts as in use.
func (w *Watcher) inUse(ctx context.Context, pc *config.PowerCut, lid mac.Lid) bool {
	if lid.Closed {
		return w.inUseClosed(ctx, pc)
	}

	// Negative after the clock was set back; then only the input counts.
	if since := w.wall().Sub(w.usedAt); since >= 0 && since < pc.InUse() {
		return true
	}

	idle, err := w.Env.Idle(ctx)
	if err != nil && !w.idleUnknown {
		w.logf("staying awake while the lid is open: %v", err)
	}

	w.idleUnknown = err != nil

	return err != nil || idle < pc.InUse()
}

// inUseClosed is inUse with the lid closed: there is an external screen, and
// input in the last in_use_minutes. Input alone isn't enough: a Mac that was
// just closed and put in a bag had that too. For the same reason a closed Mac
// isn't in use when one of the two can't be read.
func (w *Watcher) inUseClosed(ctx context.Context, pc *config.PowerCut) bool {
	var screen bool

	idle, err := w.Env.Idle(ctx)
	if err == nil && idle < pc.InUse() {
		screen, err = w.Env.ExternalScreen(ctx)
	}

	if err != nil && !w.closedUnknown {
		w.logf("a closed Mac counts as not in use: %v", err)
	}

	w.closedUnknown = err != nil

	return err == nil && screen
}

// scheduleWakeUp schedules the next wake-up of a power cut, instead of the one
// before.
func (w *Watcher) scheduleWakeUp(ctx context.Context, pc *config.PowerCut) error {
	w.cancelWakeUps(ctx)

	at := w.wall().Add(time.Duration(pc.WakeEveryMinutes) * time.Minute)

	if err := w.Env.Helper(ctx, "wake-at", at.Format(WakeLayout)); err != nil {
		return err
	}

	w.wakeAt = at

	return nil
}

// keepWakeUp schedules the next wake-up once the last one is due, for a Mac
// that is awake after a power cut slept it: closing the lid sleeps it before
// the watcher can schedule one.
func (w *Watcher) keepWakeUp(ctx context.Context, pc *config.PowerCut) error {
	if !w.cut.Slept || w.wall().Before(w.wakeAt) {
		return nil
	}

	return w.scheduleWakeUp(ctx, pc)
}

// powerBack ends a power cut on power.
func (w *Watcher) powerBack(ctx context.Context, active *state.Active) error {
	slept := w.cut.Slept

	w.resetStreaks()
	w.logf("the power is back")

	if err := w.endCut(ctx, active); err != nil {
		return err
	}

	if slept {
		w.notify(ctx, fmt.Sprintf("The power is back: %s again.", active.Profile))
	}

	return nil
}

// powerBackWithoutProfile ends a power cut on power when the config no longer
// has its profile, or no config was valid yet. That can't be applied again, so
// lid-closed sleep goes back to what the profile set when it was applied.
func (w *Watcher) powerBackWithoutProfile(ctx context.Context, active *state.Active, live mac.State) error {
	w.logf("the power is back, without a config for %s", active.Profile)

	awake := profile.Expect(mac.Settings{}, active.Applied, live.Supply.Source).Settings.DisableSleep

	if w.cut.Slept && awake && !live.Settings.DisableSleep {
		if err := w.Env.Helper(ctx, "pmset", "-a", profile.DisableSleep, "1"); err != nil {
			return err
		}
	}

	w.dropCut(ctx)

	return nil
}

// endCut ends a power cut. After one that slept the Mac, the profile is applied
// again, disablesleep included, and the pending wake-ups go. The cut is
// forgotten last, so one that couldn't be ended isn't lost.
func (w *Watcher) endCut(ctx context.Context, active *state.Active) error {
	if w.cut.Slept {
		w.logf("applying %s again", active.Profile)

		if _, err := w.Env.Switch(ctx, w.cfg, active.Profile, active.SwitchBack); err != nil {
			return err
		}
	}

	w.dropCut(ctx)

	return nil
}

// dropCut cancels the wake-ups of the power cut, if there is one, and forgets
// it.
func (w *Watcher) dropCut(ctx context.Context) {
	if w.cut == nil {
		return
	}

	if w.cut.Slept {
		w.cancelWakeUps(ctx)
	}

	w.cut = nil
	w.saveCut()
}

// cancelWakeUps cancels the pending wake-ups. A failure costs a wake-up too
// many, which mustn't stop anything else: the next check tries again.
func (w *Watcher) cancelWakeUps(ctx context.Context) {
	err := w.Env.Helper(ctx, "wake-cancel")
	if err != nil && !w.cancelDue {
		w.logf("the pending wake-ups are still there: %v", err)
	}

	w.cancelDue = err != nil
}

// resume takes over the power cut a watcher before this one saved. One from
// before the Mac started counts the time it was off, so it's dropped, unless it
// slept the Mac: what that changed outlasts a reboot, and has to be undone.
func (w *Watcher) resume(ctx context.Context, active string) {
	w.resumed = true

	cut, err := w.Env.LoadPowerCut()
	if err != nil {
		// There was a cut. Ending one that slept the Mac also ends one that didn't.
		w.logf("a power cut that can't be read, taken as one that slept the Mac: %v", err)

		w.cut = &state.PowerCut{Profile: active, Since: w.wall(), Slept: true}
		w.saveCut()

		return
	}

	w.cut = cut

	if cut == nil {
		return
	}

	since := cut.Since.Local().Format(time.DateTime)

	if !cut.Slept && w.rebooted(ctx, cut) {
		w.logf("dropping the power cut in %s since %s: the Mac was started again, and it hadn't slept in it", cut.Profile, since)
		w.dropCut(ctx)

		return
	}

	w.logf("a power cut in %s since %s, from before this watcher", cut.Profile, since)
}

// rebooted reports whether the Mac was started again since cut was saved; false
// when that isn't known.
func (w *Watcher) rebooted(ctx context.Context, cut *state.PowerCut) bool {
	boot := w.bootSession(ctx)
	if boot == "" {
		return false
	}

	if cut.BootSession == "" {
		w.logf("the saved power cut doesn't say which start of the Mac it's from: going on with it")

		return false
	}

	return cut.BootSession != boot
}

// bootSession is the start of the Mac this watcher runs in, read once; empty
// while it can't be read.
func (w *Watcher) bootSession(ctx context.Context) string {
	if w.boot != "" {
		return w.boot
	}

	boot, err := w.Env.BootSession(ctx)
	if err != nil {
		if !w.bootUnknown {
			w.logf("a power cut goes on after a reboot too: %v", err)
		}

		w.bootUnknown = true

		return ""
	}

	w.boot = boot

	return boot
}

// saveCut saves the power cut for the next watcher. This one works from memory,
// so a failure stops nothing; the next check saves again.
func (w *Watcher) saveCut() {
	err := w.Env.SavePowerCut(w.cut)
	if err != nil && !w.unsaved {
		w.logf("a restart now would lose track of the power cut: %v", err)
	}

	w.unsaved = err != nil
}

// reportDiffs notifies once when the live settings start to differ, or differ
// in another way.
func (w *Watcher) reportDiffs(ctx context.Context, snap Snapshot) {
	lines := make([]string, len(snap.Diffs))
	for i, d := range snap.Diffs {
		lines[i] = d.String()
	}

	key := strings.Join(lines, "\n")
	if key == w.lastDiffs {
		return
	}

	w.lastDiffs = key

	if key == "" {
		return
	}

	w.logf("the live settings differ:\n  %s", strings.Join(lines, "\n  "))
	w.notify(ctx, fmt.Sprintf("The live settings differ from %s: see sam status.", snap.Active.Profile))
}

func (w *Watcher) notify(ctx context.Context, message string) {
	if err := w.Env.Notify(ctx, message); err != nil {
		w.logf("notify: %v", err)
	}
}

func (w *Watcher) logf(format string, args ...any) {
	if w.Log == nil {
		return
	}

	fmt.Fprintf(w.Log, "%s %s\n", w.Now().Format(time.DateTime), fmt.Sprintf(format, args...))
}

// adapterThere reports whether the cabled adapter is still there; without an
// adapter_mac nobody can tell, and an unplugged Mac counts as a power cut.
func adapterThere(a *config.Away, adapters []string) bool {
	if a == nil || a.AdapterMAC == "" {
		return true
	}

	return slices.Contains(adapters, a.AdapterMAC)
}

func below(s mac.Supply, percent int) bool {
	return s.BatteryPercent != nil && *s.BatteryPercent < percent
}

func b2i(b bool) string {
	if b {
		return "1"
	}

	return "0"
}
