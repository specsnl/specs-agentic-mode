---
title: Configuration
weight: 3
---

The config is `$XDG_CONFIG_HOME/specs-agentic-mode/specs-agentic-mode.yml`, `~/.config/specs-agentic-mode/` by
default, also on macOS; `.yaml` works too. sam doesn't look in the working directory: the settings are per Mac, and
the watcher runs from `/`.

The watcher uses the `XDG_CONFIG_HOME`, `XDG_STATE_HOME` and `CLAUDE_CONFIG_DIR` of the shell that ran `sam install`,
since launchd doesn't pass on your shell's environment. Run `sam install` again after changing one of them. Move the
`specs-agentic-mode` directory along first when you change an `XDG_` one: without it sam finds no config, or no saved
base.

Without a file the defaults below apply. A file is merged with them per profile and key by key; a profile the
defaults don't have starts empty, which is the base. An unknown key is an error, with its line, so a typo never
passes as a setting that does nothing. Every command reads the file, so a mistake shows up on the next one.

## Write it: `sam config`

| Command                  | Does                                                                                                             |
|--------------------------|------------------------------------------------------------------------------------------------------------------|
| `sam config init`        | Writes the file with only `server`'s `away.adapter_mac`, set to the cabled network adapter that is connected now |
| `sam config init --full` | Writes every key at its default instead, with what it does and which values it takes: the file below             |
| `sam config show`        | Prints the config sam uses, the file merged with the defaults; `--json` as JSON                                  |
| `sam config path`        | Prints where the file is, or goes                                                                                |

`init` leaves an existing file alone; `--force` overwrites it. With `--stdout` it prints the config instead of writing
the file, also when there is one, and the notes go to stderr. It takes the adapter from `networksetup
-listallhardwareports`, without Wi-Fi, Bluetooth, Thunderbolt, bridges and virtual adapters, and with a link in
`ifconfig`. With none or more than one, `adapter_mac` stays empty, and a comment in the file lists the adapters.

In `sam config show`, a comment says what `base` is on this Mac, once `sam install` has saved it:

```yaml
  laptop:
    description: The power settings this Mac had before sam
    idle_sleep: base # sleeps after 1 minute
    lid_closed: base # sleeps
```

The output is a valid config, so you can copy from it. `--json` leaves the comments out.

## The defaults

```yaml
# The specs-agentic-mode config, with every key at its default. A key left out
# keeps its default, so the file only needs what differs from it; `sam config
# show` prints the result.

# Where an automatic switch without a switch_to goes, and the active profile
# after `sam install`.
fallback_profile: laptop

# How often the watcher checks the Mac, besides on every power source change:
# every interval_seconds (5 to 600); a shorter interval runs pmset, ioreg and
# ifconfig more often. away switches once away_checks checks in a row (1 to 10)
# find the Mac on battery without its adapter. Those count interval_seconds
# apart, so with 2 a quick replug doesn't switch.
watch:
  interval_seconds: 30
  away_checks: 2

# A profile name is lowercase letters, digits and dashes, starting with a
# letter. A profile the defaults don't have starts empty: the base, the Mac's
# own settings that `sam install` saved. Every key works in every profile.
profiles:
  server:
    # Shown by `sam profiles` and `sam status`.
    description: At home on ethernet and power, reachable from anywhere
    # base; never; never_on_power (battery keeps the base's).
    idle_sleep: never
    # base; awake; awake_on_power; awake_on_power_with_display, macOS's own
    # clamshell mode: awake on power with an external display.
    lid_closed: awake
    # 0 (never) to 1440 per power source; one left out is the base's.
    display_sleep_minutes:
      power: 5
      battery: 5
    # Remote Login: true or false; left out is the base's.
    ssh: true
    # Claude Code plugins: name@marketplace, or a bare name for that plugin in
    # every marketplace it's installed from.
    claude:
      disable_plugins: [crit]
      # enable_plugins: []
    # On battery, with the cabled adapter gone watch.away_checks times in a
    # row: the Mac was taken along, so switch to switch_to. null turns an
    # automatic switch off.
    away:
      # The cabled adapter's MAC address; empty turns away off.
      adapter_mac: ""
      # Another profile; left out, fallback_profile.
      switch_to: laptop
      # Switch back once the Mac is on power with its adapter again.
      switch_back: false
    # On battery with the adapter still there: keep running, and sleep after
    # max_minutes (1 to 10080) or below min_battery_percent (1 to 99), waking
    # up every wake_every_minutes (1 to 1440) to check for power. It stays
    # awake while somebody uses it: the lid is open or there is an external
    # screen, and there was input in the last in_use_minutes (1 to 60). Opening
    # the lid counts as input.
    power_cut:
      max_minutes: 240
      min_battery_percent: 20
      wake_every_minutes: 30
      in_use_minutes: 5

  hybrid:
    description: At the office, controllable from your phone
    idle_sleep: never
    lid_closed: awake_on_power
    ssh: true
    # On battery, below min_battery_percent (1 to 99): switch to switch_to,
    # another profile; left out, fallback_profile.
    low_battery:
      min_battery_percent: 20
      switch_to: laptop
      # Switch back once the Mac is on power again.
      switch_back: false

  laptop:
    description: The power settings this Mac had before sam
    # On joining a network, recognised by its router's MAC address (`sam
    # status` shows it): switch to switch_to, another profile; left out,
    # fallback_profile. List as many networks as you like.
    # network:
    #   - switch_to: hybrid
    #     gateway_mac: "00:00:5e:00:53:01"
```

## Keys

| Key                      | Values                                                                                                                           | Default                                                                                                |
|--------------------------|----------------------------------------------------------------------------------------------------------------------------------|--------------------------------------------------------------------------------------------------------|
| `fallback_profile`       | a profile name                                                                                                                   | `laptop`: the active profile after `install`, and where an automatic switch without a `switch_to` goes |
| `watch.interval_seconds` | 5 to 600: seconds between the watcher's checks, besides one on every power source change                                         | `30`                                                                                                   |
| `watch.away_checks`      | 1 to 10: checks in a row, `interval_seconds` apart, that must find the Mac on battery without its adapter before `away` switches | `2`                                                                                                    |
| `profiles`               | profile names, each with the keys below                                                                                          | `server`, `hybrid` and `laptop`                                                                        |

Per profile; every key is optional, and a key left out is the base:

| Key                               | Values                                                                                          | Default                     |
|-----------------------------------|-------------------------------------------------------------------------------------------------|-----------------------------|
| `description`                     | text, shown by `sam profiles` and `sam status`                                                  | empty                       |
| `idle_sleep`                      | `base`; `never`; `never_on_power` (battery keeps the base's)                                    | `base`                      |
| `lid_closed`                      | `base`; `awake`; `awake_on_power`; `awake_on_power_with_display`                                | `base`                      |
| `display_sleep_minutes`           | `power` and `battery`, each 0 (never) to 1440, each optional                                    | the base                    |
| `ssh`                             | `true`, `false`                                                                                 | the base                    |
| `claude.disable_plugins`          | plugin ids to turn off                                                                          | none                        |
| `claude.enable_plugins`           | plugin ids to turn on                                                                           | none                        |
| `away.adapter_mac`                | the cabled network adapter's MAC address, `aa:bb:cc:dd:ee:ff`; empty is off                     | empty                       |
| `away.switch_to`                  | another profile                                                                                 | `fallback_profile`          |
| `away.switch_back`                | `true` to switch back once the Mac is on power with its adapter again                           | `false`                     |
| `power_cut.max_minutes`           | 1 to 10080                                                                                      | required with `power_cut`   |
| `power_cut.min_battery_percent`   | 1 to 99                                                                                         | required with `power_cut`   |
| `power_cut.wake_every_minutes`    | 1 to 1440                                                                                       | required with `power_cut`   |
| `power_cut.in_use_minutes`        | 1 to 60: how long the Mac counts as in use after the last sign of it                            | `5`                         |
| `low_battery.min_battery_percent` | 1 to 99                                                                                         | required with `low_battery` |
| `low_battery.switch_to`           | another profile                                                                                 | `fallback_profile`          |
| `low_battery.switch_back`         | `true` to switch back once the Mac is on power again                                            | `false`                     |
| `network`                         | a list of networks, each `gateway_mac` and `switch_to`; the same `gateway_mac` once per profile | none                        |
| `network[].gateway_mac`           | the router's MAC address, as `sam status` shows it                                              | required with a network     |
| `network[].switch_to`             | another profile                                                                                 | `fallback_profile`          |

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
`null` turns off a default one. A `switch_to` must name another profile; left out, the switch goes to
`fallback_profile`, which then mustn't be the profile itself. The defaults name `laptop` themselves, so changing
`fallback_profile` doesn't move them.

## Validation

Besides unknown keys, sam rejects a profile name that isn't lowercase letters, digits and dashes starting with a
letter, a `fallback_profile` or `switch_to` that isn't a profile, a switch that would go to its own profile, a plugin id in both lists, an invalid MAC address,
and minutes, seconds, check counts or percentages out of range. It reports every problem at once.

It also rejects `away` and `low_battery` switches that go in a circle, directly or over more profiles, with the names
of the profiles:

```yaml
profiles:
  hybrid:
    low_battery: { min_battery_percent: 20, switch_to: laptop }
  laptop:
    low_battery: { min_battery_percent: 10, switch_to: hybrid } # below 10%, back and forth at every check
```

Different percentages don't help: below the lowest one, every `low_battery` in the circle switches. A chain that ends
in a profile without a switch is fine. So is a circle with an `away` without `adapter_mac`, which never switches, or
one that would need the battery both below and above a percentage. `network` switches can go in both directions, since
they only switch on joining a network.
