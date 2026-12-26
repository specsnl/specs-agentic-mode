package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// IdleSleep is whether the Mac sleeps when idle.
type IdleSleep string

const (
	// IdleSleepBase keeps the base's idle sleep.
	IdleSleepBase IdleSleep = "base"
	// IdleSleepNever turns idle sleep off on both power sources.
	IdleSleepNever IdleSleep = "never"
	// IdleSleepNeverOnPower turns idle sleep off on power; battery keeps the base.
	IdleSleepNeverOnPower IdleSleep = "never_on_power"
)

// IdleSleeps are the valid IdleSleep values.
var IdleSleeps = []IdleSleep{IdleSleepBase, IdleSleepNever, IdleSleepNeverOnPower}

// LidClosed is whether the Mac sleeps when the lid is closed.
type LidClosed string

const (
	// LidClosedBase keeps the base's disablesleep.
	LidClosedBase LidClosed = "base"
	// LidClosedAwake keeps the Mac awake with the lid closed.
	LidClosedAwake LidClosed = "awake"
	// LidClosedAwakeOnPower keeps it awake with the lid closed on power only.
	LidClosedAwakeOnPower LidClosed = "awake_on_power"
	// LidClosedAwakeOnPowerWithDisplay is macOS's own clamshell mode: awake on
	// power with an external display, asleep otherwise.
	LidClosedAwakeOnPowerWithDisplay LidClosed = "awake_on_power_with_display"
)

// LidCloseds are the valid LidClosed values.
var LidCloseds = []LidClosed{LidClosedBase, LidClosedAwake, LidClosedAwakeOnPower, LidClosedAwakeOnPowerWithDisplay}

// Profile is one profile of the config. A setting it leaves out comes from the
// base.
type Profile struct {
	Description string `yaml:"description,omitempty" json:"description,omitempty"`

	IdleSleep           IdleSleep    `yaml:"idle_sleep" json:"idle_sleep"`
	LidClosed           LidClosed    `yaml:"lid_closed" json:"lid_closed"`
	DisplaySleepMinutes DisplaySleep `yaml:"display_sleep_minutes,omitempty" json:"display_sleep_minutes"`
	SSH                 *bool        `yaml:"ssh,omitempty" json:"ssh,omitempty"`
	Claude              Claude       `yaml:"claude,omitempty" json:"claude"`

	// The automatic switches; nil is off.
	Away       *Away       `yaml:"away,omitempty" json:"away,omitempty"`
	PowerCut   *PowerCut   `yaml:"power_cut,omitempty" json:"power_cut,omitempty"`
	LowBattery *LowBattery `yaml:"low_battery,omitempty" json:"low_battery,omitempty"`
	Network    []Network   `yaml:"network,omitempty" json:"network,omitempty"`
}

// DisplaySleep is the display sleep in minutes per power source; nil is the
// base, 0 is never.
type DisplaySleep struct {
	Power   *int `yaml:"power,omitempty" json:"power,omitempty"`
	Battery *int `yaml:"battery,omitempty" json:"battery,omitempty"`
}

// Claude is the Claude Code plugins a profile turns off or on. A plugin id is
// name@marketplace, or a bare name for the plugin of that name in every
// marketplace.
type Claude struct {
	DisablePlugins []string `yaml:"disable_plugins,omitempty" json:"disable_plugins,omitempty"`
	EnablePlugins  []string `yaml:"enable_plugins,omitempty" json:"enable_plugins,omitempty"`
}

// Away switches when the Mac is on battery and its cabled network adapter is
// gone: it was taken along.
type Away struct {
	// AdapterMAC is the cabled adapter's MAC address; empty is off.
	AdapterMAC string `yaml:"adapter_mac" json:"adapter_mac"`

	// SwitchTo is the profile to switch to; empty is fallback_profile.
	SwitchTo string `yaml:"switch_to" json:"switch_to"`

	// SwitchBack switches back once the Mac is on power with its adapter again.
	SwitchBack bool `yaml:"switch_back,omitempty" json:"switch_back,omitempty"`
}

// PowerCut keeps the Mac running on battery while the adapter is still there,
// then sleeps it, waking it up now and then to check whether the power is back.
type PowerCut struct {
	MaxMinutes        int `yaml:"max_minutes" json:"max_minutes"`
	MinBatteryPercent int `yaml:"min_battery_percent" json:"min_battery_percent"`
	WakeEveryMinutes  int `yaml:"wake_every_minutes" json:"wake_every_minutes"`

	// InUseMinutes is how long a Mac with its lid open counts as in use after
	// the last sign of it; nil is defaultInUseMinutes, which normalize fills in.
	InUseMinutes *int `yaml:"in_use_minutes" json:"in_use_minutes"`
}

// defaultInUseMinutes is the in_use_minutes of a power_cut without one, also in
// a profile the defaults don't have.
const defaultInUseMinutes = 5

// InUse is InUseMinutes as a duration.
func (p *PowerCut) InUse() time.Duration {
	minutes := defaultInUseMinutes
	if p.InUseMinutes != nil {
		minutes = *p.InUseMinutes
	}

	return time.Duration(minutes) * time.Minute
}

// LowBattery switches when the battery runs low.
type LowBattery struct {
	MinBatteryPercent int `yaml:"min_battery_percent" json:"min_battery_percent"`

	// SwitchTo is the profile to switch to; empty is fallback_profile.
	SwitchTo string `yaml:"switch_to" json:"switch_to"`

	// SwitchBack switches back once the Mac is on power again.
	SwitchBack bool `yaml:"switch_back,omitempty" json:"switch_back,omitempty"`
}

// Network switches when the Mac joins a network, recognised by its router's
// MAC address.
type Network struct {
	GatewayMAC string `yaml:"gateway_mac" json:"gateway_mac"`

	// SwitchTo is the profile to switch to; empty is fallback_profile.
	SwitchTo string `yaml:"switch_to" json:"switch_to"`
}

// Settings is the part of a profile that `use` applies: what its Hash covers.
// The description and the automatic switches don't change the Mac's settings,
// so editing them doesn't make a profile "changed".
type Settings struct {
	IdleSleep           IdleSleep    `json:"idle_sleep"`
	LidClosed           LidClosed    `json:"lid_closed"`
	DisplaySleepMinutes DisplaySleep `json:"display_sleep_minutes"`
	SSH                 *bool        `json:"ssh,omitempty"`
	Claude              Claude       `json:"claude"`
}

// Settings returns the settings the profile applies.
func (p *Profile) Settings() Settings {
	return Settings{
		IdleSleep:           p.IdleSleep,
		LidClosed:           p.LidClosed,
		DisplaySleepMinutes: p.DisplaySleepMinutes,
		SSH:                 p.SSH,
		Claude:              p.Claude,
	}
}

// Hash identifies the settings, so a profile that changed after it was applied
// can be told apart. The order of the plugin lists doesn't count.
func (s Settings) Hash() string {
	s.Claude = Claude{DisablePlugins: sorted(s.Claude.DisablePlugins), EnablePlugins: sorted(s.Claude.EnablePlugins)}

	data, err := json.Marshal(s)
	if err != nil {
		panic("config: marshal the settings: " + err.Error())
	}

	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:8])
}

// Hash is the hash of the profile's Settings.
func (p *Profile) Hash() string { return p.Settings().Hash() }

// normalize fills the defaults of the enumerations, so "" and "base" are one
// value, and of in_use_minutes. An empty plugin list is nil.
func (p *Profile) normalize() {
	if p.IdleSleep == "" {
		p.IdleSleep = IdleSleepBase
	}

	if p.LidClosed == "" {
		p.LidClosed = LidClosedBase
	}

	if len(p.Claude.DisablePlugins) == 0 {
		p.Claude.DisablePlugins = nil
	}

	if len(p.Claude.EnablePlugins) == 0 {
		p.Claude.EnablePlugins = nil
	}

	if p.Away != nil {
		p.Away.AdapterMAC = strings.ToLower(p.Away.AdapterMAC)
	}

	if p.PowerCut != nil && p.PowerCut.InUseMinutes == nil {
		p.PowerCut.InUseMinutes = new(defaultInUseMinutes)
	}

	for i := range p.Network {
		p.Network[i].GatewayMAC = strings.ToLower(p.Network[i].GatewayMAC)
	}
}

func sorted(s []string) []string {
	if len(s) == 0 {
		return nil
	}

	s = slices.Clone(s)
	slices.Sort(s)

	return s
}

// Default is the Config before a file has said anything: Parse decodes over it.
// Every call returns new profiles, so a caller can change them.
func Default() Config {
	cfg := Config{
		FallbackProfile: "laptop",
		Watch:           Watch{IntervalSeconds: 30, AwayChecks: 2},
		Profiles: map[string]*Profile{
			"server": {
				Description:         "At home on ethernet and power, reachable from anywhere",
				IdleSleep:           IdleSleepNever,
				LidClosed:           LidClosedAwake,
				DisplaySleepMinutes: DisplaySleep{Power: new(5), Battery: new(5)},
				SSH:                 new(true),
				Claude:              Claude{DisablePlugins: []string{"crit"}},
				Away:                &Away{SwitchTo: "laptop"},
				PowerCut:            &PowerCut{MaxMinutes: 240, MinBatteryPercent: 20, WakeEveryMinutes: 30},
			},
			"hybrid": {
				Description: "At the office, controllable from your phone",
				IdleSleep:   IdleSleepNever,
				LidClosed:   LidClosedAwakeOnPower,
				SSH:         new(true),
				LowBattery:  &LowBattery{MinBatteryPercent: 20, SwitchTo: "laptop"},
			},
			"laptop": {
				Description: "The power settings this Mac had before sam",
			},
		},
	}

	for _, p := range cfg.Profiles {
		p.normalize()
	}

	return cfg
}

// Names returns the profile names, sorted.
func (c Config) Names() []string {
	names := make([]string, 0, len(c.Profiles))
	for name := range c.Profiles {
		names = append(names, name)
	}

	slices.Sort(names)

	return names
}
