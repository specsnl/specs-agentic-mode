package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/specsnl/specs-agentic-mode/internal/helper"
	"github.com/specsnl/specs-agentic-mode/internal/infra"
	"github.com/specsnl/specs-agentic-mode/internal/launchd"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/state"
	"github.com/specsnl/specs-agentic-mode/internal/xdg"
)

// ErrLooksLikeServer is live settings that can't be the Mac's own: idle sleep
// and lid-closed sleep are both off.
var ErrLooksLikeServer = errors.New("the live settings look like a server profile, not this Mac's own")

// bootstrapTimeout is how long starting the watcher keeps trying while launchd
// still stops the old one, which it kills after 5 seconds; bootstrapRetry is
// the wait between tries.
const (
	bootstrapTimeout = 10 * time.Second
	bootstrapRetry   = 250 * time.Millisecond
)

func newInstallCmd(d deps) *cobra.Command {
	return &cobra.Command{
		Use:   "install",
		Short: "Save the base, and install the root helper, its sudoers rule and the watcher",
		Long: `Run once per Mac, as your own user. sudo asks for your password once.

- Saves the base: this Mac's own power settings and whether SSH is on, which
  every profile builds on. An existing base is never overwritten; ` + "`sam base save`" + `
  changes it. It refuses when the live settings already look like a server
  (idle sleep and lid-closed sleep both off).
- Installs the root helper in ` + helper.Path + ` and the sudoers
  rule ` + helper.SudoersPath + `, which lets you run the
  helper, and nothing else, without a password.
- Writes and starts the watcher's launchd agent, which runs ` + "`sam watch`" + `.
  It gets the XDG_CONFIG_HOME, XDG_STATE_HOME and CLAUDE_CONFIG_DIR of the
  shell you run this in.

Run it again to update the helper after an upgrade, or after changing one of
those variables.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			name, uid, err := d.currentUser()
			if err != nil {
				return err
			}

			if uid == 0 {
				return errors.New("run `sam install` as your own user, not as root: it asks for your password through sudo")
			}

			w, err := d.load(cmd.Context(), cmd)
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()

			if err := d.saveBase(cmd, w); err != nil {
				return err
			}

			if err := d.installHelper(cmd, name); err != nil {
				return err
			}

			fmt.Fprintf(out, "Installed the root helper %s (version %d) and the sudoers rule %s.\n",
				helper.Path, helper.Version, helper.SudoersPath)

			plist, err := d.writeAgent()
			if err != nil {
				return err
			}

			if err := d.loadAgent(cmd, plist); err != nil {
				return err
			}

			fmt.Fprintf(out, "Started the watcher's launchd agent %s.\n", plist)

			if w.active == nil {
				if err := d.useFallback(cmd, w); err != nil {
					return err
				}
			}

			fmt.Fprintln(out, "Done. `sam status` shows the settings; `sam use <profile>` switches.")

			return nil
		},
	}
}

// useFallback makes fallback_profile the active profile: applied over the base
// just saved, which for the default laptop changes nothing.
func (d deps) useFallback(cmd *cobra.Command, w *world) error {
	name := w.cfg.FallbackProfile

	p, err := w.cfg.Profile(name)
	if err != nil {
		return err
	}

	base, err := w.store.LoadBase()
	if err != nil {
		return err
	}

	w.base = &base

	steps, err := d.switchTo(cmd, w, name, p, nil)
	if err != nil {
		return err
	}

	fmt.Fprintf(cmd.OutOrStdout(), "The active profile is %s.\n", name)
	writeSteps(cmd.OutOrStdout(), steps)

	return nil
}

// saveBase saves the live settings as the base, unless there is one.
func (d deps) saveBase(cmd *cobra.Command, w *world) error {
	out := cmd.OutOrStdout()

	if w.base != nil {
		fmt.Fprintf(out, "Kept the base saved on %s; `sam base save` changes it.\n", w.base.SavedAt.Format("2006-01-02"))

		return nil
	}

	if looksLikeServer(w.live.Settings) {
		return fmt.Errorf("%w: set idle sleep and lid-closed sleep back to how you use the Mac, for instance with "+
			"`sudo pmset -a disablesleep 0` and in System Settings → Energy, then run `sam install` again: "+
			"the base must be the Mac's own settings, since every profile builds on them", ErrLooksLikeServer)
	}

	if err := w.store.SaveBase(state.Base{Settings: w.live.Settings, SavedAt: d.clock()}); err != nil {
		return err
	}

	fmt.Fprintf(out, "Saved the base, this Mac's own settings, in %s.\n", w.store.Path(state.BaseFile))

	return nil
}

// looksLikeServer reports idle sleep off on a power source, and lid-closed
// sleep off.
func looksLikeServer(s mac.Settings) bool {
	if !s.DisableSleep {
		return false
	}

	for _, values := range s.Power {
		if sleep, ok := values["sleep"]; ok && sleep == 0 {
			return true
		}
	}

	return false
}

// installHelper writes the helper and the sudoers rule to temporary files and
// moves them into place as root.
func (d deps) installHelper(cmd *cobra.Command, user string) error {
	rule, err := helper.Sudoers(user)
	if err != nil {
		return err
	}

	tmp, err := os.MkdirTemp("", "specs-agentic-mode-install-")
	if err != nil {
		return fmt.Errorf("install the helper: %w", err)
	}

	defer os.RemoveAll(tmp) //nolint:errcheck // a temporary directory

	script, sudoers := filepath.Join(tmp, "helper"), filepath.Join(tmp, "sudoers")

	if err := os.WriteFile(script, helper.Script, 0o644); err != nil { //nolint:gosec // root installs it 0755
		return fmt.Errorf("install the helper: %w", err)
	}

	if err := os.WriteFile(sudoers, rule, 0o644); err != nil { //nolint:gosec // root installs it 0440
		return fmt.Errorf("install the helper: %w", err)
	}

	fmt.Fprintln(cmd.OutOrStdout(), "Installing the root helper and its sudoers rule; sudo may ask for your password.")

	return d.runAsRoot(cmd.Context(), cmd, helper.InstallScript, script, sudoers)
}

// loadAgent (re)starts the watcher: out with the old one, in with the new one.
func (d deps) loadAgent(cmd *cobra.Command, plist string) error {
	_, uid, err := d.currentUser()
	if err != nil {
		return err
	}

	runner := d.runnerFor(cmd)

	// Not loaded on a first install; that's no error.
	_, _ = runner.Output(cmd.Context(), infra.Command{
		Name: mac.Launchctl, Args: []string{"bootout", launchd.Target(uid)}, Stderr: io.Discard,
	})

	return bootstrap(cmd, runner, launchd.Domain(uid), plist)
}

// bootstrap loads the agent, and retries for up to bootstrapTimeout: bootout
// returns before the old watcher has exited, and until then launchctl fails
// with "5: Input/output error".
func bootstrap(cmd *cobra.Command, runner infra.Runner, domain, plist string) error {
	ctx := cmd.Context()

	for deadline := time.Now().Add(bootstrapTimeout); ; {
		var stderr bytes.Buffer

		_, err := runner.Output(ctx, infra.Command{
			Name: mac.Launchctl, Args: []string{"bootstrap", domain, plist}, Stderr: &stderr,
		})
		if err == nil {
			return nil
		}

		// Without an exit code launchctl didn't run or was stopped.
		if _, ran := infra.ExitCode(err); !ran || !time.Now().Before(deadline) {
			_, _ = stderr.WriteTo(cmd.ErrOrStderr())

			return fmt.Errorf("start the watcher: %w", err)
		}

		slog.Debug("launchctl bootstrap failed, trying again", "err", err)

		select {
		case <-ctx.Done():
			return fmt.Errorf("start the watcher: %w", context.Cause(ctx))
		case <-time.After(bootstrapRetry):
		}
	}
}

// agentVariables are the environment variables that say where sam's and Claude
// Code's files are.
var agentVariables = []string{"CLAUDE_CONFIG_DIR", "XDG_CONFIG_HOME", "XDG_STATE_HOME"}

// agentEnv is the directories the watcher takes over from this shell. A value
// that isn't absolute is left out: sam ignores it here too.
func (d deps) agentEnv() map[string]string {
	env := map[string]string{}

	for _, key := range agentVariables {
		if value := d.env(key); filepath.IsAbs(value) {
			env[key] = value
		}
	}

	return env
}

// writeAgent writes the watcher's launchd agent, and returns its path.
func (d deps) writeAgent() (string, error) {
	home, err := xdg.Home(d.env)
	if err != nil {
		return "", err
	}

	exe, err := d.exe()
	if err != nil {
		return "", err
	}

	plist, log := launchd.PlistPath(home), launchd.LogPath(home)

	for _, dir := range []string{filepath.Dir(plist), filepath.Dir(log)} {
		if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // launchd reads it
			return "", fmt.Errorf("write the launchd agent: %w", err)
		}
	}

	agent := launchd.Plist(launchd.Executable(exe), log, d.agentEnv())
	if err := os.WriteFile(plist, agent, 0o644); err != nil { //nolint:gosec // launchd reads it
		return "", fmt.Errorf("write the launchd agent: %w", err)
	}

	return plist, nil
}
