---
title: Profiles
weight: 2
---

A profile only says what it changes; everything else comes from the [base]({{< ref "getting-started.md" >}}). The
config ships three.

## The defaults

| Setting                 | `server`                 | `hybrid`         | `laptop` |
|-------------------------|--------------------------|------------------|----------|
| `idle_sleep`            | `never`                  | `never`          | base     |
| `lid_closed`            | `awake`                  | `awake_on_power` | base     |
| `display_sleep_minutes` | 5 on power, 5 on battery | base             | base     |
| `ssh`                   | on                       | on               | base     |
| Claude Code plugins     | crit off                 | your own         | your own |
| Automatic switches      | `away`, `power_cut`      | `low_battery`    | none     |

### `server`

At home, cabled to the router and on power, reachable over a VPN. It never sleeps, not even with the lid closed,
and the display goes off after 5 minutes. SSH is on. crit, which opens a browser for a plan review that nobody at a
server answers, is off, so a coding agent's plan approval stays in the terminal.

Its automatic switches (from v0.2.0): `away` switches to `laptop` when the Mac runs on battery and its cabled network
adapter is gone, because it was taken along. That needs the adapter's MAC address; see
[Running it at home]({{< ref "running-it-at-home.md" >}}). `power_cut` keeps the Mac running on battery while the
adapter is still there, then sleeps it and wakes it up now and then to see whether the power is back.

### `hybrid`

At the office: you work at the Mac, and when you walk away you control it from your phone. It never idles to sleep,
and stays awake with the lid closed on power only: closing the lid on battery sleeps it as usual. SSH is on. crit
stays on, since someone usually sits at the Mac. Below 20% battery it switches to `laptop` (from v0.2.0).

### `laptop`

The base: the power settings this Mac had before sam, sleeping when idle or closed.

## Changing a profile

Put what you want to change in `~/.config/specs-agentic-mode/specs-agentic-mode.yml`. The file is merged with the
defaults per profile and key by key, so this changes the display sleep of `server` and keeps the rest:

```yaml
profiles:
  server:
    display_sleep_minutes: { power: 10 }
```

Set a key to `null` to turn it off, e.g. `power_cut: null`. Then `sam use server` applies it; until you do, every
command warns that profile `server` has changed.

## Adding a profile

A profile you add starts empty, as the base, and sets what you give it:

```yaml
profiles:
  presenting:
    description: Giving a talk; the screen stays on
    idle_sleep: never_on_power
    display_sleep_minutes: { power: 0, battery: 30 }
```

A profile name is lowercase letters, digits and dashes, starting with a letter. `sam profiles` and the completion of
`sam use` pick it up. Every key is in [Configuration]({{< ref "configuration.md" >}}).
