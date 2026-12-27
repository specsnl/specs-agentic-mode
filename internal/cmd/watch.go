package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/spf13/cobra"

	"github.com/specsnl/specs-agentic-mode/internal/config"
	"github.com/specsnl/specs-agentic-mode/internal/infra"
	"github.com/specsnl/specs-agentic-mode/internal/launchd"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/profile"
	"github.com/specsnl/specs-agentic-mode/internal/state"
	"github.com/specsnl/specs-agentic-mode/internal/watch"
	"github.com/specsnl/specs-agentic-mode/internal/xdg"
)

// streamRetry is how long the watcher waits before it starts pmset -g pslog
// again after it stopped.
const streamRetry = 10 * time.Second

// eventSettle is how long pmset -g pslog has to be quiet before the watcher
// checks: one power event prints several lines.
const eventSettle = time.Second

func newWatchCmd(d deps) *cobra.Command {
	return &cobra.Command{
		Use:   "watch",
		Short: "Run by launchd: switch automatically on power, adapter, battery and lid events",
		Long: `Run by the launchd agent nl.specs.agentic-mode.watch that install loads; it
keeps running until it's stopped, and writes what it does to stderr, which the
agent sends to ~/Library/Logs/specs-agentic-mode/watch.log. The log stays below
1 MB: the oldest lines go first.

It checks on every power source change (pmset -g pslog) and every
watch.interval_seconds of the config, 30 by default, and acts on the active
profile:

- away: on battery without the cabled adapter, watch.away_checks times in a
  row (2 by default), watch.interval_seconds apart: switches;
- power_cut: on battery with the adapter still there: keeps running, then
  sleeps with a wake-up, and applies the profile again when the power is back.
  It stays awake while somebody uses it: the lid is open or there is an
  external screen, and there was input in the last in_use_minutes (5 by
  default), or the lid was opened;
- low_battery: on battery below the percentage: switches;
- switch_back on away or low_battery: switches back once the reason is gone;
- network: on joining a network, told by its router's MAC address: switches;
- lid_closed: awake_on_power: disablesleep follows the power source.

After a switch it shows a notification, and sleeps the Mac when the lid is
closed and the new profile lets it sleep with the lid closed.

Only one watcher acts. Another one, started by hand for instance, says which
process that is, and waits until it stops to take over.

Once an upgrade replaced its binary it exits between two checks, and launchd
starts the new version.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			exe, err := d.exe()
			if err != nil {
				return err
			}

			binary := launchd.RunningBinary(launchd.Executable(exe))

			ctx := cmd.Context()
			events := make(chan struct{}, 1)

			t := d.newTurn(cmd, binary, func() { go d.powerEvents(ctx, cmd, events) })
			defer t.end()

			for {
				err := t.check(ctx)
				replaced := errors.Is(err, errReplaced)

				if err != nil && !replaced {
					t.logf("%v", err)
				}

				if replaced || binary.Replaced() {
					t.logf("sam was replaced: exiting, launchd starts the new version")

					return nil
				}

				// A new timer per check, so a changed interval counts from the next one.
				select {
				case <-ctx.Done():
					return nil
				case <-events:
				case <-time.After(t.w.Interval()):
				}
			}
		},
	}
}

// trimLog keeps the agent's log below its limit. A failure only goes to the
// debug log: the watcher runs without it, and it would repeat at every check.
func (d deps) trimLog() {
	home, err := xdg.Home(d.env)
	if err == nil {
		err = launchd.TrimLog(launchd.LogPath(home))
	}

	if err != nil {
		slog.Debug("the log isn't trimmed", "err", err)
	}
}

// powerEvents signals events once for the lines pmset -g pslog prints when the
// power source changes, and starts it again when it stops.
func (d deps) powerEvents(ctx context.Context, cmd *cobra.Command, events chan<- struct{}) {
	stream := d.stream
	if stream == nil {
		stream = infra.ExecRunner{Stderr: cmd.ErrOrStderr()}.Stream
	}

	var settled *time.Timer

	for ctx.Err() == nil {
		err := stream(ctx, infra.Command{Name: mac.PMSet, Args: []string{"-g", "pslog"}}, func(string) {
			if settled != nil {
				settled.Reset(eventSettle)

				return
			}

			settled = time.AfterFunc(eventSettle, func() {
				select {
				case events <- struct{}{}:
				default:
				}
			})
		})
		slog.Debug("pmset -g pslog stopped", "err", err)

		select {
		case <-ctx.Done():
		case <-time.After(streamRetry):
		}
	}
}

// watchEnv is the watcher's Env on the real Mac, through deps.
type watchEnv struct {
	d   deps
	cmd *cobra.Command

	// unlocked is set for a check without a state directory to lock. An install
	// may have made one since, but this isn't the watcher that acts there.
	unlocked bool
}

func (e watchEnv) LoadConfig() (config.Config, error) { return config.Load(e.d.env) }

func (e watchEnv) Load(ctx context.Context, cfg config.Config) (watch.Snapshot, error) {
	w, err := e.d.loadWith(ctx, e.cmd, cfg)
	if err != nil {
		return watch.Snapshot{}, err
	}

	snap := watch.Snapshot{Live: w.live, Diffs: w.diffs}
	if w.installed() && !e.unlocked {
		snap.Active = w.active
	} else {
		snap.NotInstalledIn = w.store.Dir
	}

	return snap, nil
}

func (e watchEnv) LoadPowerCut() (*state.PowerCut, error) {
	store, err := state.Open(e.d.env)
	if err != nil {
		return nil, err
	}

	return store.LoadPowerCut()
}

func (e watchEnv) SavePowerCut(c *state.PowerCut) error {
	store, err := state.Open(e.d.env)
	if err != nil {
		return err
	}

	return store.SavePowerCut(c)
}

func (e watchEnv) DropSwitchBack(back state.SwitchBack) error {
	store, err := state.Open(e.d.env)
	if err != nil {
		return err
	}

	return store.DropSwitchBack(back)
}

func (e watchEnv) Adapters(ctx context.Context) ([]string, error) {
	return mac.Reader{Runner: e.d.runnerFor(e.cmd)}.ReadAdapters(ctx)
}

func (e watchEnv) BootSession(ctx context.Context) (string, error) {
	return mac.Reader{Runner: e.d.runnerFor(e.cmd)}.ReadBootSession(ctx)
}

// Idle asks the Mac for the time since the last input.
func (e watchEnv) Idle(ctx context.Context) (time.Duration, error) {
	return mac.Reader{Runner: e.d.runnerFor(e.cmd)}.ReadIdle(ctx)
}

func (e watchEnv) ExternalScreen(ctx context.Context) (bool, error) {
	return mac.Reader{Runner: e.d.runnerFor(e.cmd)}.ReadExternalScreen(ctx)
}

func (e watchEnv) Gateways(ctx context.Context) ([]string, error) {
	gateways, err := mac.Reader{Runner: e.d.runnerFor(e.cmd)}.ReadGateways(ctx)

	return mac.GatewayMACs(gateways), err
}

// Switch applies the profile like `sam use --force`: an automatic switch
// can't wait for someone to keep a change made by hand.
func (e watchEnv) Switch(
	ctx context.Context, cfg config.Config, name string, back *state.SwitchBack,
) (mac.Settings, error) {
	w, err := e.d.loadWith(ctx, e.cmd, cfg)
	if err != nil {
		return mac.Settings{}, err
	}

	if !w.installed() {
		return mac.Settings{}, fmt.Errorf("switch to %s: not installed", name)
	}

	p, err := w.cfg.Profile(name)
	if err != nil {
		return mac.Settings{}, err
	}

	if _, err := e.d.switchTo(ctx, e.cmd, w, name, p, back); err != nil {
		return mac.Settings{}, err
	}

	return profile.Expect(w.base.Settings, p.Settings(), w.live.Supply.Source).Settings, nil
}

func (e watchEnv) Helper(ctx context.Context, args ...string) error {
	return e.d.runHelper(ctx, e.cmd, args...)
}

// Notify shows a notification through osascript, with the message as an
// argument rather than in the script, so nothing in it needs escaping.
func (e watchEnv) Notify(ctx context.Context, message string) error {
	_, err := e.d.runnerFor(e.cmd).Output(ctx, infra.Command{Name: "/usr/bin/osascript", Args: []string{
		"-e", "on run argv", "-e", `display notification (item 1 of argv) with title "sam"`, "-e", "end run", message,
	}})
	if err != nil {
		return fmt.Errorf("notify: %w", err)
	}

	return nil
}
