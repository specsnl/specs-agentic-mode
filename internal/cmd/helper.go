package cmd

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"github.com/spf13/cobra"

	"github.com/specsnl/specs-agentic-mode/internal/infra"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/profile"
)

// sudo is sudo, by absolute path like the other programs.
const sudo = "/usr/bin/sudo"

// runHelper runs the root helper with args, through the sudoers rule: sudo -n
// never asks for a password, so it works from Herdr and from launchd.
func (d deps) runHelper(ctx context.Context, cmd *cobra.Command, args ...string) error {
	_, err := d.runnerFor(cmd).Output(ctx, infra.Command{Name: sudo, Args: append([]string{"-n", d.helper()}, args...)})
	if err != nil {
		return fmt.Errorf("helper %s: %w (is sam installed? `sam install` installs the helper)", strings.Join(args, " "), err)
	}

	return nil
}

// apply takes the Mac's settings from live to want through the helper, and
// returns the steps it took.
func (d deps) apply(ctx context.Context, cmd *cobra.Command, live, want mac.Settings) ([][]string, error) {
	steps := profile.Steps(live, want)

	for _, step := range steps {
		if err := d.runHelper(ctx, cmd, step...); err != nil {
			return nil, err
		}
	}

	return steps, nil
}

// runAsRoot runs a shell script as root through sudo, which may ask for the
// password on the terminal.
func (d deps) runAsRoot(ctx context.Context, cmd *cobra.Command, script string, args ...string) error {
	c := infra.Command{Name: sudo, Args: append([]string{"/bin/sh", "-c", script, "specs-agentic-mode"}, args...)}

	if err := d.runnerFor(cmd).Run(ctx, c); err != nil {
		return fmt.Errorf("sudo: %w", err)
	}

	return nil
}

// refuseCutOff refuses a change that, for the reason in why, would cut off
// somebody who runs sam from another machine. SSH_CONNECTION tells that, but not
// in a Herdr terminal, which belongs to the Herdr core on this Mac. There, any
// SSH connection to this Mac counts: sam can't tell whose it is.
func (d deps) refuseCutOff(ctx context.Context, cmd *cobra.Command, why string) error {
	if d.env("SSH_CONNECTION") != "" {
		return fmt.Errorf("%w: %s; run it at the Mac, or pass --force", ErrWouldCutOff, why)
	}

	if d.env("HC_TERMINAL_ID") == "" {
		return nil
	}

	connected, err := mac.Reader{Runner: d.runnerFor(cmd)}.ReadSSHConnected(ctx)
	if err != nil {
		slog.Debug("the SSH connections can't be read, so sam goes on", "err", err)

		return nil
	}

	if !connected {
		return nil
	}

	return fmt.Errorf("%w: %s, and this Herdr terminal may be used over the SSH connection there is to this Mac; at the Mac, pass --force",
		ErrWouldCutOff, why)
}

func writeSteps(w io.Writer, steps [][]string) {
	for _, step := range steps {
		fmt.Fprintln(w, "  "+strings.Join(step, " "))
	}
}
