package cmd

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/infra"
	"github.com/specsnl/specs-agentic-mode/internal/infra/infratest"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
)

// A power event makes the watcher check at once, and hybrid's disablesleep
// follows the source; cancelling stops it cleanly.
func TestWatch(t *testing.T) {
	h := newHarness(t)
	h.installed("hybrid")

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	checks := make(chan struct{}, 10)

	handle := h.runner.Handle
	h.runner.Handle = func(c infratest.Call) ([]byte, error) {
		if c.Command.Name == mac.Ifconfig {
			checks <- struct{}{}
		}

		return handle(c)
	}

	h.stream = func(ctx context.Context, c infra.Command, line func(string)) error {
		if c.String() != "/usr/bin/pmset -g pslog" {
			t.Errorf("stream %s", c)
		}

		<-checks // the first check is done

		h.mac.Set(func(st *mac.State) { st.Supply.Source = mac.Battery })
		line("Now drawing from 'Battery Power'")

		<-checks // the check the event caused

		cancel()
		<-ctx.Done()

		return ctx.Err()
	}

	_, stderr, err := h.runContext(ctx, "watch")
	if err != nil {
		t.Fatalf("watch: %v", err)
	}

	if want := [][]string{{"pmset", "-a", "disablesleep", "0"}}; !slices.EqualFunc(h.mac.HelperCalls(), want, slices.Equal) {
		t.Errorf("helper calls = %q, want %q", h.mac.HelperCalls(), want)
	}

	if !strings.Contains(stderr, "watching") || !strings.Contains(stderr, "on battery: disablesleep off") {
		t.Errorf("stderr = %s", stderr)
	}
}

func TestWatchEnv_Notify(t *testing.T) {
	h := newHarness(t)

	root := newRootCmd(deps{runner: h.runner})

	if err := (watchEnv{d: deps{runner: h.runner}, cmd: root}).Notify(t.Context(), `Say "hi"`); err != nil {
		t.Fatal(err)
	}

	c := h.runner.Calls()[0].Command
	if c.Name != "/usr/bin/osascript" || c.Args[len(c.Args)-1] != `Say "hi"` {
		t.Errorf("notify runs %s", c)
	}
}

func TestInstall_StartsTheWatcher(t *testing.T) {
	h := newHarness(t)

	if _, _, err := h.run("install"); err != nil {
		t.Fatal(err)
	}

	var launchctl []string

	for _, c := range h.runner.Calls() {
		if c.Command.Name == mac.Launchctl && c.Command.Args[0] != "print" {
			launchctl = append(launchctl, strings.Join(c.Command.Args, " "))
		}
	}

	want := []string{
		"bootout gui/501/nl.specs.agentic-mode.watch",
		"bootstrap gui/501 " + h.home + "/Library/LaunchAgents/nl.specs.agentic-mode.watch.plist",
	}
	if !slices.Equal(launchctl, want) {
		t.Errorf("launchctl %q, want %q", launchctl, want)
	}
}
