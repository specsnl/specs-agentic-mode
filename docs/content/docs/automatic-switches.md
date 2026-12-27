---
title: Automatic switches
weight: 6
---

`sam install` starts a launchd agent, `nl.specs.agentic-mode.watch`, that runs `sam watch` for as long as you're
logged in. It checks the Mac on every power source change and every `watch.interval_seconds` (30 by default), and
acts on the active profile:

| Setting                      | When                                                                                              | Does                                                                                                                         |
|------------------------------|---------------------------------------------------------------------------------------------------|------------------------------------------------------------------------------------------------------------------------------|
| `away`                       | on battery, and no interface has `adapter_mac`, `watch.away_checks` times in a row (2 by default) | switches to `switch_to`                                                                                                      |
| `power_cut`                  | on battery, and the adapter is still there                                                        | keeps running; after `max_minutes` or below `min_battery_percent`, sleeps unless somebody uses it, and wakes up now and then |
| `low_battery`                | on battery, below `min_battery_percent`                                                           | switches to `switch_to`                                                                                                      |
| `network`                    | the Mac joins a network in the list, told by its router's MAC address                             | switches to that network's `switch_to`                                                                                       |
| `lid_closed: awake_on_power` | at every check                                                                                    | `disablesleep` on with power, off on battery                                                                                 |

A switch without a `switch_to` goes to `fallback_profile`, `laptop` by default. What it does goes to
`~/Library/Logs/specs-agentic-mode/watch.log`. The log stays below 1 MB: the watcher drops the oldest lines, and
`sam uninstall` removes the directory.

Only one watcher acts at a time. When you start `sam watch` yourself while the one from `sam install` runs, it says
which process is the watcher and waits. It takes over when that one stops, and Ctrl-C stops it. This goes per user: it
doesn't stop the watcher of another user on the same Mac.

`sam status` shows the watcher that acts:

```text
Watcher:         running, version 0.2.0 (process 924)
```

`sam status --json` has it under `watcher`, with the other watchers in `others`. sam warns, but never stops a watcher
that `sam install` didn't start:

| Warning                       | What to do                                                                                 |
|-------------------------------|--------------------------------------------------------------------------------------------|
| your watcher doesn't run      | `sam install` starts it; `watch.log` can say why it stopped                                |
| 2 watchers run                | stop the one you started yourself, with Ctrl-C in its terminal or `kill` and its number    |
| … of another user             | both switch the same Mac: run `sam uninstall` as one user, then `sam install` as the other |
| runs version …, this sam is … | wait a minute after an upgrade; `sam install` when it stays                                |
| the version … is unknown      | it was still starting, or is from before 0.2: `sam install` replaces it when it stays      |

`launchctl print gui/$(id -u)/nl.specs.agentic-mode.watch` has the `pid` of the one `sam install` started.

The watcher reads the config at every check, so a changed `watch` section counts from the next check without a
restart. A shorter interval switches sooner, but runs `pmset`, `ioreg` and `ifconfig` more often.

A config the watcher can't use, for example with a misspelled key, doesn't stop the switches. The watcher goes on with
the last valid one, and shows one notification per new error. `sam status` and `watch.log` show the error, and the
check after you fix it uses the new config. A watcher that starts with such a config, at login or after an upgrade,
has no last valid one: it notifies you, and switches nothing until the config is fixed. It only ends a power cut from
before its start, once the power is back.

When the config no longer has the active profile, the watcher notifies you once, and switches nothing until the profile
is back or you `sam use` another one.

Checks count for `away_checks` only when they are `interval_seconds` apart, however many power events there are in
between. So with the default of 2, a Mac taken along switches within a minute, and a dock you unplug and plug back in
within 30 seconds doesn't switch. With `away_checks: 1`, a Mac caught on battery while you replug it can switch.
See [Configuration]({{< ref "configuration.md" >}}).

## `server` away from home

`away` and `power_cut` tell a Mac taken along from a power cut by the cabled network adapter: it stays plugged in at
home, router off or not, and goes when the Mac goes.

| Situation                                  | On battery | Adapter there | `server` does                   |
|--------------------------------------------|------------|---------------|---------------------------------|
| Power cut (the router is off too)          | yes        | yes (no link) | keeps running, then `power_cut` |
| Adapter unplugged at the desk, still on AC | no         | no            | nothing                         |
| Unplugged and taken along                  | yes        | no            | switches to `laptop`            |

Set `away.adapter_mac` to the adapter's address; see [Running it at home]({{< ref "running-it-at-home.md" >}}).
Without it, `away` does nothing, `sam status` warns, and any time on battery counts as a power cut.

## After a switch

The watcher shows a notification. When the lid is closed and the new profile lets the Mac sleep with the lid
closed, it sleeps the Mac at once: a Mac switched to `laptop` in a bag doesn't stay awake and heat up. The same goes
for `hybrid` going to battery with the lid closed.

An automatic switch doesn't wait for you to keep a change made by hand, the way `sam use` does: it switches like
`sam use --force`.

A `sam use` and the watcher never switch at the same time. The one that comes second waits for the first, for up to 30
seconds, and works from what that one left.

A switch or a call of the root helper that fails is logged, and tried again at the next check until it succeeds. The
notification comes once, after the switch.

## Switching back

An automatic switch only goes one way, unless it has `switch_back: true`. Then the watcher remembers, with the active
profile in the state directory, where it switched from and why, and switches back once the reason is gone:

| Switch        | Switches back when                                                                                     |
|---------------|--------------------------------------------------------------------------------------------------------|
| `away`        | the Mac is on power with `adapter_mac` again, `watch.away_checks` times in a row, counted the same way |
| `low_battery` | the Mac is on power again, whatever the battery                                                        |

```yaml
profiles:
  server:
    away:
      adapter_mac: "00:00:5e:00:53:01"
      switch_back: true
```

Power alone doesn't count after `away`: a Mac charging at the office is still away from home. A `sam use` by hand
drops the switch back, so the watcher never undoes a profile you chose. `sam status` shows a pending one, and it
survives a restart of the watcher. When the config no longer has the profile to switch back to, the watcher drops the
switch back and notifies you once; the active profile stays.

## Networks

macOS keeps the Wi-Fi name from programs without Location Services permission, so a network is told by its router:
the MAC address in the network signature macOS keeps for each network service, over Wi-Fi and over a cable alike.
`sam status` shows it for the network the Mac is on, and `sam config init` puts it in the file it writes, commented
out.

```yaml
profiles:
  laptop:
    network:
      - gateway_mac: "00:00:5e:00:53:01"   # the office
        switch_to: hybrid
      - gateway_mac: "00:00:5e:00:53:02"   # the other office
        switch_to: hybrid
      - gateway_mac: "00:00:5e:00:53:03"   # home
        switch_to: server
```

The watcher switches when the Mac joins a listed network: its router wasn't there at the previous check and is now.
So a `sam use` by hand while on that network sticks, and leaving and joining again switches again. Its first check
only notes the networks, so a restart of the watcher, or a login, doesn't switch. A VPN's service has no router
hardware address and is left out; the network's own service stays next to it, so its router still counts.

## Power cuts

A server should keep running through a short power cut, then save its battery, and be reachable again when the
power returns. If the battery runs flat, the Mac starts up again on power and stops at the FileVault password, where
nobody can reach it. So with `power_cut`:

1. The Mac keeps running on battery for `max_minutes`, or until the battery drops below `min_battery_percent`.
2. Then the watcher schedules a wake-up `wake_every_minutes` from now (`pmset schedule wake`, owned by
   `specs-agentic-mode`), turns lid-closed sleep back on, and sleeps the Mac. macOS has no "wake every N minutes",
   so the watcher chains single wake-ups.
3. On waking, with the power back: it applies the profile again, so the Mac stays awake, and cancels the pending
   wake-ups. The network and the VPN reconnect by themselves.
4. Still on battery: the next wake-up, and back to sleep.

It doesn't sleep a Mac somebody is using. With the lid open, that is when there was keyboard, mouse or trackpad input
in the last `in_use_minutes` (5 by default), or somebody opened the lid or woke the Mac. So opening the lid during a
power cut gives you that long, and the Mac stays awake for as long as you use it. Close the lid, or leave it open and
untouched for `in_use_minutes`, and it goes back to sleep, with a wake-up. A server can stand with its lid open, for
example to cool better. Set it higher when you often read along without touching the Mac.

With the lid closed, the Mac is in use when there is an external screen **and** there was input in the last
`in_use_minutes`. Input alone doesn't count, so a Mac you just closed and put in a bag sleeps. This matters when the
screen has power and doesn't charge the Mac. Once the power cut has put the closed Mac to sleep, open the lid to go on
working: on battery, macOS doesn't let a closed Mac wake up for a keyboard or mouse, also with a screen.

Only input at the Mac itself counts: over SSH the Mac sleeps all the same. When the watcher can't read the last input
or the screen, the Mac stays awake with its lid open and sleeps with its lid closed, and `watch.log` says why.

A `sam use` of another profile ends the power cut: the watcher cancels the wake-ups and leaves the Mac to that
profile. Taking the Mac along ends it too: without its adapter, `away` switches as usual, also after the Mac slept.
Turning `power_cut` off in the config applies the profile again without it.

The watcher saves the power cut in the state directory, so it survives a restart of the watcher or a logout: the next
one goes on with the same `max_minutes`, or ends the power cut when the power is back by then. The time the Mac was off
doesn't count: after a reboot on battery, a new power cut starts with the full `max_minutes`. Only one that already put
the Mac to sleep goes on after a reboot, so its wake-ups and lid-closed sleep don't stay behind.

A scheduled wake-up with the lid closed can be a short background wake in which the watcher doesn't get to run. If
your Mac doesn't come back from a power cut that way, use Wake for network access as well: `womp`, on by default on
power, lets another device at home wake the Mac once the router is back, for instance with a Wake-on-LAN packet
from the router or a computer that's always on.

`sam uninstall` cancels the wake-ups the watcher scheduled.
