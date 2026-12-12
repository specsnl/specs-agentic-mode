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
	"io"
	"log/slog"

	"github.com/spf13/cobra"

	"github.com/specsnl/specs-agentic-mode/internal/infra"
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

	cmd.AddCommand(
		newVersionCmd(),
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
