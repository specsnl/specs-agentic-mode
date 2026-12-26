package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/specsnl/specs-agentic-mode/internal/profile"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

func newBaseCmd(d deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "base",
		Short: "Manage the base, the Mac's own settings every profile builds on",
		Args:  cobra.NoArgs,
	}

	cmd.AddCommand(newBaseSaveCmd(d))

	return cmd
}

func newBaseSaveCmd(d deps) *cobra.Command {
	return &cobra.Command{
		Use:   "save",
		Short: "Take changes made by hand into the base",
		Long: `Take the live values of the settings the active profile doesn't set into the
base, so a change made in System Settings or with pmset is kept: every profile
that leaves the setting out gets it from now on.

A setting the active profile does set comes from the config: change it there.`,
		Args:        cobra.NoArgs,
		Annotations: map[string]string{annotationNoCheck: "it reports the differences itself"},
		RunE: func(cmd *cobra.Command, _ []string) error {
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

			out := cmd.OutOrStdout()
			base := *w.base
			base.Settings = base.Settings.Clone()

			var taken int

			for _, diff := range w.diffs {
				switch diff.Kind {
				case profile.KindBase:
					profile.Take(&base.Settings, w.live.Settings, diff.Setting)
					fmt.Fprintf(out, "Took %s %s into the base (was %s).\n", diff.Setting, diff.Live, diff.Expected)

					taken++
				case profile.KindProfile:
					fmt.Fprintf(out, "Left %s: profile %s sets it to %s; change it in the config (%s), or `sam use %s` restores it.\n",
						diff.Setting, diff.Profile, diff.Expected, configPath(w), diff.Profile)
				case profile.KindChanged, profile.KindRemoved:
					fmt.Fprintln(out, "Note:", diff)
				}
			}

			if taken == 0 {
				fmt.Fprintln(out, "Nothing to take: the settings the active profile doesn't set are the base's.")

				return nil
			}

			base.SavedAt = d.clock()

			return w.store.SaveBase(base)
		},
	}
}

func configPath(w *world) string {
	if w.cfg.Path != "" {
		return w.cfg.Path
	}

	return "~/.config/specs-agentic-mode/specs-agentic-mode.yml"
}
