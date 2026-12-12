package infratest_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/infra"
	"github.com/specsnl/specs-agentic-mode/internal/infra/infratest"
)

func TestRunner_RecordsCallsInOrder(t *testing.T) {
	var r infratest.Runner

	out, err := r.Output(t.Context(), infra.Command{Name: "git", Args: []string{"status"}})
	if out != nil || err != nil {
		t.Errorf("Output without a Handle = %q, %v; want nothing", out, err)
	}

	if err := r.Run(t.Context(), infra.Command{Dir: "/src", Name: "vi"}); err != nil {
		t.Errorf("Run without a Handle: %v", err)
	}

	want := []infratest.Call{
		{Command: infra.Command{Name: "git", Args: []string{"status"}}},
		{Command: infra.Command{Dir: "/src", Name: "vi"}, Interactive: true},
	}
	if got := r.Calls(); !slices.EqualFunc(got, want, equalCall) {
		t.Errorf("Calls() = %+v, want %+v", got, want)
	}
}

func TestRunner_HandleAnswers(t *testing.T) {
	boom := errors.New("boom")
	r := infratest.Runner{Handle: func(c infratest.Call) ([]byte, error) {
		if c.Interactive {
			return nil, boom
		}

		return []byte(c.Command.String()), nil
	}}

	if out, err := r.Output(t.Context(), infra.Command{Name: "echo", Args: []string{"hi"}}); string(out) != "echo hi" || err != nil {
		t.Errorf("Output = %q, %v; want Handle's answer", out, err)
	}

	if err := r.Run(t.Context(), infra.Command{Name: "vi"}); !errors.Is(err, boom) {
		t.Errorf("Run = %v, want Handle's error", err)
	}
}

// A recorded call is a copy: changing what Calls returned changes nothing.
func TestRunner_CallsIsACopy(t *testing.T) {
	var r infratest.Runner

	_ = r.Run(t.Context(), infra.Command{Name: "vi"})

	r.Calls()[0].Command.Name = "changed"

	if got := r.Calls()[0].Command.Name; got != "vi" {
		t.Errorf("Calls()[0].Command.Name = %q after changing a copy, want %q", got, "vi")
	}
}

func equalCall(a, b infratest.Call) bool {
	return a.Interactive == b.Interactive && a.Command.Dir == b.Command.Dir && a.Command.Name == b.Command.Name &&
		slices.Equal(a.Command.Args, b.Command.Args)
}
