package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/specsnl/specs-agentic-mode/internal/claude"
	"github.com/specsnl/specs-agentic-mode/internal/config"
	"github.com/specsnl/specs-agentic-mode/internal/helper"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/profile"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

const flagJSON = "json"

func newStatusCmd(d deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show the active profile and where the live settings differ from it",
		Long: `Show the active profile, the live power settings per power source, lid-closed
sleep, SSH, the power source and battery, the router of the network the Mac is
on, the root helper, the watcher and the automatic switches, and where the live
settings differ from what the active profile expects.

With --json the same goes to stdout as JSON, differences included.`,
		Args:        cobra.NoArgs,
		Annotations: map[string]string{annotationNoCheck: "it reports the differences itself"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			w, err := d.load(cmd.Context(), cmd)
			if err != nil {
				return err
			}

			st, err := d.status(w)
			if err != nil {
				return err
			}

			st.Gateways, err = mac.Reader{Runner: d.runnerFor(cmd)}.ReadGateways(cmd.Context())
			if err != nil {
				st.Warnings = append(st.Warnings, err.Error())
			}

			if st.Gateways == nil {
				st.Gateways = []mac.Gateway{}
			}

			watchers, err := d.findWatchers(cmd, w.store)
			st.addWatchers(watchers, err)

			if asJSON, _ := cmd.Flags().GetBool(flagJSON); asJSON {
				printDifferences(cmd, w.diffs)

				return writeJSON(cmd.OutOrStdout(), st)
			}

			writeStatus(cmd.OutOrStdout(), st)

			return nil
		},
	}

	cmd.Flags().Bool(flagJSON, false, "Print the status as JSON")

	return cmd
}

type statusProfile struct {
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Since       *time.Time `json:"since,omitempty"`
}

type statusHelper struct {
	Path string `json:"path"`

	// Version is the installed helper's; 0 when it isn't installed.
	Version int `json:"version"`

	// Embedded is the version this sam installs.
	Embedded int `json:"embedded"`
}

type statusSwitches struct {
	Away       *config.Away       `json:"away"`
	PowerCut   *config.PowerCut   `json:"power_cut"`
	LowBattery *config.LowBattery `json:"low_battery"`
	Network    []config.Network   `json:"network"`

	// SwitchBack is the automatic switch the watcher undoes once its reason is
	// gone; nil without one.
	SwitchBack *state.SwitchBack `json:"switch_back"`
}

type status struct {
	Installed bool `json:"installed"`

	// Profile is the active profile; nil before install.
	Profile *statusProfile `json:"profile"`

	Supply   mac.Supply   `json:"supply"`
	Lid      mac.Lid      `json:"lid"`
	Settings mac.Settings `json:"settings"`

	// Gateways are the routers of the networks the Mac is on, which a
	// profile's network switches on.
	Gateways []mac.Gateway `json:"gateways"`

	// ClaudePlugins is the Claude Code plugins the active profile turned off
	// or on; null when it leaves them all to the user's own settings.
	ClaudePlugins claude.Plugins `json:"claude_plugins"`

	// Base is the Mac's own settings; nil before install.
	Base *mac.Settings `json:"base"`

	Helper statusHelper `json:"helper"`

	// Watcher is nil when the processes can't be read.
	Watcher *statusWatcher `json:"watcher"`

	// Switches are the active profile's automatic switches.
	Switches statusSwitches `json:"automatic_switches"`

	Differences []profile.Difference `json:"differences"`
	Warnings    []string             `json:"warnings"`
}

func (d deps) status(w *world) (status, error) {
	st := status{
		Installed:   w.installed(),
		Supply:      w.live.Supply,
		Lid:         w.live.Lid,
		Settings:    w.live.Settings,
		Helper:      statusHelper{Path: d.helper(), Embedded: helper.Version},
		Differences: w.diffs,
		Warnings:    []string{},
	}

	if st.Differences == nil {
		st.Differences = []profile.Difference{}
	}

	if len(w.claudeRec.Applied) > 0 {
		st.ClaudePlugins = w.claudeRec.Applied
	}

	for _, err := range w.claudeWarnings() {
		st.Warnings = append(st.Warnings, err.Error())
	}

	version, err := helper.InstalledVersion(d.helper())
	if err != nil {
		return status{}, err
	}

	st.Helper.Version = version

	if version > 0 && version < helper.Version {
		st.Warnings = append(st.Warnings, fmt.Sprintf(
			"the installed helper is version %d, older than this sam's %d: `sam install` updates it", version, helper.Version))
	}

	if w.base != nil {
		st.Base = &w.base.Settings
	}

	if w.active != nil {
		since := w.active.Since
		st.Profile = &statusProfile{Name: w.active.Profile, Since: &since}
	}

	if p := w.current; p != nil {
		st.Profile.Description = p.Description
		st.Switches = statusSwitches{
			Away: p.Away, PowerCut: p.PowerCut, LowBattery: p.LowBattery, Network: p.Network,
			SwitchBack: w.active.SwitchBack,
		}

		if p.Away != nil && p.Away.AdapterMAC == "" {
			st.Warnings = append(st.Warnings, fmt.Sprintf(
				"away does nothing without an adapter_mac: set profiles.%s.away.adapter_mac to the cabled adapter's MAC address",
				w.active.Profile))
		}
	}

	return st, nil
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")

	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("write the JSON: %w", err)
	}

	return nil
}

func writeStatus(out io.Writer, st status) {
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)

	switch {
	case !st.Installed:
		fmt.Fprintln(tw, "Profile:\tnone: not installed, run `sam install`")
	case st.Profile == nil:
		fmt.Fprintln(tw, "Profile:\tnone")
	case st.Profile.Description != "":
		fmt.Fprintf(tw, "Profile:\t%s: %s\n", st.Profile.Name, st.Profile.Description)
	default:
		fmt.Fprintf(tw, "Profile:\t%s\n", st.Profile.Name)
	}

	fmt.Fprintf(tw, "Power source:\t%s\n", supply(st.Supply))
	fmt.Fprintf(tw, "Lid:\t%s\n", lid(st.Lid))
	fmt.Fprintf(tw, "Network:\t%s\n", network(st.Gateways))
	fmt.Fprintf(tw, "SSH:\t%s\n", profile.OnOff(st.Settings.SSH))
	fmt.Fprintf(tw, "Claude plugins:\t%s\n", claudeLine(st.ClaudePlugins))
	fmt.Fprintf(tw, "Helper:\t%s\n", helperLine(st.Helper))
	fmt.Fprintf(tw, "Watcher:\t%s\n", watcherLine(st.Watcher))
	tw.Flush() //nolint:errcheck,gosec // as fmt.Fprint

	fmt.Fprintln(out)

	writeSettings(out, st.Settings)

	fmt.Fprintln(out)
	fmt.Fprintln(out, "Automatic switches:")

	tw = tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintf(tw, "  away:\t%s\n", away(st.Switches.Away))
	fmt.Fprintf(tw, "  power_cut:\t%s\n", powerCut(st.Switches.PowerCut))
	fmt.Fprintf(tw, "  low_battery:\t%s\n", lowBattery(st.Switches.LowBattery))

	for i, n := range st.Switches.Network {
		label := ""
		if i == 0 {
			label = "  network:"
		}

		fmt.Fprintf(tw, "%s\tto %s on joining %s\n", label, n.SwitchTo, n.GatewayMAC)
	}

	if b := st.Switches.SwitchBack; b != nil {
		fmt.Fprintf(tw, "  switch back:\t%s\n", pendingBack(b))
	}

	tw.Flush() //nolint:errcheck,gosec // as fmt.Fprint

	fmt.Fprintln(out)

	switch {
	case !st.Installed:
		fmt.Fprintln(out, "`sam install` saves these settings as the base.")
	case len(st.Differences) == 0:
		fmt.Fprintln(out, "The live settings are as expected.")
	default:
		fmt.Fprintln(out, "Differences:")

		for _, diff := range st.Differences {
			fmt.Fprintln(out, "  -", diff)
		}
	}

	for _, warning := range st.Warnings {
		fmt.Fprintln(out, "warning:", warning)
	}
}

// writeSettings prints the pmset settings in a column per power source.
func writeSettings(out io.Writer, s mac.Settings) {
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)

	var sources []mac.Source

	header := []string{"Setting"}

	for _, src := range mac.Sources {
		if _, ok := s.Power[src]; ok {
			sources = append(sources, src)
			header = append(header, string(src))
		}
	}

	fmt.Fprintln(tw, strings.Join(header, "\t"))

	for _, key := range mac.PowerKeys {
		row := []string{key}

		for _, src := range sources {
			v, ok := s.Power[src][key]

			cell := "-"
			if ok {
				cell = strconv.Itoa(v)
			}

			row = append(row, cell)
		}

		fmt.Fprintln(tw, strings.Join(row, "\t"))
	}

	fmt.Fprintf(tw, "disablesleep\t%s\n", profile.OnOff(s.DisableSleep))
	tw.Flush() //nolint:errcheck,gosec // as fmt.Fprint
}

func supply(s mac.Supply) string {
	line := string(s.Source)
	if s.BatteryPercent != nil {
		line += fmt.Sprintf(", battery %d%%", *s.BatteryPercent)
	}

	return line
}

func lid(l mac.Lid) string {
	switch {
	case !l.Present:
		return "none"
	case l.Closed:
		return "closed"
	default:
		return "open"
	}
}

func claudeLine(p claude.Plugins) string {
	if p == nil {
		return "your own settings"
	}

	return p.String()
}

func helperLine(h statusHelper) string {
	if h.Version == 0 {
		return "not installed"
	}

	return fmt.Sprintf("version %d", h.Version)
}

func away(a *config.Away) string {
	switch {
	case a == nil:
		return "off"
	case a.AdapterMAC == "":
		return "off: no adapter_mac"
	default:
		return fmt.Sprintf("to %s when on battery and %s is gone%s", a.SwitchTo, a.AdapterMAC, andBack(a.SwitchBack))
	}
}

// network names the routers of the networks the Mac is on, with the
// interfaces it reaches each through.
func network(gateways []mac.Gateway) string {
	if len(gateways) == 0 {
		return "none"
	}

	var parts []string

	for _, router := range mac.GatewayMACs(gateways) {
		var devices []string

		for _, g := range gateways {
			if g.MAC == router {
				devices = append(devices, g.Device)
			}
		}

		parts = append(parts, fmt.Sprintf("router %s (%s)", router, strings.Join(devices, ", ")))
	}

	return strings.Join(parts, "; ")
}

func andBack(on bool) string {
	if on {
		return ", and back"
	}

	return ""
}

func pendingBack(b *state.SwitchBack) string {
	if b.Reason == state.ReasonAway {
		return fmt.Sprintf("to %s once on power with its adapter", b.To)
	}

	return fmt.Sprintf("to %s once on power", b.To)
}

func powerCut(p *config.PowerCut) string {
	if p == nil {
		return "off"
	}

	return fmt.Sprintf("sleep after %d minutes or below %d%%, waking every %d minutes; "+
		"with the lid open, once unused for %d minutes",
		p.MaxMinutes, p.MinBatteryPercent, p.WakeEveryMinutes, int(p.InUse().Minutes()))
}

func lowBattery(l *config.LowBattery) string {
	if l == nil {
		return "off"
	}

	return fmt.Sprintf("to %s below %d%%%s", l.SwitchTo, l.MinBatteryPercent, andBack(l.SwitchBack))
}
