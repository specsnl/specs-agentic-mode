package cmd

import (
	"context"
	"fmt"
	"io"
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

// overSSH reports whether sam runs in an SSH session.
func (d deps) overSSH() bool { return d.env("SSH_CONNECTION") != "" }

func writeSteps(w io.Writer, steps [][]string) {
	for _, step := range steps {
		fmt.Fprintln(w, "  "+strings.Join(step, " "))
	}
}
