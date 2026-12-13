// Package infratest is a fake infra.Runner for tests: it records every command
// and answers it with a handler, so no test runs a real program.
package infratest

import (
	"context"
	"slices"
	"strconv"
	"sync"

	"github.com/specsnl/specs-agentic-mode/internal/infra"
)

// Call is a recorded command. Interactive is set for Run, unset for Output.
type Call struct {
	Command     infra.Command
	Interactive bool
}

// Runner is a fake infra.Runner.
type Runner struct {
	// Handle answers a call; nil answers every call with no output and no error.
	Handle func(c Call) ([]byte, error)

	mu    sync.Mutex
	calls []Call
}

// Output records c and returns what Handle answers.
func (r *Runner) Output(_ context.Context, c infra.Command) ([]byte, error) {
	return r.call(Call{Command: c})
}

// Run records c and returns Handle's error.
func (r *Runner) Run(_ context.Context, c infra.Command) error {
	_, err := r.call(Call{Command: c, Interactive: true})

	return err
}

// Calls returns the recorded calls, in order.
func (r *Runner) Calls() []Call {
	r.mu.Lock()
	defer r.mu.Unlock()

	return slices.Clone(r.calls)
}

// ExitError is a program that exited with Code, as a Handle returns it.
type ExitError struct{ Code int }

func (e ExitError) Error() string { return "exit status " + strconv.Itoa(e.Code) }

// ExitCode makes infra.ExitCode see the code.
func (e ExitError) ExitCode() int { return e.Code }

func (r *Runner) call(c Call) ([]byte, error) {
	r.mu.Lock()
	r.calls = append(r.calls, c)
	r.mu.Unlock()

	if r.Handle == nil {
		return nil, nil
	}

	return r.Handle(c)
}
