// Package infra runs the programs specs-agentic-mode drives. Every call goes
// through a Runner, so the tests replace them all with infratest.Runner.
package infra

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// DefaultGrace is the Grace of an ExecRunner that sets none.
const DefaultGrace = 10 * time.Second

// Command is a program to run, in Dir; an empty Dir is the working directory.
type Command struct {
	Dir  string
	Name string
	Args []string

	// Stderr, when set, takes the program's stderr instead of the runner's: for
	// a program whose stderr is an answer or noise, not something to show.
	Stderr io.Writer

	// Stdin, when set, is what Output feeds the program: for one that reads
	// its commands, like scutil.
	Stdin io.Reader
}

func (c Command) String() string {
	return strings.Join(append([]string{c.Name}, c.Args...), " ")
}

// Runner runs commands. Output captures stdout and passes stderr through; Run
// attaches the command to the terminal, for a program that asks something.
type Runner interface {
	Output(ctx context.Context, c Command) ([]byte, error)
	Run(ctx context.Context, c Command) error
}

// ExecRunner runs commands as processes, with the given streams.
//
// A cancelled context stops the program gently. After Ctrl-C it sends nothing,
// because the terminal sent SIGINT to the program as well, and a second signal
// makes tools like terraform or docker compose skip their cleanup. After any
// other cancellation it sends SIGTERM. A program still running Grace later is
// killed.
//
// Grace also bounds the wait for a grandchild that keeps a pipe open after the
// program exits, a daemon it started for instance: the pipes are closed, and the
// call returns exec.ErrWaitDelay.
type ExecRunner struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer

	// Grace is how long a cancelled program gets to exit; zero is DefaultGrace.
	Grace time.Duration
}

// Output runs c with c.Stdin, or none, and returns its stdout.
func (r ExecRunner) Output(ctx context.Context, c Command) ([]byte, error) {
	cmd := r.command(ctx, c)
	cmd.Stdin = c.Stdin
	cmd.Stderr = r.stderr(c)

	out, err := cmd.Output()
	if err != nil {
		return out, runError(c, err)
	}

	return out, nil
}

// Run runs c on the given streams.
func (r ExecRunner) Run(ctx context.Context, c Command) error {
	cmd := r.command(ctx, c)
	cmd.Stdin = r.Stdin
	cmd.Stdout = r.Stdout
	cmd.Stderr = r.stderr(c)

	if err := cmd.Run(); err != nil {
		return runError(c, err)
	}

	return nil
}

func (r ExecRunner) stderr(c Command) io.Writer {
	if c.Stderr != nil {
		return c.Stderr
	}

	return r.Stderr
}

func (r ExecRunner) command(ctx context.Context, c Command) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.Name, c.Args...)
	cmd.Dir = c.Dir
	cmd.WaitDelay = cmp.Or(r.Grace, DefaultGrace)
	cmd.Cancel = func() error {
		if interrupted(ctx) {
			return nil
		}

		return cmd.Process.Signal(syscall.SIGTERM)
	}

	return cmd
}

// signalled is the cause main cancels the context with when a signal arrives.
type signalled interface {
	error
	Signal() os.Signal
}

// interrupted reports whether Ctrl-C cancelled ctx.
func interrupted(ctx context.Context) bool {
	s, ok := errors.AsType[signalled](context.Cause(ctx))

	return ok && s.Signal() == os.Interrupt
}

// ExitCode returns the exit code of a program that ran and exited with one;
// false for any other error, a program that isn't installed for instance.
func ExitCode(err error) (int, bool) {
	coded, ok := errors.AsType[interface {
		error
		ExitCode() int
	}](err)
	if !ok || coded.ExitCode() < 0 {
		return 0, false
	}

	return coded.ExitCode(), true
}

func runError(c Command, err error) error {
	if errors.Is(err, exec.ErrNotFound) {
		return fmt.Errorf("%s is not installed or not on PATH: %w", c.Name, err)
	}

	return fmt.Errorf("%s: %w", c.Name, err)
}

// Stream runs c and calls line with every line it prints, until it exits or
// ctx is cancelled: for a program that reports events, like pmset -g pslog.
func (r ExecRunner) Stream(ctx context.Context, c Command, line func(string)) error {
	cmd := r.command(ctx, c)
	cmd.Stderr = r.stderr(c)

	out, err := cmd.StdoutPipe()
	if err != nil {
		return runError(c, err)
	}

	if err := cmd.Start(); err != nil {
		return runError(c, err)
	}

	scanner := bufio.NewScanner(out)
	for scanner.Scan() {
		line(scanner.Text())
	}

	if err := cmd.Wait(); err != nil {
		return runError(c, err)
	}

	return nil
}
