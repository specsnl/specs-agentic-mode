package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/spf13/cobra"

	"github.com/specsnl/specs-agentic-mode/internal/config"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/profile"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

// annotationNoCheck on a command skips the difference check before it: for a
// command that reports the differences itself, or that touches nothing.
const annotationNoCheck = "specs-agentic-mode/no-check"

// world is what the commands work from: the config, the state, the live Mac,
// and where the live Mac differs from what the active profile expects.
type world struct {
	cfg   config.Config
	store state.Store

	// base is nil before install.
	base *state.Base

	// active is the profile use applied last; nil before install.
	active *state.Active

	// current is the active profile as the config has it now; nil when it's
	// gone, or without an active profile.
	current *config.Profile

	live  mac.State
	diffs []profile.Difference
}

// installed reports whether install has saved the base.
func (w *world) installed() bool { return w.base != nil }

// load reads the config, the state and the live Mac, and compares them.
func (d deps) load(ctx context.Context, cmd *cobra.Command) (*world, error) {
	cfg, err := config.Load(d.env)
	if err != nil {
		return nil, err
	}

	store, err := state.Open(d.env)
	if err != nil {
		return nil, err
	}

	w := &world{cfg: cfg, store: store}

	switch base, err := store.LoadBase(); {
	case err == nil:
		w.base = &base
	case !errors.Is(err, state.ErrNotInstalled):
		return nil, err
	}

	active, ok, err := store.LoadActive()
	if err != nil {
		return nil, err
	}

	if ok {
		w.active = &active
		w.current = cfg.Profiles[active.Profile]
	}

	if w.live, err = (mac.Reader{Runner: d.runnerFor(cmd)}).Read(ctx); err != nil {
		return nil, err
	}

	if w.base != nil {
		w.diffs = profile.Compare(w.live, w.base.Settings, w.active, w.current)
	}

	return w, nil
}

// checks reports whether cmd runs the difference check first. The root itself
// only prints the help or the version; help and completion touch nothing.
func checks(cmd *cobra.Command) bool {
	if !cmd.HasParent() {
		return false
	}

	for c := cmd; c != nil; c = c.Parent() {
		if _, ok := c.Annotations[annotationNoCheck]; ok {
			return false
		}

		switch c.Name() {
		case "help", "completion", cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd:
			return false
		}
	}

	return true
}

// warnDifferences prints where the live settings differ from what the active
// profile expects, on stderr, so the command's output stays clean. A failure
// to check is only logged: the command reports it if it needs what failed.
func (d deps) warnDifferences(cmd *cobra.Command) {
	w, err := d.load(cmd.Context(), cmd)
	if err != nil {
		slog.Debug("the difference check failed", "err", err)

		return
	}

	printDifferences(cmd, w.diffs)
}

func printDifferences(cmd *cobra.Command, diffs []profile.Difference) {
	for _, diff := range diffs {
		fmt.Fprintln(cmd.ErrOrStderr(), "warning:", diff)
	}
}
