package exit_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/util/exit"
)

func TestOf(t *testing.T) {
	boom := errors.New("boom")

	for _, tc := range []struct {
		name string
		err  error
		want exit.Code
	}{
		{"nil", nil, exit.OK},
		{"a plain error", boom, exit.Error},
		{"a carrier", &exit.Err{Code: 3}, 3},
		{"a wrapped carrier", fmt.Errorf("check: %w", &exit.Err{Code: 3, Err: boom}), 3},
		// A failure must never exit 0, even from a carrier built without a code.
		{"a carrier without a code", &exit.Err{Err: boom}, exit.Error},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := exit.Of(tc.err); got != tc.want {
				t.Errorf("Of(%v) = %s, want %s", tc.err, got, tc.want)
			}
		})
	}
}

func TestErr_KeepsTheFailure(t *testing.T) {
	boom := errors.New("boom")
	err := fmt.Errorf("check: %w", &exit.Err{Code: 3, Err: boom})

	if !errors.Is(err, boom) {
		t.Errorf("errors.Is(%v, boom) = false, want the carried failure to match", err)
	}

	if got, want := err.Error(), "check: boom"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

func TestErr_WithoutAFailure(t *testing.T) {
	if got, want := (&exit.Err{Code: 3}).Error(), "exit code 3"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}
