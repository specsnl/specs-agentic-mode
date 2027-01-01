package cmd

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/specsnl/specs-agentic-mode/internal/config"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

const (
	flagFull   = "full"
	flagStdout = "stdout"
)

func newConfigCmd(d deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:         "config",
		Short:       "Write, show and locate the config file",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{annotationNoCheck: "it doesn't touch the Mac's settings"},
	}

	cmd.AddCommand(newConfigInitCmd(d), newConfigShowCmd(d), newConfigPathCmd(d))

	return cmd
}

func newConfigInitCmd(d deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Write a config file, with this Mac's cabled network adapter",
		Long: `Write the config file with server's away.adapter_mac set to the cabled network
adapter that is connected now. Without one, or with more than one, adapter_mac
stays empty, and a comment lists the adapters.

The file holds only adapter_mac, and every other key keeps its default. --full
writes every key at its default instead, with what it does and which values it
takes. An existing file is left alone; --force overwrites it.

--stdout prints the config instead of writing the file, also when there is one.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			toStdout, _ := cmd.Flags().GetBool(flagStdout)

			path, exists, err := d.configPath()
			if err != nil {
				return err
			}

			if force, _ := cmd.Flags().GetBool(flagForce); exists && !force && !toStdout {
				return fmt.Errorf("%w: %s; --force overwrites it", config.ErrExists, path)
			}

			stderr := cmd.ErrOrStderr()

			adapters, err := mac.Reader{Runner: d.runnerFor(cmd)}.ReadCabled(cmd.Context())
			if err != nil {
				fmt.Fprintf(stderr, "Can't find the cabled network adapter: %v.\n", err)
			}

			adapter, notes := pickAdapter(adapters)

			// Without the router, the file only lacks the network example.
			gateway := ""
			if gateways, err := (mac.Reader{Runner: d.runnerFor(cmd)}).ReadGateways(cmd.Context()); err == nil && len(gateways) > 0 {
				gateway = gateways[0].MAC
			}

			data := config.Minimal(adapter, notes, gateway)
			if full, _ := cmd.Flags().GetBool(flagFull); full {
				data = config.Annotated(adapter, notes, gateway)
			}

			if toStdout {
				if _, err := cmd.OutOrStdout().Write(data); err != nil {
					return fmt.Errorf("print the config: %w", err)
				}
			} else {
				if err := writeConfig(path, data); err != nil {
					return err
				}

				fmt.Fprintf(stderr, "Wrote %s.\n", path)
			}

			if adapter != "" {
				fmt.Fprintf(stderr, "server's away.adapter_mac is %s: %s.\n", adapter, notes[0])
			} else {
				fmt.Fprintln(stderr, "server's away.adapter_mac is empty, so away is off; the config says why.")
			}

			if gateway != "" {
				fmt.Fprintf(stderr, "The network the Mac is on has router %s; the config shows how to switch on it.\n", gateway)
			}

			return nil
		},
	}

	cmd.Flags().Bool(flagFull, false, "Write every key at its default, with what it does")
	cmd.Flags().Bool(flagForce, false, "Overwrite an existing config file")
	cmd.Flags().Bool(flagStdout, false, "Print the config instead of writing the file")
	cmd.MarkFlagsMutuallyExclusive(flagForce, flagStdout)

	return cmd
}

func writeConfig(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create the config directory: %w", err)
	}

	if err := os.WriteFile(path, data, 0o644); err != nil { //nolint:gosec // the config is the user's to read
		return fmt.Errorf("write the config: %w", err)
	}

	return nil
}

// pickAdapter returns the cabled adapter with a link, and notes on it for the
// config: its port, or why there's no adapter and which ones there are.
func pickAdapter(adapters []mac.Adapter) (string, []string) {
	var active []mac.Adapter

	for _, a := range adapters {
		if a.Active {
			active = append(active, a)
		}
	}

	if len(active) == 1 {
		return active[0].MAC, []string{fmt.Sprintf("%s (%s)", active[0].Name, active[0].Device)}
	}

	var notes []string

	switch {
	case len(adapters) == 0:
		return "", []string{"No cabled network adapter found: plug it in, and run `sam config init --force`."}
	case len(active) == 0:
		notes = []string{"No cabled network adapter is connected: plug it in, and run `sam config init --force`,"}
	default:
		notes = []string{"More than one cabled network adapter is connected: set the one that stays at home,"}
	}

	notes = append(notes, "or set one of these:")

	for _, a := range adapters {
		link := "no link"
		if a.Active {
			link = "connected"
		}

		notes = append(notes, fmt.Sprintf("  %s  %s (%s), %s", a.MAC, a.Name, a.Device, link))
	}

	return "", notes
}

func newConfigShowCmd(d deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "show",
		Short: "Print the config sam uses: the file merged with the defaults",
		Long: `Print the config sam uses: the file merged with the defaults.

After sam install, a comment behind each setting that is base says what that is
on this Mac.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(d.env)
			if err != nil {
				return err
			}

			if cfg.Path != "" {
				fmt.Fprintf(cmd.ErrOrStderr(), "From %s, merged with the defaults.\n", cfg.Path)
			} else {
				fmt.Fprintln(cmd.ErrOrStderr(), "No config file: the defaults.")
			}

			if asJSON, _ := cmd.Flags().GetBool(flagJSON); asJSON {
				return writeJSON(cmd.OutOrStdout(), cfg)
			}

			data, err := cfg.Marshal(d.baseNotes())
			if err != nil {
				return err
			}

			_, err = cmd.OutOrStdout().Write(data)

			return err //nolint:wrapcheck // a write to the command's stream
		},
	}

	cmd.Flags().Bool(flagJSON, false, "Print the config as JSON")

	return cmd
}

// baseNotes says what the saved base does; empty without one.
func (d deps) baseNotes() config.BaseNotes {
	store, err := state.Open(d.env)
	if err != nil {
		slog.Debug("the base can't be read, so config show leaves it out", "err", err)

		return config.BaseNotes{}
	}

	base, err := store.LoadBase()
	if err != nil {
		slog.Debug("the base can't be read, so config show leaves it out", "err", err)

		return config.BaseNotes{}
	}

	lid := "sleeps"
	if base.Settings.DisableSleep {
		lid = "stays awake"
	}

	return config.BaseNotes{IdleSleep: idleSleepNote(base.Settings), LidClosed: lid}
}

// idleSleepNote is when the Mac sleeps, per power source when they differ.
func idleSleepNote(s mac.Settings) string {
	var notes, perSource []string

	for _, source := range mac.Sources {
		minutes, ok := s.Power[source]["sleep"]
		if !ok {
			continue
		}

		note := fmt.Sprintf("sleeps after %d minutes", minutes)

		switch minutes {
		case 0:
			note = "never sleeps"
		case 1:
			note = "sleeps after 1 minute"
		}

		notes = append(notes, note)
		perSource = append(perSource, fmt.Sprintf("%s on %s", note, source))
	}

	if same := slices.Compact(notes); len(same) == 1 {
		return same[0]
	}

	return strings.Join(perSource, ", ")
}

func newConfigPathCmd(d deps) *cobra.Command {
	return &cobra.Command{
		Use:   "path",
		Short: "Print the path of the config file, whether it exists or not",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, exists, err := d.configPath()
			if err != nil {
				return err
			}

			fmt.Fprintln(cmd.OutOrStdout(), path)

			if !exists {
				fmt.Fprintln(cmd.ErrOrStderr(), "It doesn't exist yet: `sam config init` writes it.")
			}

			return nil
		},
	}
}

// configPath is the config file sam reads, or where it goes when there's none.
func (d deps) configPath() (string, bool, error) {
	dir, err := config.Dir(d.env)
	if err != nil {
		return "", false, err //nolint:wrapcheck // Dir says what it was finding
	}

	path, err := config.Find(dir)
	if err != nil {
		return "", false, err //nolint:wrapcheck // Find names the files
	}

	if path == "" {
		return filepath.Join(dir, config.FileNames[0]), false, nil
	}

	return path, true, nil
}
