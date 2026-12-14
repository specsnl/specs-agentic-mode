// Package profile turns a profile into the settings the Mac should have, and
// compares them with the live ones.
package profile

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/specsnl/specs-agentic-mode/internal/config"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

// The ids of the settings that aren't per power source.
const (
	DisableSleep = "disablesleep"
	SSH          = "ssh"

	// Claude is the Claude Code plugins a profile turns off or on.
	Claude = "claude-plugins"
)

// idleKeys are the pmset keys that idle_sleep: never sets to 0.
var idleKeys = []string{"sleep", "standby", "disksleep", "powernap"}

// PowerID is the id of a setting per power source, e.g. battery.displaysleep.
func PowerID(source mac.Source, key string) string { return string(source) + "." + key }

// Expected is the settings the Mac should have, and which of them the profile
// sets; the others are the base's.
type Expected struct {
	Settings mac.Settings

	// Owned holds the ids of the settings the profile sets.
	Owned map[string]bool
}

// Expect is the base plus the profile's settings. lid_closed: awake_on_power
// depends on the power source the Mac draws from.
func Expect(base mac.Settings, s config.Settings, source mac.Source) Expected {
	exp := Expected{Settings: base.Clone(), Owned: map[string]bool{}}

	set := func(src mac.Source, key string, v int) {
		values := exp.Settings.Power[src]
		if _, ok := values[key]; !ok {
			return // this Mac doesn't have the setting
		}

		values[key] = v
		exp.Owned[PowerID(src, key)] = true
	}

	for src := range exp.Settings.Power {
		if s.IdleSleep == config.IdleSleepNever || (s.IdleSleep == config.IdleSleepNeverOnPower && src == mac.Power) {
			for _, key := range idleKeys {
				set(src, key, 0)
			}
		}

		display := s.DisplaySleepMinutes.Power
		if src == mac.Battery {
			display = s.DisplaySleepMinutes.Battery
		}

		if display != nil {
			set(src, "displaysleep", *display)
		}
	}

	switch s.LidClosed {
	case config.LidClosedAwake:
		exp.Settings.DisableSleep = true
	case config.LidClosedAwakeOnPower:
		exp.Settings.DisableSleep = source == mac.Power
	case config.LidClosedAwakeOnPowerWithDisplay:
		exp.Settings.DisableSleep = false
	}

	if s.LidClosed != config.LidClosedBase {
		exp.Owned[DisableSleep] = true
	}

	if s.SSH != nil {
		exp.Settings.SSH = *s.SSH
		exp.Owned[SSH] = true
	}

	return exp
}

// Kind is what a difference is about.
type Kind string

const (
	// KindBase is a setting the active profile doesn't set that differs from
	// the base.
	KindBase Kind = "base"
	// KindProfile is a setting the active profile sets that differs from it.
	KindProfile Kind = "profile"
	// KindChanged is an active profile whose config changed after it was
	// applied.
	KindChanged Kind = "changed"
	// KindRemoved is an active profile that is no longer in the config.
	KindRemoved Kind = "removed"
)

// Difference is one way the live state differs from what's expected.
type Difference struct {
	Kind     Kind   `json:"kind"`
	Setting  string `json:"setting,omitempty"`
	Live     string `json:"live,omitempty"`
	Expected string `json:"expected,omitempty"`
	Profile  string `json:"profile,omitempty"`
}

// String is the message, with the fix.
func (d Difference) String() string {
	switch d.Kind {
	case KindBase:
		return fmt.Sprintf("%s is %s, differs from the base (%s): `sam base save` keeps it", d.Setting, d.Live, d.Expected)
	case KindProfile:
		return fmt.Sprintf("%s is %s, differs from profile %s (%s): `sam use %s` restores it, or change the config",
			d.Setting, d.Live, d.Profile, d.Expected, d.Profile)
	case KindChanged:
		return fmt.Sprintf("profile %s has changed since it was applied: `sam use %s` applies it", d.Profile, d.Profile)
	case KindRemoved:
		return fmt.Sprintf("profile %s is no longer in the config: `sam use <profile>` switches to another", d.Profile)
	}

	return string(d.Kind)
}

// Compare returns where the live state differs from the base plus the active
// profile as it was applied, and whether the profile changed in the config
// since. current is the active profile in the config now; nil when it's gone.
// Without an active profile, the live state is compared with the base.
func Compare(live mac.State, base mac.Settings, active *state.Active, current *config.Profile) []Difference {
	applied := config.Settings{IdleSleep: config.IdleSleepBase, LidClosed: config.LidClosedBase}

	var name string

	if active != nil {
		applied, name = active.Applied, active.Profile
	}

	exp := Expect(base, applied, live.Supply.Source)

	var diffs []Difference

	differ := func(id, got, want string) {
		if got == want {
			return
		}

		d := Difference{Kind: KindBase, Setting: id, Live: got, Expected: want}
		if exp.Owned[id] {
			d.Kind, d.Profile = KindProfile, name
		}

		diffs = append(diffs, d)
	}

	for _, src := range mac.Sources {
		for _, key := range mac.PowerKeys {
			want, ok := exp.Settings.Power[src][key]
			got, has := live.Settings.Power[src][key]

			if ok && has {
				differ(PowerID(src, key), strconv.Itoa(got), strconv.Itoa(want))
			}
		}
	}

	differ(DisableSleep, OnOff(live.Settings.DisableSleep), OnOff(exp.Settings.DisableSleep))
	differ(SSH, OnOff(live.Settings.SSH), OnOff(exp.Settings.SSH))

	if active != nil {
		switch {
		case current == nil:
			diffs = append(diffs, Difference{Kind: KindRemoved, Profile: name})
		case current.Hash() != active.Hash:
			diffs = append(diffs, Difference{Kind: KindChanged, Profile: name})
		}
	}

	return diffs
}

// Has reports whether diffs has one of the kinds.
func Has(diffs []Difference, kinds ...Kind) bool {
	return slices.ContainsFunc(diffs, func(d Difference) bool { return slices.Contains(kinds, d.Kind) })
}

// OnOff renders a boolean setting.
func OnOff(b bool) string {
	if b {
		return "on"
	}

	return "off"
}

// Steps returns the helper calls that take the Mac's settings from live to
// want: only the values that differ, one pmset call per power source, and SSH
// last, so a switch that turns it off has done everything else first.
func Steps(live, want mac.Settings) [][]string {
	var steps [][]string

	for _, src := range mac.Sources {
		step := []string{"pmset", src.Flag()}

		for _, key := range mac.PowerKeys {
			v, ok := want.Power[src][key]
			if !ok {
				continue
			}

			if got, has := live.Power[src][key]; has && got == v {
				continue
			}

			step = append(step, key, strconv.Itoa(v))
		}

		if len(step) > 2 {
			steps = append(steps, step)
		}
	}

	if live.DisableSleep != want.DisableSleep {
		steps = append(steps, []string{"pmset", "-a", DisableSleep, strconv.Itoa(b2i(want.DisableSleep))})
	}

	if live.SSH != want.SSH {
		steps = append(steps, []string{"ssh", OnOff(want.SSH)})
	}

	return steps
}

func b2i(b bool) int {
	if b {
		return 1
	}

	return 0
}

// Take copies the setting id from src into dst: how base save takes a value
// changed by hand into the base.
func Take(dst *mac.Settings, src mac.Settings, id string) {
	switch id {
	case DisableSleep:
		dst.DisableSleep = src.DisableSleep
	case SSH:
		dst.SSH = src.SSH
	default:
		source, key, _ := strings.Cut(id, ".")
		if v, ok := src.Power[mac.Source(source)][key]; ok {
			if values, ok := dst.Power[mac.Source(source)]; ok {
				values[key] = v
			}
		}
	}
}
