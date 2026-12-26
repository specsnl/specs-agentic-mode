---
title: Claude Code plugins
weight: 5
---

Some Claude Code plugins need a person at the Mac. crit, for example, catches plan approval with a hook, opens a
browser and waits for the review: with nobody there, the agent waits. Whether that matters depends on the profile,
so a profile can turn plugins off, or on:

```yaml
profiles:
  server:
    claude:
      disable_plugins: [crit]
      enable_plugins: []
```

A plugin id is `name@marketplace`, or a bare `name` for that plugin in every marketplace it's installed from. sam
reads the installed plugins from `plugins/installed_plugins.json` in `$CLAUDE_CONFIG_DIR`, `~/.claude` by default.

## Where sam sets them

`sam use` sets the plugins in Claude Code's own settings, `~/.claude/settings.json` (in `$CLAUDE_CONFIG_DIR` when
that's set), as `enabledPlugins` entries:

```json
{
  "enabledPlugins": {
    "crit@<marketplace>": false
  }
}
```

Every way of starting Claude Code reads that file: the terminal, the desktop app, the IDE extensions, and agents
that other tools start. sam changes only the entries of the plugins the profile sets; the rest of the file, its
order and its indentation, stays as it is. Sessions that are already running pick the change up on
`/reload-plugins` or a restart; `sam use` says so when the plugins change.

A plugin also turned on in a project's `.claude/settings.json` stays on in that project: project settings rank above
your own. Turn it off there in the project's `.claude/settings.local.json`.

## Switching back

sam keeps each entry's value from before in `~/.local/state/specs-agentic-mode/claude-plugins.json`. Switching to a
profile that leaves the plugin alone puts that value back, and so does `sam uninstall`. That also goes for a value
that isn't `true` or `false`, such as a list of versions. `sam status` lists the plugins the active profile turned off
or on.

A plugin you turn back on (or off) yourself while a profile is active, with `/plugin` for example, shows as a
`claude-plugins` [difference]({{< ref "changes-made-by-hand.md" >}}), and stays your choice:

- `sam use` with the same profile sets it again, and keeps your value to put back later.
- A switch to a profile that leaves the plugin alone keeps your value.

So the plugins never stop a switch. When `settings.json` or `installed_plugins.json` isn't valid JSON, the switch
still happens but leaves the plugins as they are, and every command warns about the file until it's fixed. After
that, a plugin that isn't as the active profile sets it shows as a `claude-plugins` difference. So does one that the
profile leaves alone, but that an earlier profile turned off or on and you didn't change since:

```text
warning: claude-plugins is crit@my-market off, differs from profile laptop (crit@my-market on): `sam use laptop` restores it, or change the config
```

Run `sam use` with the active profile again to set the plugins and put the others back. The watcher shows a
notification for it, as for other differences. `sam uninstall` puts your values back without
`installed_plugins.json`.

## With chezmoi

When chezmoi manages `~/.claude/settings.json`, `chezmoi apply` would undo a switch, and `chezmoi re-add` would copy
sam's entries into your dotfiles. Make the file a template that reads sam's state instead, so your dotfiles keep
your own values and chezmoi writes what the active profile set:

```sh
chezmoi chattr +template ~/.claude/settings.json
chezmoi edit ~/.claude/settings.json
```

Read the state at the top, and use it for each plugin a profile sets, with your own value as the default:

```text
{{- $sam := dict -}}
{{- $state := joinPath (env "XDG_STATE_HOME" | default (joinPath .chezmoi.homeDir ".local/state")) "specs-agentic-mode/claude-plugins.json" -}}
{{- if stat $state }}{{ $sam = (include $state | fromJson).applied }}{{ end -}}
{
  "enabledPlugins": {
    "crit@my-market": {{ dig "crit@my-market" true $sam }},
    "review@my-market": true
  }
}
```

Replace `crit@my-market` with the plugin's id, as `/plugin` shows it. `chezmoi diff` then stays empty in every
profile. A plugin you change by hand while a profile is active goes back to the profile's value on the next
`chezmoi apply`.
