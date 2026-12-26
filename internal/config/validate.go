package config

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var (
	profileName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	pluginID    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*(@[A-Za-z0-9][A-Za-z0-9._-]*)?$`)
	macAddress  = regexp.MustCompile(`^[0-9a-f]{2}(:[0-9a-f]{2}){5}$`)
)

// The bounds of the minutes and percentages: a day of display sleep, a week of
// power cut.
const (
	maxDisplayMinutes  = 24 * 60
	maxPowerCutMinutes = 7 * 24 * 60
	maxWakeMinutes     = 24 * 60
	maxInUseMinutes    = 60

	minIntervalSeconds = 5
	maxIntervalSeconds = 10 * 60
	maxAwayChecks      = 10
)

// Validate checks what the decoder can't: names, values out of range, and
// profiles that point at profiles that don't exist, or at each other in a
// circle. It reports every problem, not only the first.
func (c Config) Validate() error {
	var errs []error

	fail := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf(format, args...))
	}

	if len(c.Profiles) == 0 {
		fail("no profiles")
	}

	if _, ok := c.Profiles[c.FallbackProfile]; !ok {
		fail("fallback_profile: %q is not a profile", c.FallbackProfile)
	}

	if v := c.Watch.IntervalSeconds; v < minIntervalSeconds || v > maxIntervalSeconds {
		fail("watch.interval_seconds: %d is not between %d and %d", v, minIntervalSeconds, maxIntervalSeconds)
	}

	if v := c.Watch.AwayChecks; v < 1 || v > maxAwayChecks {
		fail("watch.away_checks: %d is not between 1 and %d", v, maxAwayChecks)
	}

	for _, name := range c.Names() {
		p := c.Profiles[name]
		at := func(key string) string { return "profiles." + name + "." + key }

		if !profileName.MatchString(name) {
			fail("profiles.%s: a profile name is lowercase letters, digits and dashes, starting with a letter", name)
		}

		if !slices.Contains(IdleSleeps, p.IdleSleep) {
			fail("%s: %q is not one of %v", at("idle_sleep"), p.IdleSleep, IdleSleeps)
		}

		if !slices.Contains(LidCloseds, p.LidClosed) {
			fail("%s: %q is not one of %v", at("lid_closed"), p.LidClosed, LidCloseds)
		}

		for _, d := range []struct {
			key     string
			minutes *int
		}{
			{"display_sleep_minutes.power", p.DisplaySleepMinutes.Power},
			{"display_sleep_minutes.battery", p.DisplaySleepMinutes.Battery},
		} {
			key, minutes := d.key, d.minutes
			if minutes != nil && (*minutes < 0 || *minutes > maxDisplayMinutes) {
				fail("%s: %d is not between 0 (never) and %d", at(key), *minutes, maxDisplayMinutes)
			}
		}

		c.validatePlugins(p, at, fail)
		c.validateSwitches(name, p, at, fail)
	}

	for _, circle := range c.circles() {
		fail("the automatic switches go in a circle: %s", circle)
	}

	if len(errs) == 0 {
		return nil
	}

	return fmt.Errorf("%w: %w", ErrInvalid, errors.Join(errs...))
}

// situation is a Mac on battery that stays as it is, as the watcher finds it at
// check after check.
type situation struct {
	batteryPercent int
	adapters       []string
}

// circles returns the circles of away and low_battery switches that repeat for
// as long as the Mac is in one situation, like "a (away), b (low_battery) and
// back to a". A network only switches on joining it, so it repeats nothing.
func (c Config) circles() []string {
	var found []string

	for _, s := range c.situations() {
		for _, start := range c.Names() {
			if circle := c.circle(start, s); circle != "" && !slices.Contains(found, circle) {
				found = append(found, circle)
			}
		}
	}

	return found
}

// situations are the ones in which another set of switches can be due: the
// battery flat or just not below a min_battery_percent, with none, one or all of
// the adapters there.
func (c Config) situations() []situation {
	percents := []int{0}
	adapters := [][]string{nil}

	var all []string

	for _, name := range c.Names() {
		p := c.Profiles[name]

		if p.LowBattery != nil && !slices.Contains(percents, p.LowBattery.MinBatteryPercent) {
			percents = append(percents, p.LowBattery.MinBatteryPercent)
		}

		if p.Away != nil && p.Away.AdapterMAC != "" && !slices.Contains(all, p.Away.AdapterMAC) {
			all = append(all, p.Away.AdapterMAC)
			adapters = append(adapters, []string{p.Away.AdapterMAC})
		}
	}

	adapters = append(adapters, all)

	var situations []situation

	for _, percent := range percents {
		for _, there := range adapters {
			situations = append(situations, situation{batteryPercent: percent, adapters: there})
		}
	}

	return situations
}

// circle follows the switches from start, and returns the circle they make, or
// "" when they end, or go round without coming back to start. It starts at the
// circle's first name, so each one is found once.
func (c Config) circle(start string, s situation) string {
	var steps []string

	for name := start; ; {
		key, to := c.switches(name, s)
		if to == "" || to < start || len(steps) == len(c.Profiles) {
			return ""
		}

		steps = append(steps, name+" ("+key+")")

		if to == start {
			return strings.Join(steps, ", ") + " and back to " + start
		}

		name = to
	}
}

// switches returns the switch the watcher makes from a profile in a situation,
// and where it goes; "" without one, or with one that validateSwitches rejects.
func (c Config) switches(name string, s situation) (key, to string) {
	p := c.Profiles[name]
	away := p.Away != nil && p.Away.AdapterMAC != "" && !slices.Contains(s.adapters, p.Away.AdapterMAC)
	low := p.LowBattery != nil && s.batteryPercent < p.LowBattery.MinBatteryPercent

	switch {
	// low_battery doesn't wait for away_checks, which start again after a switch.
	case low && (!away || c.Watch.AwayChecks > 1):
		key, to = "low_battery", p.LowBattery.SwitchTo
	case away:
		key, to = "away", p.Away.SwitchTo
	default:
		return "", ""
	}

	if to == "" {
		to = c.FallbackProfile
	}

	if _, ok := c.Profiles[to]; !ok || to == name {
		return "", ""
	}

	return key, to
}

func (c Config) validatePlugins(p *Profile, at func(string) string, fail func(string, ...any)) {
	seen := map[string]string{}

	for _, list := range []struct {
		key string
		ids []string
	}{
		{"claude.disable_plugins", p.Claude.DisablePlugins},
		{"claude.enable_plugins", p.Claude.EnablePlugins},
	} {
		key := list.key
		for _, id := range list.ids {
			if !pluginID.MatchString(id) {
				fail("%s: %q is not a plugin id: name@marketplace, or a bare name", at(key), id)
			}

			if other, ok := seen[id]; ok {
				fail("%s: %q is also in %s", at(key), id, other)
			}

			seen[id] = key
		}
	}
}

func (c Config) validateSwitches(name string, p *Profile, at func(string) string, fail func(string, ...any)) {
	switchTo := func(key, target string) {
		if target == "" {
			if c.FallbackProfile == name {
				fail("%s: missing, and fallback_profile, where a switch goes without one, is this profile", at(key))
			}

			return
		}

		if target == name {
			fail("%s: %q is this profile", at(key), target)
		} else if _, ok := c.Profiles[target]; !ok {
			fail("%s: %q is not a profile", at(key), target)
		}
	}

	percent := func(key string, v int) {
		if v < 1 || v > 99 {
			fail("%s: %d is not between 1 and 99", at(key), v)
		}
	}

	minutes := func(key string, v, maximum int) {
		if v < 1 || v > maximum {
			fail("%s: %d is not between 1 and %d", at(key), v, maximum)
		}
	}

	if a := p.Away; a != nil {
		if a.AdapterMAC != "" && !macAddress.MatchString(a.AdapterMAC) {
			fail("%s: %q is not a MAC address like 00:11:22:33:44:55", at("away.adapter_mac"), a.AdapterMAC)
		}

		switchTo("away.switch_to", a.SwitchTo)
	}

	if pc := p.PowerCut; pc != nil {
		minutes("power_cut.max_minutes", pc.MaxMinutes, maxPowerCutMinutes)
		percent("power_cut.min_battery_percent", pc.MinBatteryPercent)
		minutes("power_cut.wake_every_minutes", pc.WakeEveryMinutes, maxWakeMinutes)

		if v := pc.InUseMinutes; v != nil {
			minutes("power_cut.in_use_minutes", *v, maxInUseMinutes)
		}
	}

	if lb := p.LowBattery; lb != nil {
		percent("low_battery.min_battery_percent", lb.MinBatteryPercent)
		switchTo("low_battery.switch_to", lb.SwitchTo)
	}

	seen := map[string]int{}

	for i, n := range p.Network {
		key := fmt.Sprintf("network[%d]", i)

		if !macAddress.MatchString(n.GatewayMAC) {
			fail("%s: %q is not a MAC address like 00:11:22:33:44:55", at(key+".gateway_mac"), n.GatewayMAC)
		} else if j, ok := seen[n.GatewayMAC]; ok {
			fail("%s: %s is also network[%d]", at(key+".gateway_mac"), n.GatewayMAC, j)
		} else {
			seen[n.GatewayMAC] = i
		}

		switchTo(key+".switch_to", n.SwitchTo)
	}
}
