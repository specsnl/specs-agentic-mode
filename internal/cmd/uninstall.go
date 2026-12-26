package cmd

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/spf13/cobra"

	"github.com/specsnl/specs-agentic-mode/internal/claude"
	"github.com/specsnl/specs-agentic-mode/internal/helper"
	"github.com/specsnl/specs-agentic-mode/internal/infra"
	"github.com/specsnl/specs-agentic-mode/internal/launchd"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/xdg"
)

const flagForce = "force"

// ErrWouldCutOff is a change that would cut off the SSH session running sam.
var ErrWouldCutOff = errors.New("this would cut off the SSH session running it")

func newUninstallCmd(d deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "uninstall",
		Short: "Restore the base and remove everything install added",
		Long: `Restore the base, the Mac's own settings, through the helper, cancel the
wake-ups sam scheduled, and remove the helper, the sudoers rule, the watcher's
launchd agent and the state. The Claude Code plugins a profile turned off or on
go back to what they were, unless you changed them since. sudo may ask for your
password.

Restoring uses the base, never pmset restoredefaults, which would set the
factory settings. Over SSH it refuses when the base has SSH off, unless --force.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			force, _ := cmd.Flags().GetBool(flagForce)
			out := cmd.OutOrStdout()

			w, err := d.load(cmd.Context(), cmd)
			if err != nil {
				return err
			}

			installed, err := helper.InstalledVersion(d.helper())
			if err != nil {
				return err
			}

			// First, so a settings file it can't edit stops it before anything
			// else changed, and the values to put back aren't lost.
			if err := restorePlugins(out, w); err != nil {
				return err
			}

			if w.base == nil {
				fmt.Fprintln(out, "No base saved: nothing to restore.")
			} else {
				if d.overSSH() && w.live.Settings.SSH && !w.base.Settings.SSH && !force {
					return fmt.Errorf("%w: the base has SSH off; run it at the Mac, or pass --force", ErrWouldCutOff)
				}

				if installed == 0 {
					return errors.New("the helper is missing, so the base can't be restored: " +
						"run `sam install` to put it back, then `sam uninstall`")
				}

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

			if err := d.removeAgent(cmd); err != nil {
				return err
			}

			fmt.Fprintln(out, "Removing the root helper and its sudoers rule; sudo may ask for your password.")

			if err := d.runAsRoot(cmd.Context(), cmd, helper.UninstallScript); err != nil {
				return err
			}

			if err := w.store.Remove(); err != nil {
				return err
			}

			fmt.Fprintf(out, "Removed the helper, the sudoers rule, the launchd agent and %s.\n", w.store.Dir)

			return nil
		},
	}

	cmd.Flags().Bool(flagForce, false, "Restore the base over SSH even when it turns SSH off")

	return cmd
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

// removeAgent stops the watcher and removes its plist.
func (d deps) removeAgent(cmd *cobra.Command) error {
	home, err := xdg.Home(d.env)
	if err != nil {
		return err
	}

	_, uid, err := d.currentUser()
	if err != nil {
		return err
	}

	// It isn't loaded until the next login after install; that's no error.
	_, _ = d.runnerFor(cmd).Output(cmd.Context(), infra.Command{
		Name: mac.Launchctl, Args: []string{"bootout", launchd.Target(uid)}, Stderr: io.Discard,
	})

	if err := os.Remove(launchd.PlistPath(home)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove the launchd agent: %w", err)
	}

	return nil
}
