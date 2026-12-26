package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/specsnl/specs-agentic-mode/internal/claude"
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

	// plugins are the Claude Code plugins installed, claudeSettings is
	// Claude Code's settings file and claudeLive its plugin entries, and
	// claudeRec the entries sam set.
	plugins        []string
	claudeSettings string
	claudeLive     claude.Entries
	claudeRec      claude.Record

	// claudeErr is a settings file sam can't read: reported, and left alone.
	claudeErr error

	// pluginsErr is a list of installed plugins sam can't read: reported, and
	// the plugins are left alone, since a bare name can't be resolved.
	pluginsErr error
}

// installed reports whether install has saved the base.
func (w *world) installed() bool { return w.base != nil }

// load reads the config, the state and the live Mac, and compares them.
func (d deps) load(ctx context.Context, cmd *cobra.Command) (*world, error) {
	cfg, err := config.Load(d.env)
	if err != nil {
		return nil, err
	}

	return d.loadWith(ctx, cmd, cfg)
}

// loadWith is load with a config read before.
func (d deps) loadWith(ctx context.Context, cmd *cobra.Command, cfg config.Config) (*world, error) {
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

	if err := d.loadClaude(w); err != nil {
		return nil, err
	}

	if w.base != nil {
		w.diffs = profile.Compare(w.live, w.base.Settings, w.active, w.current)
		w.diffs = withClaude(w.diffs, w.claudeDifference())
	}

	return w, nil
}

func (d deps) loadClaude(w *world) error {
	dir, err := claude.Dir(d.env)
	if err != nil {
		return err
	}

	w.claudeSettings = claude.SettingsPath(dir)

	w.plugins, w.pluginsErr = claude.Installed(dir)

	if w.claudeRec, err = claude.LoadRecord(w.store); err != nil {
		return err
	}

	w.claudeLive, w.claudeErr = claude.ReadSettings(w.claudeSettings)

	return nil
}

// claudeWant is the plugin entries the profile's plugins ask for.
func (w *world) claudeWant(c config.Claude) claude.Plugins { return claude.Resolve(c, w.plugins) }

// switchClaude sets the plugins for a profile, and returns the changes.
func (w *world) switchClaude(c config.Claude) (claude.Changes, error) {
	if w.pluginsErr != nil {
		return nil, w.pluginsErr
	}

	return claude.Switch(w.claudeSettings, w.store, w.claudeWant(c))
}

// claudeWarnings are Claude Code's files that sam can't read.
func (w *world) claudeWarnings() []error {
	var errs []error

	for _, err := range []error{w.claudeErr, w.pluginsErr} {
		if err != nil {
			errs = append(errs, err)
		}
	}

	return errs
}

// claudeDifference is the plugin entries that using the active profile again
// would change: one it sets that was changed by hand or removed, and one that
// sam set for another profile and couldn't put back at the switch.
//
// A profile's bare name no longer matches a plugin that was uninstalled. Its
// entry isn't left over from another profile, and does nothing, so it's no
// difference.
func (w *world) claudeDifference() *profile.Difference {
	if w.active == nil || w.claudeErr != nil || w.pluginsErr != nil {
		return nil
	}

	want := w.claudeWant(w.active.Applied.Claude)
	named := claude.Resolve(w.active.Applied.Claude, slices.Collect(maps.Keys(w.claudeRec.Applied)))
	changes, _ := claude.Plan(w.claudeLive, w.claudeRec, want)

	var live, expected []string

	for _, id := range slices.Sorted(maps.Keys(changes)) {
		_, wanted := want[id]
		if _, uninstalled := named[id]; uninstalled && !wanted {
			continue
		}

		live = append(live, id+" "+claude.Entry(w.claudeLive[id]))
		expected = append(expected, id+" "+claude.Entry(changes[id]))
	}

	if len(live) == 0 {
		return nil
	}

	return &profile.Difference{
		Kind: profile.KindProfile, Setting: profile.Claude, Profile: w.active.Profile,
		Live: strings.Join(live, ", "), Expected: strings.Join(expected, ", "),
	}
}

// withClaude puts the plugins' difference after the settings', before
// a changed or removed profile.
func withClaude(diffs []profile.Difference, diff *profile.Difference) []profile.Difference {
	if diff == nil {
		return diffs
	}

	i := slices.IndexFunc(diffs, func(d profile.Difference) bool {
		return d.Kind == profile.KindChanged || d.Kind == profile.KindRemoved
	})
	if i < 0 {
		i = len(diffs)
	}

	return slices.Insert(diffs, i, *diff)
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

	for _, err := range w.claudeWarnings() {
		fmt.Fprintln(cmd.ErrOrStderr(), "warning:", err)
	}
}

func printDifferences(cmd *cobra.Command, diffs []profile.Difference) {
	for _, diff := range diffs {
		fmt.Fprintln(cmd.ErrOrStderr(), "warning:", diff)
	}
}
