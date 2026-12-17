---
title: Herdr mod
weight: 7
---

[Herdr](https://herdr.dev) runs terminals and coding agents. The `agentic-mode` mod shows the active profile at the
bottom of the window and switches profiles from there, next to the agents it affects.

## What it shows

A bar at the bottom of the window:

- **The active profile**, `sam: server`, with a green dot, or a red one when the live settings differ from it.
- **A warning when the live settings differ** from the active profile: `2 settings differ: sam status`.
- **A warning when Claude Code sessions from before the last switch are still running**: they keep the plugins they
  started with until `/reload-plugins` or a restart. The mod finds when each Claude agent's session started from its
  process, so it can't tell a session that ran `/reload-plugins`.
- The first warning of `sam status`, such as a missing `adapter_mac`.

It checks every 30 seconds while the window is visible, and right after a switch.

## Switching

- **The command palette** has an entry per profile, "Profile: server" and so on, added ones included: the mod
  rewrites its `palette` in its `mod.json` from `sam profiles --json` when the profiles change.
- **A click on the profile** opens a menu of the profiles with their descriptions.

Both run `specs-agentic-mode use <profile>` and show the result as a notification. When `sam use` refuses, because
of a change made by hand or because it runs over SSH, the notification says why; switch from a terminal with
`--force` when you mean it.

## Install

The mod is in the repository, in [`herdr/agentic-mode/`](https://github.com/specsnl/specs-agentic-mode/tree/main/herdr/agentic-mode).
Copy that folder into Herdr's mods under the same name, since the palette commands use it, and check it:

```sh
git clone https://github.com/specsnl/specs-agentic-mode
cp -R specs-agentic-mode/herdr/agentic-mode ~/.config/herdr-app/mods/agentic-mode
herdr-app check ~/.config/herdr-app/mods/agentic-mode
```

Herdr docks it at the bottom of the shown layout the first time it sees the folder. It needs `specs-agentic-mode` on
the `PATH` of your login shell, as Homebrew puts it.

The mod runs programs: `specs-agentic-mode`, `hc get` and `ps`, and it writes its own `mod.json`. It reads no other
files and reaches no network.
