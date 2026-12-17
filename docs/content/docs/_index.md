---
title: Documentation
cascade:
  type: docs
---

`specs-agentic-mode`, also installed as `sam`, switches a Mac between **profiles**. A profile sets the power
behaviour, SSH (Remote Login) and the Claude Code plugins:

- **`server`**: at home, on ethernet and power, never sleeping, reachable over a VPN;
- **`hybrid`**: at the office, awake on power so you can reach it from your phone;
- **`laptop`**: the power settings the Mac had before sam.

You can change these profiles or add your own. A setting changed by hand is reported, never silently overwritten.

| Page                                                          | Covers                                                                   |
|---------------------------------------------------------------|--------------------------------------------------------------------------|
| [Getting started]({{< ref "getting-started.md" >}})           | Install, `sam install`, the base, the first `sam use`                    |
| [Profiles]({{< ref "profiles.md" >}})                         | The three defaults, changing them, adding your own                       |
| [Configuration]({{< ref "configuration.md" >}})               | Every key, its values and default                                        |
| [Changes made by hand]({{< ref "changes-made-by-hand.md" >}}) | The warnings, and how to re-apply or keep a change                       |
| [Claude Code plugins]({{< ref "claude-code-plugins.md" >}})   | Which plugins a profile turns off, and switching back, also with chezmoi |
| [Automatic switches]({{< ref "automatic-switches.md" >}})     | Away, power cuts, low battery and the lid                                |
| [Herdr mod]({{< ref "herdr-mod.md" >}})                       | The profile in Herdr, and switching from its palette                     |
| [Running it at home]({{< ref "running-it-at-home.md" >}})     | A chezmoi setup, and what stays manual                                   |
| [Commands]({{< ref "commands.md" >}})                         | Every command and flag                                                   |
