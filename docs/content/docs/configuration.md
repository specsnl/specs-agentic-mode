---
title: Configuration
weight: 3
---

The config is `$XDG_CONFIG_HOME/specs-agentic-mode/specs-agentic-mode.yml`, `~/.config/specs-agentic-mode/` by
default, also on macOS; `.yaml` works too. sam doesn't look in the working directory: the settings are per Mac, and
the watcher runs from `/`.

Without a file the defaults below apply. A file is merged with them per profile and key by key; a profile the
defaults don't have starts empty, which is the base. An unknown key is an error, with its line, so a typo never
passes as a setting that does nothing. Every command reads the file, so a mistake shows up on the next one.

## The defaults

```yaml
fallback_profile: laptop
profiles:
  server:
    description: At home on ethernet and power, reachable from anywhere
    idle_sleep: never
    lid_closed: awake
    display_sleep_minutes: { power: 5, battery: 5 }
    ssh: true
    claude:
      disable_plugins: [crit]
    away:
      adapter_mac: ""
      switch_to: laptop
    power_cut:
      max_minutes: 240
      min_battery_percent: 20
      wake_every_minutes: 30
  hybrid:
    description: At the office, controllable from your phone
    idle_sleep: never
    lid_closed: awake_on_power
    ssh: true
    low_battery:
      min_battery_percent: 20
      switch_to: laptop
  laptop:
    description: The power settings this Mac had before sam
```

## Keys

| Key                | Values                                  | Default                                                                                                 |
|--------------------|-----------------------------------------|---------------------------------------------------------------------------------------------------------|
| `fallback_profile` | a profile name                          | `laptop`: the active profile after `install`, and where automatic switches go unless they say otherwise |
| `profiles`         | profile names, each with the keys below | `server`, `hybrid` and `laptop`                                                                         |

Per profile; every key is optional, and a key left out is the base:

| Key                               | Values                                                                      | Default                     |
|-----------------------------------|-----------------------------------------------------------------------------|-----------------------------|
| `description`                     | text, shown by `sam profiles` and `sam status`                              | empty                       |
| `idle_sleep`                      | `base`; `never`; `never_on_power` (battery keeps the base's)                | `base`                      |
| `lid_closed`                      | `base`; `awake`; `awake_on_power`; `awake_on_power_with_display`            | `base`                      |
| `display_sleep_minutes`           | `power` and `battery`, each 0 (never) to 1440, each optional                | the base                    |
| `ssh`                             | `true`, `false`                                                             | the base                    |
| `claude.disable_plugins`          | plugin ids to turn off                                                      | none                        |
| `claude.enable_plugins`           | plugin ids to turn on                                                       | none                        |
| `away.adapter_mac`                | the cabled network adapter's MAC address, `aa:bb:cc:dd:ee:ff`; empty is off | empty                       |
| `away.switch_to`                  | a profile name                                                              | required with `away`        |
| `power_cut.max_minutes`           | 1 to 10080                                                                  | required with `power_cut`   |
| `power_cut.min_battery_percent`   | 1 to 99                                                                     | required with `power_cut`   |
| `power_cut.wake_every_minutes`    | 1 to 1440                                                                   | required with `power_cut`   |
| `low_battery.min_battery_percent` | 1 to 99                                                                     | required with `low_battery` |
| `low_battery.switch_to`           | a profile name                                                              | required with `low_battery` |

### `idle_sleep`

`never` sets `sleep`, `standby`, `disksleep` and `powernap` to 0 on both power sources; `never_on_power` does so on
power only.

### `lid_closed`

| Value                         | Does                                                                                                      |
|-------------------------------|-----------------------------------------------------------------------------------------------------------|
| `awake`                       | `pmset disablesleep 1`: awake with the lid closed, on power and on battery                                |
| `awake_on_power`              | `disablesleep 1` on power, `0` on battery; the watcher follows the power source                           |
| `awake_on_power_with_display` | `disablesleep 0`: macOS's own clamshell mode, awake with the lid closed on power with an external display |

### Plugin ids

`name@marketplace`, as in Claude Code's `/plugin`, or a bare `name` for that plugin in every marketplace it's
installed from. See [Claude Code plugins]({{< ref "claude-code-plugins.md" >}}).

### The automatic switches

`away`, `power_cut` and `low_battery` are read by the watcher; see
[Automatic switches]({{< ref "automatic-switches.md" >}}). Missing is off, and
`null` turns off a default one. A `switch_to` must name another profile.

## Validation

Besides unknown keys, sam rejects a profile name that isn't lowercase letters, digits and dashes starting with a
letter, a `fallback_profile` or `switch_to` that isn't a profile, a plugin id in both lists, an invalid MAC address,
and minutes or percentages out of range. It reports every problem at once.
