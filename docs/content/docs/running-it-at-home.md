---
title: Running it at home
weight: 7
---

A Mac that serves as an always-on machine at home, and goes along as a laptop, needs a few things sam can't do for
it. This page has a [chezmoi](https://www.chezmoi.io/) setup for the config, and the manual steps.

## The config with chezmoi

The `away` switch needs the MAC address of the cabled adapter the Mac uses at home, and only that Mac should have
it. With chezmoi, keep the config as a template and fill it in by hostname:

`~/.local/share/chezmoi/dot_config/specs-agentic-mode/specs-agentic-mode.yml.tmpl`:

```yaml
profiles:
  server:
    display_sleep_minutes: { power: 10 }
{{- if eq .chezmoi.hostname "home-mac" }}
    away:
      adapter_mac: "aa:bb:cc:dd:ee:ff"
{{- end }}
```

Replace `home-mac` with the Mac's hostname (`chezmoi execute-template '{{ .chezmoi.hostname }}'` prints it) and the
address with the adapter's. `networksetup -listallhardwareports` lists the adapters with their "Ethernet Address";
plug the adapter in first. Every other Mac gets the config without the address, so `away` stays off there, and
`sam status` warns about it only in `server`.

After `chezmoi apply`, every command warns that the profile changed; `sam use server` applies it.

If chezmoi also manages `~/.claude/settings.json`, make it a template too, so `chezmoi apply` keeps the plugins the
profile turned off: see [Claude Code plugins with chezmoi]({{< ref "claude-code-plugins.md#with-chezmoi" >}}).

## What stays manual

- **A VPN that comes back by itself.** Any VPN that reaches the Mac's SSH works: Tailscale, NetBird or another.
  Start its client at login, and turn key expiry off for this Mac in the VPN's admin console, so it stays
  reachable after a power cut or a restart without anyone logging in to the VPN again.
- **No unattended macOS updates.** An update that restarts the Mac stops at the FileVault password, where nobody can
  reach it. Turn off installing macOS updates automatically in System Settings → General → Software Update →
  Automatic updates, and install them when you're at the Mac, or over SSH as below.
- **Restarting remotely.** `sudo fdesetup authrestart` restarts once without asking for the FileVault password at
  startup, so the Mac comes back and reconnects to the VPN.
- **Remote Login for your user.** sam turns Remote Login on and off; who may log in stays as set in System Settings
  → General → Sharing → Remote Login.
