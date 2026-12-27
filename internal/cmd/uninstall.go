package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/specsnl/specs-agentic-mode/internal/claude"
	"github.com/specsnl/specs-agentic-mode/internal/helper"
	"github.com/specsnl/specs-agentic-mode/internal/infra"
	"github.com/specsnl/specs-agentic-mode/internal/launchd"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/profile"
	"github.com/specsnl/specs-agentic-mode/internal/state"
	"github.com/specsnl/specs-agentic-mode/internal/xdg"
)

const flagForce = "force"

const (
	// watcherTimeout bounds the wait for the watcher to stop, and for it to
	// start again.
	watcherTimeout = 30 * time.Second

	watcherPoll = 100 * time.Millisecond
)

// ErrWouldCutOff is a change that would cut off somebody who runs sam over SSH.
var ErrWouldCutOff = errors.New("this would cut off an SSH session")

func newUninstallCmd(d deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "uninstall",
		Short: "Restore the base and remove everything install added",
		Long: `Restore the base, the Mac's own settings, through the helper, cancel the
wake-ups sam scheduled, and remove the helper, the sudoers rule, the watcher's
launchd agent, its log directory ~/Library/Logs/specs-agentic-mode and the
state. The Claude Code plugins a profile turned off or on go back to what they
were, unless you changed them since. sudo may ask for your password.

Restoring uses the base, never pmset restoredefaults, which would set the
factory settings. Over SSH it refuses when the base has SSH off, unless --force.
In a Herdr terminal it does so while anybody is connected to this Mac over SSH.

The watcher stops first. When something fails after that, it starts again, and
you can run uninstall again.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			force, _ := cmd.Flags().GetBool(flagForce)

			unlock, err := d.lockState(cmd.Context())

			switch {
			case err == nil:
				defer unlock()
			case !errors.Is(err, state.ErrNotInstalled):
				return err
			}

			w, err := d.load(cmd.Context(), cmd)
			if err != nil {
				return err
			}

			installed, err := helper.InstalledVersion(d.helper())
			if err != nil {
				return err
			}

			if err := d.refuseUninstall(cmd, w, installed, force); err != nil {
				return err
			}

			loaded, err := d.watcherLoaded(cmd)
			if err != nil {
				return err
			}

			if loaded {
				err = d.stopWatcher(cmd)
			}

			if err == nil {
				err = d.uninstall(cmd, installed)
			}

			if err != nil && loaded {
				d.restartWatcher(cmd)
			}

			return err
		},
	}

	cmd.Flags().Bool(flagForce, false, "Restore the base over SSH even when it turns SSH off")

	return cmd
}

// refuseUninstall refuses an uninstall that can't finish, or that would cut off
// the SSH session, before it changes anything.
func (d deps) refuseUninstall(cmd *cobra.Command, w *world, installed int, force bool) error {
	if w.base != nil {
		if w.live.Settings.SSH && !w.base.Settings.SSH && !force {
			if err := d.refuseCutOff(cmd.Context(), cmd, "the base has SSH off"); err != nil {
				return err
			}
		}

		// With the base live already, an uninstall that failed after it removed
		// the helper can be run again.
		if installed == 0 && len(profile.Steps(w.live.Settings, w.base.Settings)) > 0 {
			return errors.New("the helper is missing, so the base can't be restored: " +
				"run `sam install` to put it back, then `sam uninstall`")
		}
	}

	if len(w.claudeRec.Applied) > 0 && w.claudeErr != nil {
		return fmt.Errorf("put back the Claude Code plugins: %w", w.claudeErr)
	}

	return nil
}

// uninstall restores the base and removes what install added, with the watcher
// stopped. The launchd agent's plist goes last: starting the watcher again
// after a failure needs it.
func (d deps) uninstall(cmd *cobra.Command, installed int) error {
	out := cmd.OutOrStdout()

	home, err := xdg.Home(d.env)
	if err != nil {
		return err
	}

	// Read again: a watcher from before 0.2 takes no lock, and can have switched
	// until it stopped.
	w, err := d.load(cmd.Context(), cmd)
	if err != nil {
		return err
	}

	// First, so a settings file it can't write stops it before anything else
	// changed, and the values to put back aren't lost.
	if err := restorePlugins(out, w); err != nil {
		return err
	}

	if w.base == nil {
		fmt.Fprintln(out, "No base saved: nothing to restore.")
	} else {
		steps, err := d.apply(cmd.Context(), cmd, w.live.Settings, w.base.Settings)
		if err != nil {
			return err
		}

		writeRestored(out, steps)
	}

	if installed > 0 {
		if err := d.runHelper(cmd.Context(), cmd, "wake-cancel"); err != nil {
			return err
		}
	}

	fmt.Fprintln(out, "Removing the root helper and its sudoers rule; sudo may ask for your password.")

	if err := d.runAsRoot(cmd.Context(), cmd, helper.UninstallScript); err != nil {
		return err
	}

	if err := w.store.Remove(); err != nil {
		return err
	}

	logs := launchd.LogDir(home)
	if err := os.RemoveAll(logs); err != nil {
		return fmt.Errorf("remove the watcher's log: %w", err)
	}

	if err := os.Remove(launchd.PlistPath(home)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove the launchd agent: %w", err)
	}

	fmt.Fprintf(out, "Removed the helper, the sudoers rule, the launchd agent, %s and %s.\n", w.store.Dir, logs)

	d.warnWatchersLeft(cmd, w.store)

	return nil
}

// restorePlugins puts back the Claude Code plugin entries sam set.
func restorePlugins(out io.Writer, w *world) error {
	if len(w.claudeRec.Applied) == 0 {
		return nil
	}

	changes, err := claude.Switch(w.claudeSettings, w.store, nil)
	if len(changes) > 0 {
		fmt.Fprintln(out, "Put back the Claude Code plugins:", changes)
	}

	if err != nil {
		return fmt.Errorf("put back the Claude Code plugins: %w", err)
	}

	return nil
}

func writeRestored(out io.Writer, steps [][]string) {
	if len(steps) == 0 {
		fmt.Fprintln(out, "The live settings are the base already.")

		return
	}

	fmt.Fprintln(out, "Restored the base:")
	writeSteps(out, steps)
}

// watcherLoaded reports whether launchd has the watcher's agent loaded, which it
// still has while the watcher is stopping.
func (d deps) watcherLoaded(cmd *cobra.Command) (bool, error) {
	_, uid, err := d.currentUser()
	if err != nil {
		return false, err
	}

	_, err = d.runnerFor(cmd).Output(cmd.Context(), infra.Command{
		Name: mac.Launchctl, Args: []string{"print", launchd.Target(uid)}, Stderr: io.Discard,
	})
	if _, exited := infra.ExitCode(err); exited {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("look up the watcher: %w", err)
	}

	return true, nil
}

// stopWatcher stops the watcher and waits until it's gone: launchctl bootout
// can return while the watcher is still finishing a check.
func (d deps) stopWatcher(cmd *cobra.Command) error {
	_, uid, err := d.currentUser()
	if err != nil {
		return err
	}

	// The exit code doesn't say whether the watcher stops, so the wait decides.
	_, _ = d.runnerFor(cmd).Output(cmd.Context(), infra.Command{
		Name: mac.Launchctl, Args: []string{"bootout", launchd.Target(uid)}, Stderr: io.Discard,
	})

	timeout := time.After(watcherTimeout)

	for {
		loaded, err := d.watcherLoaded(cmd)
		if err != nil || !loaded {
			return err
		}

		select {
		case <-cmd.Context().Done():
			return fmt.Errorf("stop the watcher: %w", cmd.Context().Err())
		case <-timeout:
			return fmt.Errorf("stop the watcher: it still runs after %s", watcherTimeout)
		case <-time.After(watcherPoll):
		}
	}
}

// restartWatcher starts the watcher again after an uninstall that failed. It has
// a context of its own, since Ctrl-C cancelled the command's, and warns when it
// fails: the uninstall's error is the one to return.
func (d deps) restartWatcher(cmd *cobra.Command) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(cmd.Context()), watcherTimeout)
	defer cancel()

	cmd.SetContext(ctx)

	home, err := xdg.Home(d.env)
	if err == nil {
		err = d.loadAgent(cmd, launchd.PlistPath(home))
	}

	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: the watcher is stopped, and starting it again failed: %v; `sam install` starts it\n", err)
	}
}
