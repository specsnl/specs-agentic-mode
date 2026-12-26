---
title: Changes made by hand
weight: 4
---

Settings can change behind sam's back: in System Settings, with `pmset`, or by editing the config. A later switch
would silently undo such a change, so every command first compares the live settings with what the active profile
expects (the base plus the profile), and warns on stderr:

```text
warning: battery.displaysleep is 7, differs from the base (2): `sam base save` keeps it
warning: ssh is off, differs from profile hybrid (on): `sam use hybrid` restores it, or change the config
warning: profile hybrid has changed since it was applied: `sam use hybrid` applies it
```

`sam status` lists them too, and `sam status --json` has them under `differences`. The warnings go to stderr, so
`--json` output stays clean.

## The three kinds

| Warning                       | Means                                                  | To keep it                       | To undo it                  |
|-------------------------------|--------------------------------------------------------|----------------------------------|-----------------------------|
| differs from the base         | A setting the active profile doesn't set was changed   | `sam base save`                  | `sam use <profile> --force` |
| differs from profile `<name>` | A setting the active profile sets was changed          | change the profile in the config | `sam use <name>`            |
| profile `<name>` has changed  | The profile in the config changed after it was applied | `sam use <name>` applies it      | revert the config           |

The Claude Code plugins count too: a plugin the active profile turned off or on that you changed since shows as
`claude-plugins`, and so does one that a switch couldn't put back. It never stops a switch; see
[Claude Code plugins]({{< ref "claude-code-plugins.md" >}}).

## `sam base save`

Takes the live values of the settings the active profile doesn't set into the base, so the change is kept: every
profile that leaves the setting out gets it from now on, and `sam use laptop` restores it. For a setting the active
profile does set, it says to change the config instead.

## `sam use` refuses

`sam use` refuses to switch, unless `--force`:

- when a setting differs from the base: switching would undo the change;
- when a setting differs from the active profile and you switch to another one.

Using the active profile again is allowed: that's how you restore a setting that differs from it, and how you
apply a profile after changing it in the config.
