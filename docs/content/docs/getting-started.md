---
title: Getting started
weight: 1
---

## Install

sam runs on macOS, on Apple silicon and Intel Macs. Install it with Homebrew:

```sh
brew install specsnl/tap/specs-agentic-mode
```

The cask links the binary twice, as `specs-agentic-mode` and as `sam`, and installs the bash, zsh and fish
completions for both names; see [Homebrew's shell completion guide](https://docs.brew.sh/Shell-Completion) if your
shell doesn't pick them up. `specsnl/tap/specs-agentic-mode@rc` tracks the newest tag, release candidates included.

## Set it up once: `sam install`

```sh
sam install
```

Run it as your own user; `sudo` asks for your password once. It:

1. **Saves the base**: this Mac's own power settings, per power source (`sleep`, `standby`, `disksleep`, `powernap`
   and `displaysleep`), `disablesleep`, and whether SSH is on, in `~/.local/state/specs-agentic-mode/base.json`.
   Every profile builds on the base: a setting a profile leaves out comes from it, so the `laptop` profile, which
   sets nothing, is the Mac exactly as it was.
2. **Installs a small root helper** in `/usr/local/libexec/specs-agentic-mode-helper` and a sudoers rule,
   `/etc/sudoers.d/specs-agentic-mode`, that lets you run that helper, and nothing else, without a password. The
   helper only accepts the few `pmset` settings sam changes, Remote Login on or off, and the sleep and wake-up
   commands. That's how sam switches from Herdr or from a launchd agent, where nobody types a password.
3. **Starts the watcher's launchd agent**, `~/Library/LaunchAgents/nl.specs.agentic-mode.watch.plist`, which
   switches automatically; see [Automatic switches]({{< ref "automatic-switches.md" >}}). It gets the
   `XDG_CONFIG_HOME`, `XDG_STATE_HOME` and `CLAUDE_CONFIG_DIR` of your shell, so run `sam install` again after
   changing one of them.
4. Makes `fallback_profile` (`laptop` by default) the active profile.
5. Checks that the watcher runs, and warns when it doesn't after a few seconds, or when it isn't the only one.

`sam install` refuses when the Mac already looks like a server: idle sleep and lid-closed sleep both off. The base
has to be the Mac's own settings, so set them back first. It never overwrites a saved base, so you can run it again.

## Upgrade

```sh
brew upgrade specsnl/tap/specs-agentic-mode
sam status
```

The watcher notices the new version and restarts itself after two checks, within about a minute; `watch.log` has the
version it runs. Until then `sam status` warns that the watcher runs another version. Run `sam install` again:

- when `sam status` says the helper is older than this sam;
- once after an upgrade from 0.1, whose watcher doesn't restart itself.

## Write the config: `sam config init`

```sh
sam config init
```

Run it with the network cable plugged in. It writes `~/.config/specs-agentic-mode/specs-agentic-mode.yml` with one
setting: the cabled network adapter's address, which tells `server` the Mac was taken along when the adapter is gone.
Every other setting keeps its default. `sam config init --full` writes them all, with what each one does. To
see the config without writing the file, add `--stdout`. See [Configuration]({{< ref "configuration.md" >}}).

## Switch

```sh
sam profiles       # the profiles, the active one marked with *
sam use server     # switch
sam status         # the active profile, the live settings, and what differs
sam use laptop     # back to the base
```

`sam use` prints every change it makes. If the live settings differ from what the active profile expects, because
something was changed by hand, it refuses and says how to keep or undo the change; see
[Changes made by hand]({{< ref "changes-made-by-hand.md" >}}).

Over SSH, `sam use` also refuses a profile that would cut off your session: one that turns SSH off, or lets the Mac
sleep as it is now. In a Herdr terminal it does so while anybody is connected to the Mac over SSH. Pass `--force` when
you mean it.

## Uninstall

```sh
sam uninstall
brew uninstall specsnl/tap/specs-agentic-mode
```

`sam uninstall` restores the base, cancels the wake-ups sam scheduled, and removes the helper, the sudoers rule, the
launchd agent, its log in `~/Library/Logs/specs-agentic-mode` and the state. It restores from the base, never with
`pmset restoredefaults`, which would set the factory settings instead of yours.

It stops the watcher first. When something fails after that, a wrong password for example, sam starts the watcher
again; run `sam uninstall` again to finish.

It only stops the watcher that `sam install` started. When another one still runs, it warns with its process ID.

It refuses, and changes nothing, over SSH when the base has SSH off (`--force` skips this; in a Herdr terminal, any SSH
connection to the Mac counts), when the helper it needs to restore the base is missing, and when it can't read Claude
Code's `settings.json` to put the plugins back.
