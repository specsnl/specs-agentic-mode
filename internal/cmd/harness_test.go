package cmd

import (
	"bytes"
	"strings"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/infra"
	"github.com/specsnl/specs-agentic-mode/internal/infra/infratest"
)

// harness runs specs-agentic-mode the way main does, on fakes: every program a
// command runs goes to runner, which records it and answers through its Handle.
type harness struct {
	t *testing.T

	stdin  string
	runner *infratest.Runner
}

func newHarness(t *testing.T) *harness {
	t.Helper()

	return &harness{t: t, runner: &infratest.Runner{}}
}

// run executes args and returns what reached stdout and stderr, and the error
// main would print.
func (h *harness) run(args ...string) (string, string, error) {
	h.t.Helper()

	var stdout, stderr bytes.Buffer

	root := newRootCmd(deps{runner: h.runner})
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetIn(strings.NewReader(h.stdin))
	// Never nil: Cobra reads os.Args for nil, which holds the test binary's flags.
	root.SetArgs(append([]string{}, args...))

	err := root.Execute()

	return stdout.String(), stderr.String(), err
}

// The harness builds the same tree as main, and version runs nothing.
func TestHarness_Version(t *testing.T) {
	h := newHarness(t)

	stdout, stderr, err := h.run("version", "--dont-prettify")
	if err != nil || stdout != Version+"\n" || stderr != "" {
		t.Errorf("version = %q, %q, %v", stdout, stderr, err)
	}

	if calls := h.runner.Calls(); len(calls) != 0 {
		t.Errorf("version ran %+v, want nothing", calls)
	}
}

func TestDeps_RunnerFor(t *testing.T) {
	cmd := newRootCmd(deps{})

	var stdout, stderr bytes.Buffer

	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)

	r, ok := deps{}.runnerFor(cmd).(infra.ExecRunner)
	if !ok {
		t.Fatalf("runnerFor without a runner = %T, want an infra.ExecRunner", deps{}.runnerFor(cmd))
	}

	if r.Stdout != &stdout || r.Stderr != &stderr {
		t.Error("the ExecRunner is not on the command's streams")
	}

	fake := &infratest.Runner{}
	if got := (deps{runner: fake}).runnerFor(cmd); got != fake {
		t.Errorf("runnerFor = %v, want the fake", got)
	}
}
