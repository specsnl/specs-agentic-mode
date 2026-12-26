package cmd

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/specsnl/specs-agentic-mode/internal/config"
	"github.com/specsnl/specs-agentic-mode/internal/helper"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/profile"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

// ErrDiffers is live settings that differ from what the active profile
// expects: switching would lose a change made by hand.
var ErrDiffers = errors.New("the live settings differ from what the active profile expects")

func newUseCmd(d deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "use <profile>",
		Short: "Switch to a profile",
		Long: `Switch to a profile: apply the base plus the profile's power settings and SSH
through the root helper, and set the profile's Claude Code plugins in
~/.claude/settings.json.

It refuses, unless --force:

- when the live settings differ from the base, or from the active profile while
  switching to another one, so a change made by hand is never lost unseen.
  ` + "`sam base save`" + ` keeps a change; using the active profile again restores it;
- over SSH, when the profile turns SSH off, or would let the Mac sleep as it is
  now: the lid is closed and the profile lets it sleep with the lid closed, or
  the profile lets it sleep when idle.

Using the active profile again re-applies it: after a config change, or to undo
a change made by hand.`,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: d.completeProfiles,
		RunE: func(cmd *cobra.Command, args []string) error {
			force, _ := cmd.Flags().GetBool(flagForce)

			unlock, err := d.lockState(cmd.Context())
			if err != nil {
				return err
			}
			defer unlock()

			w, err := d.load(cmd.Context(), cmd)
			if err != nil {
				return err
			}

			if !w.installed() {
				return state.ErrNotInstalled
			}

			name := args[0]

			p, err := w.cfg.Profile(name)
			if err != nil {
				return err
			}

			if !force {
				if err := refuseOverDifferences(w, name); err != nil {
					return err
				}

				if err := d.refuseOverSSH(w, name, p); err != nil {
					return err
				}
			}

			steps, err := d.switchTo(cmd.Context(), cmd, w, name, p, nil)
			if err != nil {
				return err
			}

			again := w.active != nil && w.active.Profile == name
			out := cmd.OutOrStdout()

			switch {
			case again && len(steps) == 0:
				fmt.Fprintf(out, "Re-applied %s: nothing to change.\n", name)
			case again:
				fmt.Fprintf(out, "Re-applied %s:\n", name)
			default:
				fmt.Fprintf(out, "Switched to %s.\n", name)
			}

			writeSteps(out, steps)

			if slices.ContainsFunc(steps, func(step []string) bool { return step[0] == "claude" }) {
				fmt.Fprintln(out, "Running Claude Code sessions keep their plugins until /reload-plugins or a restart.")
			}

			return nil
		},
	}

	cmd.Flags().Bool(flagForce, false, "Switch even when a change made by hand would be lost, or the SSH session cut off")

	return cmd
}

// refuseOverDifferences refuses a switch that would undo a change made by hand.
// A setting that differs from the active profile is what using that profile
// again restores, so it only counts when switching to another one.
func refuseOverDifferences(w *world, target string) error {
	var blocking []profile.Difference

	for _, diff := range w.diffs {
		switch {
		// A plugin changed by hand is never lost: a profile that sets it saves
		// it to put back, and one that doesn't keeps it.
		case diff.Setting == profile.Claude:
		case diff.Kind == profile.KindBase,
			diff.Kind == profile.KindProfile && diff.Profile != target:
			blocking = append(blocking, diff)
		}
	}

	if len(blocking) == 0 {
		return nil
	}

	lines := make([]string, len(blocking))
	for i, diff := range blocking {
		lines[i] = "  - " + diff.String()
	}

	return fmt.Errorf("%w; switching would undo them:\n%s\n`sam base save` keeps the changes in the base; --force switches anyway",
		ErrDiffers, strings.Join(lines, "\n"))
}

// refuseOverSSH refuses a switch, run over SSH, that would cut off the session.
func (d deps) refuseOverSSH(w *world, name string, p *config.Profile) error {
	if !d.overSSH() {
		return nil
	}

	exp := profile.Expect(w.base.Settings, p.Settings(), w.live.Supply.Source)

	var why string

	switch {
	case !exp.Settings.SSH:
		why = fmt.Sprintf("profile %s turns SSH off", name)
	case w.live.Lid.Closed && !exp.Settings.DisableSleep:
		why = fmt.Sprintf("the lid is closed, and profile %s lets the Mac sleep with the lid closed", name)
	case idleSleeps(exp.Settings, w.live.Supply.Source):
		why = fmt.Sprintf("profile %s lets the Mac sleep when idle on %s", name, w.live.Supply.Source)
	default:
		return nil
	}

	return fmt.Errorf("%w: %s; run it at the Mac, or pass --force", ErrWouldCutOff, why)
}

func idleSleeps(s mac.Settings, source mac.Source) bool {
	sleep, ok := s.Power[source]["sleep"]

	return !ok || sleep != 0
}

// switchTo applies the profile and makes it the active one, and returns the
// helper calls it took.
// switchTo applies a profile and makes it the active one. back is the
// watcher's switch to undo later; nil for a switch by hand.
func (d deps) switchTo(ctx context.Context, cmd *cobra.Command, w *world, name string, p *config.Profile, back *state.SwitchBack) ([][]string, error) {
	if version, err := helper.InstalledVersion(d.helper()); err != nil {
		return nil, err
	} else if version == 0 {
		return nil, fmt.Errorf("the root helper %s is missing: `sam install` installs it", d.helper())
	}

	exp := profile.Expect(w.base.Settings, p.Settings(), w.live.Supply.Source)

	steps, err := d.apply(ctx, cmd, w.live.Settings, exp.Settings)
	if err != nil {
		return nil, err
	}

	// The Mac is switched by now, so a file of Claude Code's that sam can't
	// read or edit is a warning: the difference check keeps reporting it.
	changes, err := w.switchClaude(p.Claude)

	switch {
	case err != nil && len(changes) > 0:
		fmt.Fprintf(cmd.ErrOrStderr(),
			"warning: the Claude Code plugins changed, but sam's record of them is behind until the next switch: %v\n", err)
	case err != nil:
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: the Claude Code plugins are unchanged: %v\n", err)
	}

	if len(changes) > 0 {
		steps = append(steps, []string{"claude", "plugins:", changes.String()})
	}

	again := w.active != nil && w.active.Profile == name

	since := d.clock()
	if again {
		since = w.active.Since
	}

	active := state.Active{Profile: name, Hash: p.Hash(), Applied: p.Settings(), Since: since, SwitchBack: back}
	if err := w.store.SaveActive(active); err != nil {
		return nil, err
	}

	return steps, nil
}

// completeProfiles completes a profile name, with its description.
func (d deps) completeProfiles(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	cfg, err := config.Load(d.env)
	if err != nil {
		return nil, cobra.ShellCompDirectiveError
	}

	var names []cobra.Completion

	for _, name := range cfg.Names() {
		names = append(names, cobra.CompletionWithDesc(name, cfg.Profiles[name].Description))
	}

	return names, cobra.ShellCompDirectiveNoFileComp
}
