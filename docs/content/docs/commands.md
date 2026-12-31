---
title: Commands
weight: 9
---

`specs-agentic-mode` and `sam` are the same binary. Every command except `version`, `completion`, `config` and `help` first
compares the live settings with the active profile and prints the differences on stderr; see
[Changes made by hand]({{< ref "changes-made-by-hand.md" >}}).

| Command                          | Does                                                                                                                             |
|----------------------------------|----------------------------------------------------------------------------------------------------------------------------------|
| `sam install`                    | Saves the base, installs the root helper, its sudoers rule and the watcher's launchd agent                                       |
| `sam use <profile>`              | Switches to a profile                                                                                                            |
| `sam profiles`                   | Lists the profiles; the active one is marked with `*`                                                                            |
| `sam status`                     | The active profile, the live settings, the network's router, the helper, the watcher, the automatic switches and the differences |
| `sam base save`                  | Takes changes made by hand into the base                                                                                         |
| `sam watch`                      | Run by launchd: switches automatically; see [Automatic switches]({{< ref "automatic-switches.md" >}})                            |
| `sam uninstall`                  | Restores the base and removes everything `install` added                                                                         |
| `sam config init`                | Writes the config file, with this Mac's cabled network adapter; see [Configuration]({{< ref "configuration.md" >}})              |
| `sam config show`                | The config sam uses: the file merged with the defaults                                                                           |
| `sam config path`                | Where the config file is, or goes                                                                                                |
| `sam completion bash\|zsh\|fish` | Shell completion for both names, including profile names                                                                         |
| `sam version`                    | The version                                                                                                                      |

## Flags

| Flag              | Of                                  | Does                                                                                         |
|-------------------|-------------------------------------|----------------------------------------------------------------------------------------------|
| `--force`         | `use`                               | Switches even when a change made by hand would be lost, or the SSH session cut off           |
| `--force`         | `uninstall`                         | Restores the base over SSH even when it turns SSH off                                        |
| `--force`         | `config init`                       | Overwrites the config file                                                                   |
| `--full`          | `config init`                       | Writes every key at its default, with what it does                                           |
| `--stdout`        | `config init`                       | Prints the config instead of writing the file, also when there is one                        |
| `--json`          | `profiles`, `status`, `config show` | JSON on stdout: `name`, `description` and `active` per profile; the whole status; the config |
| `--dont-prettify` | `version`                           | The bare version                                                                             |
| `--version`       | `sam`                               | The bare version                                                                             |
| `--debug`         | every command                       | Debug diagnostics on stderr                                                                  |

## `sam use` refuses

Without `--force`, `sam use` refuses:

- when a setting differs from the base, or from the active profile while switching to another one;
- over SSH (`SSH_CONNECTION` is set), when the profile turns SSH off, or would let the Mac sleep as it is now: the
  lid is closed and the profile lets it sleep with the lid closed, or the profile lets it sleep when idle;
- the same in a Herdr terminal, while anybody is connected to this Mac over SSH. `SSH_CONNECTION` isn't set there, and
  sam can't tell whose connection it is, so it also refuses when you're at the Mac: pass `--force` then.

## Exit codes

0 when the command did what it was asked, 1 when it failed, 130 after Ctrl-C and 143 after SIGTERM.
