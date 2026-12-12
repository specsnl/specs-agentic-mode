// Command specs-agentic-mode is the entry point of the specs-agentic-mode CLI.
//
// Switch a Mac between profiles: server, hybrid and laptop.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/specsnl/specs-agentic-mode/internal/cmd"
	"github.com/specsnl/specs-agentic-mode/internal/util/exit"
)

// main is the only place in specs-agentic-mode that calls os.Exit. It skips
// deferred cleanup, so called from inside a command it would leave writers
// unflushed. Commands return an error; it is printed once, in run, and turned
// into the exit code with exit.Of.
func main() {
	os.Exit(int(run(os.Stderr, cmd.ExecuteContext)))
}

// run calls execute with a context that the first Ctrl-C or SIGTERM cancels, so
// a running command can stop cleanly: everything it starts takes
// cmd.Context(). The user is told it is stopping, and a second signal gets the
// default handling, which kills a command that does not stop.
//
// After a signal the exit code is the signal's, and the error the command
// returns only goes to the debug log: it is the cancellation the user asked
// for.
func run(stderr io.Writer, execute func(context.Context) error) exit.Code {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)

	defer signal.Stop(signals)

	ctx, cancel := context.WithCancelCause(context.Background())
	watched := make(chan struct{})

	go func() {
		defer close(watched)

		select {
		case sig := <-signals:
			// Before the notice, so a second Ctrl-C after it always kills.
			signal.Stop(signals)
			notify(stderr, sig)
			cancel(stopped{sig})
		case <-ctx.Done():
		}
	}()

	err := execute(ctx)

	// Waiting for the watcher settles the race with a late signal: the cause is
	// either set by now or never will be.
	cancel(nil)
	<-watched

	if s, ok := errors.AsType[stopped](context.Cause(ctx)); ok {
		slog.Debug("stopped by a signal", "signal", s.sig, "err", err)

		return s.code()
	}

	report(stderr, err)

	return exit.Of(err)
}

// stopped is the cause of a context a signal cancelled. A command reads the
// signal through Signal on context.Cause(cmd.Context());
// infra.ExecRunner does, to tell Ctrl-C, which the terminal also sent to the
// programs it runs, from a signal only specs-agentic-mode received.
type stopped struct{ sig os.Signal }

func (s stopped) Error() string { return s.sig.String() + " signal received" }

func (s stopped) Signal() os.Signal { return s.sig }

func (s stopped) code() exit.Code {
	if s.sig == syscall.SIGTERM {
		return exit.Terminated
	}

	return exit.Interrupted
}

// notify tells the user specs-agentic-mode is stopping. After Ctrl-C it starts
// on a new line, past the ^C the terminal echoed.
func notify(w io.Writer, sig os.Signal) {
	if sig == os.Interrupt {
		fmt.Fprintln(w, "\nspecs-agentic-mode: interrupted, stopping (press Ctrl-C again to force)")

		return
	}

	fmt.Fprintln(w, "specs-agentic-mode: terminated, stopping")
}

// report prints err on stderr, which keeps stdout for the command's output. A
// carrier without a failure prints nothing: its code reports an outcome the
// command has already written.
func report(w io.Writer, err error) {
	if err == nil {
		return
	}

	if carrier, ok := errors.AsType[*exit.Err](err); ok && carrier.Err == nil {
		return
	}

	fmt.Fprintln(w, "specs-agentic-mode:", err)
}
