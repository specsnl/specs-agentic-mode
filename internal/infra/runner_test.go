package infra_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/specsnl/specs-agentic-mode/internal/infra"
)

func TestExecRunner_Output(t *testing.T) {
	var stderr bytes.Buffer

	r := infra.ExecRunner{Stderr: &stderr}

	out, err := r.Output(t.Context(), infra.Command{Name: "sh", Args: []string{"-c", "pwd; echo err >&2"}, Dir: "/"})
	if err != nil {
		t.Fatalf("Output: %v", err)
	}

	if string(out) != "/\n" || stderr.String() != "err\n" {
		t.Errorf("stdout %q, stderr %q; want the output captured in Dir and stderr passed through", out, stderr.String())
	}
}

// Output feeds Stdin to a program that reads its commands, and nothing else.
func TestExecRunner_OutputStdin(t *testing.T) {
	r := infra.ExecRunner{Stdin: strings.NewReader("the terminal's\n")}

	out, err := r.Output(t.Context(), infra.Command{Name: "cat", Stdin: strings.NewReader("show this\n")})
	if err != nil || string(out) != "show this\n" {
		t.Errorf("Output = %q, %v; want the command's stdin", out, err)
	}

	if out, err := r.Output(t.Context(), infra.Command{Name: "cat"}); err != nil || len(out) != 0 {
		t.Errorf("Output without Stdin = %q, %v; want nothing", out, err)
	}
}

func TestExecRunner_OutputFails(t *testing.T) {
	_, err := infra.ExecRunner{}.Output(t.Context(), infra.Command{Name: "sh", Args: []string{"-c", "exit 3"}})

	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 3 {
		t.Errorf("Output of a failing command: %v, want exit status 3", err)
	}
}

func TestExecRunner_Run(t *testing.T) {
	var stdout, stderr bytes.Buffer

	r := infra.ExecRunner{Stdin: strings.NewReader("yes\n"), Stdout: &stdout, Stderr: &stderr}
	if err := r.Run(t.Context(), infra.Command{Name: "sh", Args: []string{"-c", "read a; echo got $a; echo e >&2"}}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if stdout.String() != "got yes\n" || stderr.String() != "e\n" {
		t.Errorf("stdout %q, stderr %q", stdout.String(), stderr.String())
	}
}

func TestExecRunner_NotInstalled(t *testing.T) {
	for name, run := range map[string]func(infra.Command) error{
		"Output": func(c infra.Command) error {
			_, err := infra.ExecRunner{}.Output(t.Context(), c)

			return err
		},
		"Run": func(c infra.Command) error { return infra.ExecRunner{}.Run(t.Context(), c) },
	} {
		err := run(infra.Command{Name: "specs-agentic-mode-no-such-program"})
		if !errors.Is(err, exec.ErrNotFound) || !strings.Contains(err.Error(), "is not installed or not on PATH") {
			t.Errorf("%s of a missing program: %v", name, err)
		}
	}
}

func TestExecRunner_Cancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if err := (infra.ExecRunner{}).Run(ctx, infra.Command{Name: "sh", Args: []string{"-c", "sleep 10"}}); err == nil {
		t.Error("want an error for a cancelled context")
	}
}

// signalCause stands in for the cause main cancels the context with.
type signalCause struct{ sig os.Signal }

func (c signalCause) Error() string { return c.sig.String() + " signal received" }

func (c signalCause) Signal() os.Signal { return c.sig }

// cancelOnWrite cancels with cause on the program's first output, which it
// writes once its trap is set. The buffer is a field, not embedded: an embedded
// bytes.Buffer brings ReadFrom, which io.Copy would call instead of Write.
type cancelOnWrite struct {
	buf    bytes.Buffer
	cancel context.CancelCauseFunc
	cause  error
}

func (w *cancelOnWrite) Write(p []byte) (int, error) {
	w.cancel(w.cause)

	return w.buf.Write(p)
}

func (w *cancelOnWrite) String() string { return w.buf.String() }

func TestExecRunner_CancelStopsGently(t *testing.T) {
	// wait, unlike a foreground sleep, returns as soon as a trapped signal
	// arrives, so the trap runs at once however slow the runner is.
	const script = `trap 'kill $!; echo stopped; exit 0' TERM INT; echo ready; sleep 5 >/dev/null & wait`

	for _, tc := range []struct {
		name  string
		cause error
		want  string
	}{
		{"a plain cancel sends SIGTERM", nil, "ready\nstopped\n"},
		{"SIGTERM to the CLI sends SIGTERM", signalCause{syscall.SIGTERM}, "ready\nstopped\n"},
		// The terminal sent SIGINT itself; a second signal is not ours to send,
		// so the program runs until Grace and is killed.
		{"Ctrl-C sends nothing", signalCause{os.Interrupt}, "ready\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)

			// Fails the test rather than hanging it when the program never writes.
			failsafe := time.AfterFunc(10*time.Second, func() { cancel(errors.New("no output")) })
			defer failsafe.Stop()

			stdout := &cancelOnWrite{cancel: cancel, cause: tc.cause}
			r := infra.ExecRunner{Stdout: stdout, Grace: time.Second}

			if err := r.Run(ctx, infra.Command{Name: "sh", Args: []string{"-c", script}}); err == nil {
				t.Error("want an error for a cancelled context")
			}

			if got := stdout.String(); got != tc.want {
				t.Errorf("stdout %q, want %q", got, tc.want)
			}
		})
	}
}

func TestExecRunner_GraceClosesPipes(t *testing.T) {
	r := infra.ExecRunner{Grace: 100 * time.Millisecond}
	start := time.Now()

	out, err := r.Output(t.Context(), infra.Command{Name: "sh", Args: []string{"-c", "sleep 5 & echo ready"}})

	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("Output took %s; want the grandchild's pipe closed after Grace", elapsed)
	}

	if string(out) != "ready\n" || !errors.Is(err, exec.ErrWaitDelay) {
		t.Errorf("Output = %q, %v; want the output and exec.ErrWaitDelay", out, err)
	}
}

func TestCommand_String(t *testing.T) {
	if got, want := (infra.Command{Name: "git", Args: []string{"status", "--short"}}).String(), "git status --short"; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

func TestExitCode(t *testing.T) {
	_, err := infra.ExecRunner{}.Output(t.Context(), infra.Command{Name: "sh", Args: []string{"-c", "exit 113"}})
	if code, ok := infra.ExitCode(err); !ok || code != 113 {
		t.Errorf("ExitCode = %d, %v; want 113", code, ok)
	}

	_, err = infra.ExecRunner{}.Output(t.Context(), infra.Command{Name: "specs-agentic-mode-does-not-exist"})
	if _, ok := infra.ExitCode(err); ok {
		t.Error("ExitCode of a missing program reports a code")
	}
}

func TestCommandStderr(t *testing.T) {
	var runner, own bytes.Buffer

	_, err := infra.ExecRunner{Stderr: &runner}.Output(t.Context(),
		infra.Command{Name: "sh", Args: []string{"-c", "echo e >&2"}, Stderr: &own})
	if err != nil || runner.Len() != 0 || own.String() != "e\n" {
		t.Errorf("stderr went to the runner (%q) instead of the command (%q): %v", runner.String(), own.String(), err)
	}
}

func TestExecRunner_Stream(t *testing.T) {
	var lines []string

	err := infra.ExecRunner{}.Stream(t.Context(), infra.Command{Name: "sh", Args: []string{"-c", "echo one; echo two"}},
		func(line string) { lines = append(lines, line) })
	if err != nil || strings.Join(lines, ",") != "one,two" {
		t.Errorf("Stream = %q, %v", lines, err)
	}
}
