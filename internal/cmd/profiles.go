package cmd

import (
	"fmt"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/specsnl/specs-agentic-mode/internal/config"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

type profileEntry struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Active      bool   `json:"active"`
}

func newProfilesCmd(d deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "profiles",
		Short: "List the profiles, and which one is active",
		Long: `List the profiles in the config, the defaults included, with their descriptions.
The active profile is marked with *. --json prints name, description and active
per profile, for scripts, completion and the Herdr mod.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(d.env)
			if err != nil {
				return err
			}

			store, err := state.Open(d.env)
			if err != nil {
				return err
			}

			active, _, err := store.LoadActive()
			if err != nil {
				return err
			}

			entries := make([]profileEntry, 0, len(cfg.Profiles))
			for _, name := range cfg.Names() {
				entries = append(entries, profileEntry{
					Name: name, Description: cfg.Profiles[name].Description, Active: name == active.Profile,
				})
			}

			if asJSON, _ := cmd.Flags().GetBool(flagJSON); asJSON {
				return writeJSON(cmd.OutOrStdout(), entries)
			}

			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)

			for _, e := range entries {
				mark := " "
				if e.Active {
					mark = "*"
				}

				fmt.Fprintf(tw, "%s %s\t%s\n", mark, e.Name, e.Description)
			}

			return tw.Flush() //nolint:wrapcheck // as fmt.Fprint
		},
	}

	cmd.Flags().Bool(flagJSON, false, "Print the profiles as JSON")

	return cmd
}
