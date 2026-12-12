package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

func newWatchCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "watch",
		Short: "Run by launchd: switch automatically on power, adapter, battery and lid events",
		Long: `Run by the launchd agent that install writes; keeps running until it's stopped.

The automatic switches come in a later version: until then it waits and does
nothing.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			fmt.Fprintln(cmd.ErrOrStderr(), "watch: the automatic switches come in a later version; waiting")

			<-cmd.Context().Done()

			return nil
		},
	}
}
