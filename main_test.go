package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/specsnl/specs-agentic-mode/internal/util/exit"
)

// hangEnv makes the test binary run a command that ignores its context, for
// TestRun_SecondInterruptKills.
const hangEnv = "GO_TEST_MAIN_HANG"

func TestMain(m *testing.M) {
	if os.Getenv(hangEnv) != "" {
		os.Exit(int(run(os.Stderr, func(context.Context) error {
			fmt.Println("ready")
			time.Sleep(time.Minute)

			return nil
		})))
	}

	os.Exit(m.Run())
}

func TestRun(t *testing.T) {
	boom := errors.New("boom")

	for _, tc := range []struct {
		name string
		err  error
		code exit.Code
		want string
	}{
		{"success", nil, exit.OK, ""},
		{"an error", boom, exit.Error, "specs-agentic-mode: boom\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer

			code := run(&stderr, func(context.Context) error { return tc.err })

			if code != tc.code || stderr.String() != tc.want {
				t.Errorf("run = %s with stderr %q, want %s with %q", code, stderr.String(), tc.code, tc.want)
			}
		})
	}
}

func TestRun_Signal(t *testing.T) {
	for _, tc := range []struct {
		sig  syscall.Signal
		code exit.Code
		want string
	}{
		{syscall.SIGINT, exit.Interrupted, "\nspecs-agentic-mode: interrupted, stopping (press Ctrl-C again to force)\n"},
		{syscall.SIGTERM, exit.Terminated, "specs-agentic-mode: terminated, stopping\n"},
	} {
		t.Run(tc.sig.String(), func(t *testing.T) {
			var stderr bytes.Buffer

			// The signal is sent from inside execute, once run diverts it: before
			// that it would kill the test binary.
			code := run(&stderr, func(ctx context.Context) error {
				if err := syscall.Kill(os.Getpid(), tc.sig); err != nil {
					t.Fatalf("kill: %v", err)
				}

				<-ctx.Done()

				if s, ok := errors.AsType[stopped](context.Cause(ctx)); !ok || s.Signal() != tc.sig {
					t.Errorf("cause %v, want the %s", context.Cause(ctx), tc.sig)
				}

				return ctx.Err()
			})

			if code != tc.code || stderr.String() != tc.want {
				t.Errorf("run = %s with stderr %q, want %s with %q", code, stderr.String(), tc.code, tc.want)
			}
		})
	}
}

func TestRun_SecondInterruptKills(t *testing.T) {
	stdout, stdoutW := pipe(t)
	stderr, stderrW := pipe(t)

	p, err := os.StartProcess(os.Args[0], []string{os.Args[0], "-test.run=^$"}, &os.ProcAttr{
		Env:   append(os.Environ(), hangEnv+"=1"),
		Files: []*os.File{nil, stdoutW, stderrW},
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	t.Cleanup(func() { _ = p.Kill() })

	_ = stdoutW.Close()
	_ = stderrW.Close()

	readUntil(t, stdout, "ready")
	send(t, p, os.Interrupt)
	// The notice comes after the default handling is back.
	readUntil(t, stderr, "press Ctrl-C again to force")
	send(t, p, os.Interrupt)

	state, err := p.Wait()
	if err != nil {
		t.Fatalf("wait: %v", err)
	}

	if ws, ok := state.Sys().(syscall.WaitStatus); !ok || !ws.Signaled() || ws.Signal() != syscall.SIGINT {
		t.Errorf("process ended with %s, want killed by SIGINT", state)
	}
}

// pipe returns a pipe whose reads give up after 10 seconds, so a process that
// never writes fails the test rather than hanging it.
func pipe(t *testing.T) (r, w *os.File) {
	t.Helper()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}

	t.Cleanup(func() { _ = r.Close() })

	if err := r.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatalf("deadline: %v", err)
	}

	return r, w
}

func readUntil(t *testing.T, r *os.File, want string) {
	t.Helper()

	lines := bufio.NewScanner(r)
	for lines.Scan() {
		if strings.Contains(lines.Text(), want) {
			return
		}
	}

	t.Fatalf("no line with %q: %v", want, lines.Err())
}

func send(t *testing.T, p *os.Process, sig os.Signal) {
	t.Helper()

	if err := p.Signal(sig); err != nil {
		t.Fatalf("signal %s: %v", sig, err)
	}
}

func TestReport(t *testing.T) {
	boom := errors.New("boom")

	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"an error", boom, "specs-agentic-mode: boom\n"},
		{"a carrier with a failure", fmt.Errorf("check: %w", &exit.Err{Code: 3, Err: boom}), "specs-agentic-mode: check: boom\n"},
		{"a carrier without a failure", &exit.Err{Code: 3}, ""},
		{"no error", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer

			report(&buf, tc.err)

			if got := buf.String(); got != tc.want {
				t.Errorf("report wrote %q, want %q", got, tc.want)
			}
		})
	}
}
