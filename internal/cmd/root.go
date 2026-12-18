// Package cmd is the specs-agentic-mode command tree.
//
// # No os.Exit here
//
// Commands return errors; main prints them and turns them into the exit code
// with exit.Of. os.Exit skips deferred cleanup, so calling it inside a command
// would leave writers unflushed. A code other than 1 travels on an *exit.Err.
package cmd

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/user"
	"time"

	"github.com/spf13/cobra"

	"github.com/specsnl/specs-agentic-mode/internal/helper"
	"github.com/specsnl/specs-agentic-mode/internal/infra"
	"github.com/specsnl/specs-agentic-mode/internal/xdg"
)

const (
	flagDebug   = "debug"
	flagVersion = "version"
)

// levelSilent is above every slog level, so a logger at it writes nothing:
// without --debug, slog is quiet, and what a user should read is written to
// the command's streams instead.
const levelSilent = slog.LevelError + 1

// ExecuteContext builds the command tree and runs it against the process's
// arguments and streams. Cancelling ctx cancels cmd.Context() in every command.
func ExecuteContext(ctx context.Context) error {
	return NewRootCmd().ExecuteContext(ctx)
}

// deps is what the commands reach outside the process. NewRootCmd passes the
// real ones; the tests pass fakes. Add a field here, not a global, for the next
// thing a test has to replace: the environment, a clock, an HTTP client.
type deps struct {
	// runner runs other programs; nil runs them as processes on the command's
	// streams.
	runner infra.Runner

	// getenv reads the environment; nil is os.Getenv.
	getenv xdg.Getenv

	// now is the clock; nil is time.Now.
	now func() time.Time

	// helperPath is where the root helper is installed; empty is helper.Path.
	helperPath string

	// user is the user running sam, and their uid; nil is the process's.
	user func() (string, int, error)

	// executable is the path of the running binary; nil is os.Executable.
	executable func() (string, error)

	// stream runs a program that reports events line by line; nil is
	// infra.ExecRunner.Stream.
	stream func(ctx context.Context, c infra.Command, line func(string)) error
}

func (d deps) clock() time.Time {
	if d.now != nil {
		return d.now()
	}

	return time.Now()
}

func (d deps) currentUser() (string, int, error) {
	if d.user != nil {
		return d.user()
	}

	u, err := user.Current()
	if err != nil {
		return "", 0, fmt.Errorf("look up the current user: %w", err)
	}

	return u.Username, os.Getuid(), nil
}

func (d deps) exe() (string, error) {
	if d.executable != nil {
		return d.executable()
	}

	path, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("find the running binary: %w", err)
	}

	return path, nil
}

func (d deps) env(key string) string {
	if d.getenv != nil {
		return d.getenv(key)
	}

	return os.Getenv(key)
}

func (d deps) helper() string {
	if d.helperPath != "" {
		return d.helperPath
	}

	return helper.Path
}

// runnerFor is the Runner a command runs its programs through.
func (d deps) runnerFor(cmd *cobra.Command) infra.Runner {
	if d.runner != nil {
		return d.runner
	}

	return infra.ExecRunner{Stdin: cmd.InOrStdin(), Stdout: cmd.OutOrStdout(), Stderr: cmd.ErrOrStderr()}
}

// NewRootCmd builds the specs-agentic-mode root command, with every subcommand
// attached.
//
// Exported because a test drives the tree the way main does — build it, point
// cmd.SetOut/SetErr at buffers, execute — and that is the only way to assert
// what reaches each stream.
func NewRootCmd() *cobra.Command {
	return newRootCmd(deps{})
}

// newRootCmd builds the tree on d. Hand d to every command that reaches outside
// the process, e.g. newSyncCmd(d), and run programs through d.runnerFor(cmd).
func newRootCmd(d deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "specs-agentic-mode",
		Short: "Switch a Mac between profiles: server, hybrid and laptop",

		// Without SilenceUsage every runtime failure appends the full usage block
		// after the message. Usage helps with a bad flag, not with a failed run.
		SilenceUsage: true,

		// Without SilenceErrors Cobra prints its own "Error: ..." line in addition
		// to main's. main owns the single print.
		SilenceErrors: true,

		// Persistent flags are parsed by now. A subcommand with a
		// PersistentPreRunE of its own replaces this one; call setupLogger there
		// too.
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			debug, _ := cmd.Flags().GetBool(flagDebug)

			setupLogger(cmd.ErrOrStderr(), debug)

			slog.Debug("running", "command", cmd.CommandPath(), "version", Version)

			if checks(cmd) {
				d.warnDifferences(cmd)
			}

			return nil
		},

		// The root has a RunE only so that --version has somewhere to be handled.
		// Without the flag it prints the help. Args stays nil so Cobra's legacy
		// validator keeps rejecting an unknown subcommand rather than silently
		// showing help for it.
		RunE: func(cmd *cobra.Command, _ []string) error {
			if version, _ := cmd.Flags().GetBool(flagVersion); version {
				writeVersion(cmd.OutOrStdout(), true)

				return nil
			}

			return cmd.Help()
		},
	}

	// Local, not persistent: --version answers for the binary, not for a
	// subcommand.
	//
	// Reimplemented rather than enabled with cmd.Version, because Cobra's
	// built-in flag renders through its own template. Going through writeVersion
	// is what keeps --version and `version --dont-prettify` byte-identical.
	cmd.Flags().Bool(flagVersion, false, "Print the version and exit (same as: version --dont-prettify)")

	cmd.PersistentFlags().Bool(flagDebug, false, "Write debug diagnostics to stderr")

	// Our own completion command registers the aliases too.
	cmd.CompletionOptions.DisableDefaultCmd = true

	cmd.AddCommand(
		newBaseCmd(d),
		newCompletionCmd(),
		newConfigCmd(d),
		newInstallCmd(d),
		newProfilesCmd(d),
		newStatusCmd(d),
		newUninstallCmd(d),
		newUseCmd(d),
		newVersionCmd(),
		newWatchCmd(d),
	)

	return cmd
}

// setupLogger installs the default slog logger on stderr, never stdout, so a
// debug line can't end up in the output a script reads. It writes at debug
// level with --debug, and nothing without.
func setupLogger(stderr io.Writer, debug bool) {
	level := levelSilent
	if debug {
		level = slog.LevelDebug
	}

	slog.SetDefault(slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: level})))
}
