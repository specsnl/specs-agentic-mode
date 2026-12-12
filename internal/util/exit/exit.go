// Package exit holds the exit codes specs-agentic-mode returns, and the error
// that carries one out of a command.
//
// A command returns an error and nothing else; main turns it into the code with
// Of. Any error is Error. A command that has to exit with another code — a
// check that found something, a dry run with pending changes — returns an *Err.
// One with a nil Err reports an outcome rather than a failure: the command has
// already written what the user needs, and main prints nothing for it.
//
// The codes are a contract scripts branch on: add codes, never renumber one.
package exit

import (
	"errors"
	"strconv"
)

// Code is a process exit code.
type Code int

const (
	// OK means the command did what it was asked and has nothing to report.
	OK Code = 0

	// Error means the command failed.
	Error Code = 1

	// Interrupted means Ctrl-C (SIGINT) stopped the command, and Terminated
	// that SIGTERM did: 128 plus the signal's number, the code a shell reports
	// for a process the signal killed.
	Interrupted Code = 130
	Terminated  Code = 143
)

// String renders a code for a debug log or a test failure.
func (c Code) String() string { return strconv.Itoa(int(c)) }

// Err carries a code out of a command, because RunE returns an error and
// nothing else.
type Err struct {
	// Code is the code the process exits with.
	Code Code

	// Err is the failure, or nil when the code reports an outcome rather than
	// a failure.
	Err error
}

func (e *Err) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}

	return "exit code " + e.Code.String()
}

// Unwrap keeps the failure's sentinel visible to errors.Is and errors.As.
func (e *Err) Unwrap() error { return e.Err }

// Of returns the code the process exits with: OK for nil, the carried code for
// an *Err, and Error for anything else. A carrier built without a Code never
// reports success.
func Of(err error) Code {
	if err == nil {
		return OK
	}

	if carrier, ok := errors.AsType[*Err](err); ok && carrier.Code != OK {
		return carrier.Code
	}

	return Error
}
