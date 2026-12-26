---
title: Herdr mod
weight: 7
---

[Herdr](https://herdr.dev) runs terminals and coding agents. The `agentic-mode` mod shows the active profile at the
bottom of the window and switches profiles from there, next to the agents it affects.

## What it shows

A bar at the bottom of the window:

- **The active profile**, `sam: server`, with a green dot, or a red one when the live settings differ from it.
  Without an active profile it says what to do: `sam: run sam install` before the first `sam install`, and
  `sam: no profile` until the first switch. `sam: not available` means it can't run `specs-agentic-mode`; the
  error follows it.
- **The switch in progress**, `sam: switching to laptop…`, until `sam use` is done.
- **A warning when the live settings differ** from the active profile: `2 settings differ: sam status`.
- **A mark when Claude Code sessions still run with the plugins from before a switch**: `sam: laptop · ↻ 1`, in dim
  text. They keep the plugins they started with until `/reload-plugins` or a restart; hover the mark, or open the
  menu, for the full sentence. It only shows after a switch that changed the Claude Code plugins, so not for profiles
  that leave them to your own settings, and it only counts sessions on this Mac. Using the active profile again after
  changing its plugins in the config counts as such a switch, unless it happened while Herdr was closed; a session
  started shortly before it can be missed. The mod finds when each Claude agent's session started from
  its process, so it can't tell a session that ran `/reload-plugins`.
- The first warning of `sam status`, such as a missing `adapter_mac`.
- **The machine you're looking at**, when the focused terminal runs on another machine added to Herdr (`hc machine
  add`): `mcmac: server`, next to this Mac's own profile, with the same dot and the same warning when its settings
  differ. It follows the focus, and goes away on a terminal of this Mac. `mcmac: sam not available` means the mod
  can't run `specs-agentic-mode` there, because it isn't installed or the machine can't be reached; hover it for the
  error.

It checks every 30 seconds while the window is visible, and right after a switch. The other machine is also checked
when you move to one of its terminals.

## Switching

- **The command palette** has an entry per profile, "Profile: server" and so on, added ones included: the mod
  rewrites its `palette` in its `mod.json` from `sam profiles --json` when the profiles change.
- **A click on the profile** opens a menu of the profiles with their descriptions, above the bar.
- **`agentic-mode.menu`** opens that menu from a key, for example `"ctrl-alt-p": "agentic-mode.menu"` in
  `keys.json`'s `global` section.

All of them run `specs-agentic-mode use <profile>` from the bar and show the result as a notification; the bar
shows the new profile as soon as `sam use` is done. When `sam use` refuses, because
of a change made by hand or because it runs over SSH, the notification says why; switch from a terminal with
`--force` when you mean it.

They switch this Mac only. Switch another machine from a terminal on it.

> [!WARNING]
> In a Herdr terminal, `sam` can't tell that you're on another machine, so it doesn't refuse a switch that cuts you off.
> A profile that lets the Mac sleep or turns SSH off can make it unreachable until someone is at it.

## Install

The mod is in the repository, in [`herdr/agentic-mode/`](https://github.com/specsnl/specs-agentic-mode/tree/main/herdr/agentic-mode).
Install it from a checkout, with [Task](https://taskfile.dev):

```sh
git clone https://github.com/specsnl/specs-agentic-mode
cd specs-agentic-mode
task mod:install
```

This checks the mod and copies it to `mods/agentic-mode` in Herdr's folder, `~/.config/herdr-app` or
`$HERDR_APP_HOME`. It installs nothing when the mod is broken.

Herdr docks the bar at the bottom of the shown layout the first time it sees the mod. After that the layout decides: when
you deleted the bar from it, installing again doesn't bring it back. Then add this block to the `children` of a column in
your layout, in `~/.config/herdr-app/layouts/`:

```json
{ "id": "agentic-mode", "type": "block", "size": { "px": 26 }, "content": { "mod": "agentic-mode" } }
```

The mod needs `specs-agentic-mode` on the `PATH` of your login shell, as Homebrew puts it.

To show another machine, that machine needs `specs-agentic-mode` on the `PATH` of its login shell too.

The mod runs programs: `specs-agentic-mode`, `hc get` and `ps`, and it writes its own `mod.json`. It reads no other
files. The only thing it runs on another machine is `specs-agentic-mode status --json`, through Herdr's own
connection; it reaches no other network.

## Update

```sh
git pull
task mod:install
```

This makes the installed mod the same as the one in the checkout. Herdr reloads it right away, without a restart, also
when nothing changed. If the new version doesn't load, the old one keeps running and `herdr-app status` shows why.

## Remove

```sh
task mod:remove
```

This removes `mods/agentic-mode` from Herdr's folder and nothing else. The bar's block stays in your layout: delete the
one with `"mod": "agentic-mode"` there, or leave it when you'll install the mod again. If you gave the menu a key, it's
still in `keys.json`.
