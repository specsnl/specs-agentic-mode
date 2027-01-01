# specs-agentic-mode design

The plan: goals, decisions, the CLI, and the package structure. Keep it in step as decisions change.

## Goals

A Mac can double as an always-on machine for coding agents, and the same Mac is also a normal laptop.
`specs-agentic-mode`, also installed as `sam`, switches it between **profiles**. A profile sets the power behaviour,
SSH (Remote Login), the Claude Code plugins and when to switch automatically. The config ships three:

| Profile  | Where                       | What it does                                                                         |
|----------|-----------------------------|--------------------------------------------------------------------------------------|
| `server` | At home, on ethernet, power | Never sleeps, not even with the lid closed; SSH on; crit off; rides out a power cut  |
| `hybrid` | At the office               | Never idles to sleep; awake with the lid closed on power only; SSH on; crit stays on |
| `laptop` | On the go                   | The settings the Mac had before sam: the base                                        |

A setting changed by hand, in System Settings or with `pmset`, is reported, never silently overwritten.

## Profiles and the base

`sam install` saves the Mac's own settings once, as the **base**, in
`$XDG_STATE_HOME/specs-agentic-mode/base.json` (`~/.local/state/…`): per power source `sleep`, `standby`,
`disksleep`, `powernap` and `displaysleep` from `pmset -g custom`, `disablesleep`, and whether SSH is on. A profile
only says what it changes; every setting it leaves out comes from the base. So `laptop: {}` is "the Mac as it was",
and switching to it restores the base exactly.

`install` then applies `fallback_profile`, which for the default `laptop` changes nothing, and makes it the active
profile. The base is never overwritten by `install`, and `install` refuses to save one that already looks like a server
(idle sleep off and lid-closed sleep off): the base must be the Mac's own settings. `sam base save` is the only way
to change it later, and only for the settings the active profile doesn't set.

The config is `$XDG_CONFIG_HOME/specs-agentic-mode/specs-agentic-mode.yml` (`.yaml` also accepted). There is no
working-directory lookup: the settings are per Mac, and the watcher runs from `/`. Without a file the defaults apply;
a partial file is merged per profile with them, and an added profile starts empty. Unknown keys are an error.

| Profile key                               | `pmset` through the helper                                                          |
|-------------------------------------------|-------------------------------------------------------------------------------------|
| `idle_sleep: never`                       | `sleep 0 standby 0 disksleep 0 powernap 0` on both power sources                    |
| `idle_sleep: never_on_power`              | the same on power (`-c`); battery from the base                                     |
| `lid_closed: awake`                       | `-a disablesleep 1`                                                                 |
| `lid_closed: awake_on_power`              | `disablesleep 1` on power, `0` on battery; the watcher follows the power source     |
| `lid_closed: awake_on_power_with_display` | `disablesleep 0`: macOS's own clamshell mode keeps it awake on power with a display |
| `display_sleep_minutes`                   | `-c` / `-b displaysleep <n>`                                                        |
| `ssh`                                     | Remote Login on or off                                                              |
| anything left out                         | the base value                                                                      |

A plugin id in `claude.disable_plugins` and `claude.enable_plugins` is `name@marketplace`, or a bare `name` that
matches the plugin of that name in every marketplace it is installed from. The defaults use the bare `crit`, so they
name no marketplace.

## The difference check

The expected state is the base plus the active profile; for `lid_closed: awake_on_power` it depends on the power
source. Every command except `completion`, `version` and `--version` reads the live state first and prints the
differences to stderr, so `--json` output stays clean:

| What differs                                           | Message                       | Fix offered                                        |
|--------------------------------------------------------|-------------------------------|----------------------------------------------------|
| A setting the active profile doesn't set               | differs from the base         | `sam base save` keeps it                           |
| A setting the active profile sets                      | differs from profile `<name>` | `sam use <name>` restores it, or change the config |
| The profile in the config changed after it was applied | profile `<name>` has changed  | `sam use <name>` applies it                        |

`sam use` saves the active profile, the hash of the settings it applies, and those settings themselves in
`active.json`. The live state is compared with the settings that were applied, so a config edit shows up as "has
changed" and not as a list of settings that differ from the profile.

Reading the state needs no root:

- Power per source from `pmset -g custom`, not `pmset -g`, which shows only the active source and mixes in notes such
  as "sleep prevented by …".
- `disablesleep` from `pmset -g`: `SleepDisabled 1` when on; missing means off.
- The power source and battery from `pmset -g ps`; the lid from `ioreg -r -k AppleClamshellState -d 1`.
- SSH from `launchctl print system/com.openssh.sshd`: found is on, "Could not find service" is off.

## Switching

`sam use <profile>` applies the base plus the profile: it writes the `pmset` values that differ from the expected
state through the helper, turns SSH on or off, and sets the Claude Code plugins. It refuses without `--force`:

- when the live settings differ from the base, or from the active profile while switching to another one, so a change
  made by hand is never lost unseen. `sam use` with the active profile re-applies it, which is the fix for a setting
  that differs from it;
- over SSH (`SSH_CONNECTION` set), when the target profile turns SSH off, or would let the Mac sleep in its current
  state: the lid is closed and the profile allows lid-closed sleep, or idle sleep is on;
- the same in a Herdr terminal (`HC_TERMINAL_ID` set) while anybody is connected to the Mac over SSH. The terminal
  belongs to the Herdr core on the Mac, so `SSH_CONNECTION` isn't set, also when it's used from another machine. `ps`
  shows the connections without root, as `sshd-session: <user>@<terminal>`; `who` leaves out one without a terminal,
  such as Herdr's. Whose it is can't be told, and refusing somebody at the Mac, who has `--force`, is better than
  cutting off somebody who can't get to it. When `ps` fails, sam goes on.

## One switch at a time

A switch reads the state and the Mac, changes the Mac, and saves the state. Two at once could leave the settings of one
profile with the other as the active one. So `use`, `base save`, `install`, `uninstall` and every check of the watcher
hold a lock on `switch.lock` in the state directory, from before they read the state until they saved it. Commands that
only read, such as `status`, take none.

- **It's a kernel lock (`flock`) on the file**, so it goes when the process does, however that ends. The file stays, and
  says nothing by itself. The programs sam starts don't inherit it.
- **The watcher holds it for a whole check**, not only around a switch: a check decides on what it read at its start.
  Checks take about a second. The longest, a switch that turns SSH on or off, takes up to about 15.
- **Waiting stops after 30 seconds with an error, and at once on Ctrl-C or SIGTERM.** The watcher logs the error and
  checks again at the next interval. It gives a check a minute, so a program that hangs, such as `osascript`, can't keep
  the lock.
- **`install` holds it while `sudo` asks for the password**, so the watcher waits for that too.
- **Before `install` there is no state directory, and no lock.** `use` and `base save` then say that sam isn't installed,
  and the watcher treats that check as not installed, whatever an `install` has written since. Only `install` makes the
  directory.
- **`uninstall` removes the lock with the state directory**, which it first renames, so the directory goes in one step.
  Whoever gets the lock checks that the file is still the one in the directory. If it isn't, it starts over, and finds no
  installation, or the lock of a new one.

`install` and `uninstall` have the lock while they stop the watcher. That can't deadlock: a watcher that waits for the
lock stops on SIGTERM, and neither of them waits for the new watcher to check. A watcher from before 0.2 takes no lock.

## Root helper and sudoers rule

`pmset` and Remote Login need root, and switching from Herdr or from the watcher can't ask for a password. `sam
install` asks for it once, through `sudo`, and installs:

- `/usr/local/libexec/specs-agentic-mode-helper`: a small POSIX shell script embedded in the binary, `root:wheel`
  `0755`, with a version line. It accepts only `pmset <-a|-b|-c> <key> <integer>…` for the base's keys and
  `disablesleep`, `ssh on|off`, `sleepnow`, `wake-at "<MM/dd/yy HH:mm:ss>"` and `wake-cancel` (for `pmset schedule
  wake` with the owner `specs-agentic-mode`). `install` refuses when anyone but root owns or can write to a folder on
  the way to it, from `/` to `/usr/local/libexec`: whoever can write there can replace the helper. It follows links,
  and checks the folders on the way to where they lead as well.
- `/etc/sudoers.d/specs-agentic-mode`, checked with `visudo -cf` before it's moved into place:
  `<user> ALL=(root) NOPASSWD: /usr/local/libexec/specs-agentic-mode-helper *`. The rule never points at the
  Homebrew binary: anything running as the user can replace that.

`install` passes the text of both to the script that `sudo` runs, as arguments. In files, another program of the user
could change them while `sudo` waits for the password. The script writes them in the folders only root can write to and
then moves them into place. It sets its own `PATH`, since `sudo` may pass on the user's.

`sam` runs the helper with `sudo -n`. `status` warns when the installed helper is older than the embedded one.

SSH is `systemsetup -setremotelogin on|off` in the helper. When that needs Full Disk Access, the helper falls back to
`launchctl enable|disable system/com.openssh.sshd` with `bootstrap|bootout` of
`/System/Library/LaunchDaemons/ssh.plist`. Either way it then checks whether the service is there, for up to 5 seconds,
and fails when SSH didn't change: neither program's exit code says so reliably. When turning SSH off fails, the service
isn't disabled either, so a restart doesn't turn off what sam reported as on.

`sam uninstall` restores the base through the helper, cancels pending wake-ups, and removes the helper, the rule, the
launchd agent, its log directory and the state, and puts back the Claude Code plugins. Restoring uses the base, never
`pmset restoredefaults` (factory settings) or a copied `com.apple.PowerManagement.*.plist` (macOS also keeps the
settings in memory).

It goes in an order that leaves nothing half done:

1. Take the lock, and then every check that can refuse, before any change: SSH that the base has off, a missing helper
   while there is something to restore, and a `settings.json` sam can't edit.
2. Stop the watcher and wait until launchd no longer has it, up to 30 seconds: `launchctl bootout` can return while
   the watcher still finishes a check, which can switch when it's from before 0.2 and takes no lock.
3. Read the Mac again, put back the plugins, restore the base, cancel the wake-ups, and remove the helper, the rule,
   the state, the log directory, and the agent's plist last. Then warn about watchers that still run.

When something fails after the watcher stopped, also by Ctrl-C, `uninstall` starts it again if it ran before, and
warns when that fails too. A second `sam uninstall` then does what's left: with the base live already it doesn't
need the helper.

## The Claude Code plugins

`sam use` sets the profile's `claude` plugins in Claude Code's own user settings, `settings.json` in
`$CLAUDE_CONFIG_DIR` (`~/.claude` by default): one `enabledPlugins` entry per plugin, `false` for off. Every way of
starting Claude Code reads that file (the terminal, the desktop app, the IDE extensions, agents other tools start),
and it alone disables a plugin with its hooks: `skillOverrides` doesn't cover plugin skills, and no environment
variable disables a plugin. Running sessions pick the change up on `/reload-plugins` or a restart.

sam edits the file in place: only the entries a profile sets change, and the rest of the file, its order,
indentation and mode, stays as it is; a symlink is followed, so a dotfiles link stays a link. A file that isn't valid
JSON is never written; the switch still happens, with a warning. An `installed_plugins.json` sam can't read, which it
needs for the bare names, does the same: a switch leaves the plugins and sam's record of them as they are. `sam
uninstall` doesn't need that file, so it still puts the entries back.

`$XDG_STATE_HOME/specs-agentic-mode/claude-plugins.json` records the entries sam set and each one's value from
before (`true`, `false`, `null` for no entry, which is off, and any other value, such as a list of versions, as its
raw JSON in a string under `saved_raw`). A profile that leaves a plugin alone puts that value back, and
so does `sam uninstall`. An entry changed by hand while a profile is active is a difference from the profile, and the
user's choice: a profile that leaves the plugin alone keeps it, and one that sets it saves it to put back later. So
the entries never block a switch.

After a switch that had to leave the plugins alone, the record still has the entries of the profile before. So the
difference is what `sam use` with the active profile would change, worked out by the same code: the entries the profile
sets, and those it leaves alone that still have the value sam gave them and had another one before. An entry changed by
hand since is no difference in a profile that leaves it alone. Neither is the entry of a plugin the active profile names
by its bare name that was uninstalled since: no other profile left it, and it does nothing.

The record is written before `settings.json`, so the values from before are never only in sam's memory. That first
version holds whether or not the settings change: entries that go back to the user's value stay in it, and an entry
that goes from one value of sam's to another has the old one under `previous`. After the settings changed the record
drops both. When writing the settings fails, the record from before the switch returns. When sam is killed in
between, the next switch works from that first version.

A dotfiles tool that writes `settings.json` would undo a switch. With chezmoi, the file becomes a template that
reads `claude-plugins.json`, so the source keeps the user's own values and `chezmoi apply` gives what sam set.

## The watcher

The launchd agent `nl.specs.agentic-mode.watch` in `~/Library/LaunchAgents` runs `sam watch`, which keeps running.
It reacts to power source changes from `pmset -g pslog`, and checks the adapter, the battery, the lid and the
differences every `watch.interval_seconds` (30 by default; the config is read at every check, so a change counts from
the next one). One power event prints several lines, so the check waits until `pslog` has been quiet for a second. The
checks that count for `watch.away_checks` are at least `interval_seconds` apart, so several power events right after
each other, as with a dock unplugged and plugged back in, don't add up to a Mac taken along.

It acts on the active profile's `away`, `power_cut` and `low_battery`, and makes `lid_closed: awake_on_power` follow
the power source. That one compares the live `disablesleep` at every check, so it also undoes a change made by hand:

| Situation                                  | On battery | Adapter there   | `server` does                   |
|--------------------------------------------|------------|-----------------|---------------------------------|
| Power cut (router off too)                 | yes        | yes (link down) | keeps running, then `power_cut` |
| Adapter unplugged at the desk, still on AC | no         | no              | nothing                         |
| Unplugged and taken along                  | yes        | no              | switches to `laptop`            |

launchd sends the watcher's output to `~/Library/Logs/specs-agentic-mode/watch.log`, which stays below 1 MB: before
each check, the watcher cuts a log over 512 KB down to its last 256 KB of whole lines. It rewrites the file in place,
because launchd holds it open while the watcher runs, so a renamed file would keep growing; launchd opens it to
append, so new lines follow what's left. A failure to trim never stops the watcher.

macOS has no "wake every N minutes", so `power_cut` chains single `pmset schedule wake` events through the helper.
A power cut belongs to the profile it began in, and ends when the power is back, another profile is active, the profile
has no `power_cut` any more, or the Mac is started again before the cut sent it to sleep. Once it has sent the Mac to
sleep, it does so again at every check that finds the Mac awake on battery, unless somebody is using it. `away` goes
first, so a Mac taken along while it slept still switches.

An open lid alone isn't use: a Mac also cools better that way. In use is an open lid with a sign of use in the last
`power_cut.in_use_minutes`: input, from `HIDIdleTime` of `IOHIDSystem` in `ioreg`, which needs no root, or somebody
coming to the Mac. Opening the lid may not count as input, so the watcher notes that itself: the lid is open and wasn't
at the previous check, or the Mac slept and woke at another moment than its scheduled wake-up, which also covers a lid
that closed and opened in between. A new watcher can't know, so it counts an open lid at its first check. It only reads
`HIDIdleTime` when a power cut would sleep a Mac with its lid open; a failure to read it keeps the Mac awake, since
sleeping a Mac somebody works on is worse than a flat battery.

With the lid closed, use is an external screen together with input in the last `power_cut.in_use_minutes`. Input alone
isn't: a Mac that was just closed and put in a bag had that too. A keyboard or mouse isn't looked for, since input
proves there is one, and a network adapter or hub is no proof of a screen.

The screen comes from `SinkCount` of `IOPortTransportStateDisplayPort` in `ioreg`, which needs no root: the number of
screens at the other end of a DisplayPort connection, also of the one behind the HDMI port. Measured on a MacBook Pro,
it stays 1 while the screen is in standby. When the screen is turned off it is 0 over HDMI, and over USB-C the
connection disappears, although the screen keeps charging the Mac. The alternatives fail one of the two: the link rate
is also gone in standby, and `NormalModeActive` of `IOMobileFramebufferShim` stays on without the screen. For about two
seconds after a screen wakes from standby macOS reports it as gone; a check at that moment may miss it.

This only works until the power cut has put the Mac to sleep. While it runs, `disablesleep` keeps a closed Mac awake;
without that, macOS sleeps a closed Mac on battery within seconds, also with a screen, and input on an external keyboard
or mouse doesn't wake it fully. Measured with a screen over HDMI, a Bluetooth keyboard and a Bluetooth mouse: only
opening the lid did. So the docs say to open it.

When the screen or the last input can't be read, a closed Mac sleeps: awake in a bag is worse than waking it again. Only
`power_cut` looks at this; a switch to a profile that lets a closed Mac sleep still sleeps it at once.

The power cut is in `power-cut.json` in the state directory: its profile, when it began, and whether it sent the Mac to
sleep. That last one is saved before `disablesleep` goes off and the file is removed after the profile is applied again,
so a watcher that starts at any point in between finishes the cut. The watcher itself works from memory: a file it
can't write is logged and tried again, and one it can't read counts as a cut that slept the Mac.

The file also has the start of the Mac the cut was seen in: `sysctl kern.bootsessionuuid`, a UUID the kernel makes at
every start, readable without root. With another one, the Mac was off in between, and that time mustn't count for
`max_minutes`. A cut that didn't sleep the Mac has nothing to undo, so the new watcher drops it, and on battery starts
another one. One that did is finished as after any restart, because its wake-ups and `disablesleep` outlast a reboot.
`kern.boottime` moves when the clock is set and the saved start of the cut doesn't, so comparing those could drop a cut
that still runs, or keep an old one. The watcher reads the UUID when it first needs it, and remembers it. When it can't,
or the file has none, the cut goes on, and the log says why; the next checks try to add it to the file.

The watcher keeps the last valid config in memory, and a check and its switches work from that one, so a mistake in the
file never stops `low_battery` or `power_cut`. It notifies and logs once per error, told apart by its text, and again
when an error comes back after a fix. The config isn't in the state directory: a copy there could be from another
version of sam, or long out of date. So a watcher that starts with an invalid config notifies too, and switches nothing
until it's fixed. It only ends a power cut from before its start on power, with the settings saved in `state.Active`, so
a closed Mac doesn't stay able to sleep. Only a valid config can tell that the active profile is gone from it, which
notifies once as well. A Mac whose live state can't be read is another matter: that check fails, and the next one tries
again.

Everything the watcher remembers changes after the action succeeded, not before: the power cut, the routers it saw, the
count for `away_checks` and the sleep it owes a closed Mac. So a check after a failed helper call or switch finds the
same reason and tries again, and only a switch that succeeded notifies.

`away` and `low_battery` depend on how the Mac is now, so switches that lead back to their own profile would go round at
every check. `config.Validate` rejects them. In one situation (the battery, and the adapters that are there) a profile
has at most one switch to make: `low_battery` before `away`, unless `away_checks` is 1, because the count starts again
after a switch. So it follows the switches from every profile, in every situation that makes a difference: the battery
flat or at each `min_battery_percent`, with none, one or all of the adapters there. That finds circles of both kinds
mixed, and leaves alone the ones that never have all their switches due at once. It doesn't try some of three or more
adapters together: a Mac has the one of the place it's at.

Without `adapter_mac`, any time on battery counts as a power cut, and `away` does nothing. An automatic switch is
like `sam use --force`: nobody is there to keep a change made by hand. With `switch_back: true`, `away` and
`low_battery` save where they switched from in `state.Active`, and the watcher switches back once the reason is gone:
on power with the adapter after `away`, on power after `low_battery`. The state file, not the watcher's memory, holds
it, so a restart keeps it, and a `use` by hand, which saves a new `Active`, drops it. The watcher drops one to a profile
that the last valid config doesn't have, before it looks for anything to switch for: it would fail at every check, and
keep the other switches from their turn. That only edits `active.json`, not the Mac. A profile's `network` switches
when the Mac joins a listed network, told by the router's MAC address in configd's network signature, which `scutil`
reads from `State:/Network/Service/*/IPv4`. The Wi-Fi name needs Location Services permission, and `arp` and `netstat`
leave out every MAC address for a program without Local Network permission, which sam doesn't have; configd's state
it can read. Only a router that wasn't there at the previous check counts, and the first check only notes them. The logic is in `internal/watch` behind an
`Env`, so the tests drive it with a fake Mac and a fake clock.

`sam install` starts the watcher again with `launchctl bootout` and `bootstrap`. `bootout` returns before the old
watcher has exited, and until then `bootstrap` fails with `5: Input/output error`. launchd kills the old one after 5
seconds, so `install` keeps trying for 10.

launchd doesn't give the agent the shell's environment, so `install` writes `XDG_CONFIG_HOME`, `XDG_STATE_HOME` and
`CLAUDE_CONFIG_DIR` into the plist's `EnvironmentVariables`, each only when it holds an absolute path, as everywhere
in sam. A watcher that finds no installation logs that once, with the directory it looked in.

Nothing restarts the agent when Homebrew upgrades sam. So after every check the watcher looks at the file behind the
path launchd runs it by, Homebrew's link, and exits once that is another file than at its start; `KeepAlive` starts the
new version. It only does so between checks, never during a switch, and when two checks in a row found the same new
file, so a build that is still being written doesn't count. While an upgrade has the link removed it keeps running:
launchd would find nothing to start.

### One watcher acts

launchd runs one watcher, but nothing stops a `sam watch` by hand, or in another launchd agent. Two would each count
their own `away_checks`, notify twice, and cancel each other's wake-ups. So the watcher that acts holds a second lock,
`watcher.lock` in the state directory, for as long as it runs. It's the same kind of lock as the one for a switch, which
it takes on top of it for each check. The file has its process ID and version as JSON, which count only while that
process runs: after a crash the text stays, without the lock.

Another watcher waits and looks every second whether the lock is free. It doesn't exit: launchd would start it again and
again. While it waits it reads and changes nothing, not even the log's size, and logs once which process it waits for.
Like the one that acts, it exits when its binary was replaced, so launchd's own watcher never waits on as the old
version. When it takes over it starts fresh, with the power cut from the state directory.

A watcher that launchd didn't start lives through `sam uninstall`, with a lock on a file that is gone. At every check,
under the lock for a switch, it compares that file with the one in the state directory. When they differ it gives up its
lock and starts over: it does nothing without an installation, and waits when a new install has a watcher.

The lock is per user, as the state directory is. It doesn't stop the watcher of another user on the same Mac.

### Seeing the watcher

`sam status` shows whether the watcher runs, its version and its process ID. It warns when an installed sam has no
watcher, when more than one runs, and when the watcher runs another version than this sam. Those warnings come before the
others, because the Herdr mod shows only the first. `use` and the other commands don't look, since it's rare and would
cost time at every command.

The processes come from one `ps` call, which takes about 30 ms: `ps -axo pid=,uid=,ucomm=,command=`. `ucomm` is the name
of the program's file as the kernel knows it, so an editor, a shell or a `grep` with `sam watch` among its arguments
doesn't count. It shows other users' processes too, which are marked as such: two users with sam switch the same Mac.

Which of them acts, and its version, comes from `watcher.lock`, and only when its process ID is one of this user's
watchers. `status` never tries the lock itself: a watcher that starts at that moment would find it taken. A watcher that
isn't in the file is still starting, or from before 0.2. It counts as running, with an unknown version.

`install` waits up to 5 seconds until one watcher runs, of its own version, and prints the same warnings when that takes
longer: a successful `launchctl bootstrap` doesn't say that the watcher runs. `uninstall` names the watchers that are
left. sam never stops a watcher that its own launchd agent didn't start.

## The Herdr mod

`herdr/agentic-mode/` is a Herdr mod: a bar with the active profile and its warnings, a menu, and a palette entry per
profile. It only runs the CLI (`profiles --json`, `status --json`, `use`), so the CLI stays the one place that
switches. Herdr's palette entries are static in `mod.json`, so the mod rewrites them when the profiles change.
`agents()` has no start time, so it takes the Claude session's start from its foreground process (`hc get`, `ps`).
It leaves out agents on other machines: a switch here doesn't change their plugins, and `ps` only knows this Mac's
processes.
A session only counts as stale when the switch changed `claude_plugins`: the mod keeps the `since` and
`claude_plugins` it last saw in Herdr's shared state, which survives a restart, and marks when they changed. A
profile it sees for the first time counts as a change when it sets plugins at all.
Re-applying the active profile keeps its `since`, so when only `claude_plugins` changed, the mod takes the time itself:
the end of a `use` it ran, or else the last time it saw the old plugins, up to 30 seconds before the change, or longer
when the window was hidden. So a session that already has the new plugins is never marked, and one started in between,
before the change, is missed. After a restart the mod doesn't know when they changed, so it marks nothing for such a
change.
The menu hands a switch to the bar as the `agentic-mode.use-<profile>` command, as the palette does: Herdr cancels a
closed popup's tasks, so a switch run from the menu would never refresh the bar.
The timer doesn't read the state during a switch, and what a read that started before one finds is dropped: the bar
shows the switch until `use` is done, and never goes back to the state from before it. That also goes for a switch that
fails.

The bar also shows the profile of the machine the focused terminal runs on, when that isn't this Mac. It takes the
machine from the terminal's address (`mcmac/t7`), not from the space, since that is the terminal being looked at. It
runs `status --json` there through Herdr's `exec`, apart from the local read, so an unreachable machine doesn't hold up
this Mac's profile. It never switches another machine: `use` recognises SSH by `SSH_CONNECTION`, which a program that
Herdr's core starts there may not have, so the check that keeps a switch from cutting off the connection may not work.

`task mod:install` copies the mod into Herdr's folder. It doesn't link it, since the mod rewrites the palette in its own
`mod.json`; the mod does that again after an update. The task checks the mod first, so a broken one is never installed,
and then syncs the folder instead of replacing it: a file that is gone from the repository goes, while Herdr never finds
the mod missing, which can make it fall back to its default layout. Neither task edits layouts, which are the user's.

## The alias

The Homebrew cask links the binary twice, as `specs-agentic-mode` and `sam`. The `completion` command registers both
names in the bash, zsh and fish scripts. bash and zsh load the one script for both names; fish loads a completion by
command name, so the cask generates the fish script a second time as `sam.fish`.

Homebrew quarantines what a cask downloads, so macOS's Gatekeeper checks the binary the first time it runs, also when
Homebrew runs it to write the completions, before any postflight. A release therefore signs the darwin binaries with
the specsnl Developer ID and has Apple notarize them (goreleaser's `notarize`, with quill on the Linux runner). It fails
without the signing secrets, so an unsigned binary never ships; `task release:dry-run` builds unsigned. The cask
leaves the quarantine alone, so Gatekeeper checks every install. The release candidates before signing removed it in
a preflight instead.

## Decisions

| Decision                                                    | Why                                                                                     |
|-------------------------------------------------------------|-----------------------------------------------------------------------------------------|
| Profiles in a config, not fixed modes                       | What a Mac should do differs per person, per Mac and per place                          |
| A profile builds on the base                                | `laptop: {}` restores the Mac exactly, and a profile only says what it changes          |
| The base is saved once and changed only by `base save`      | The Mac's own settings can't be lost by a second `install` or a switch                  |
| Read `pmset -g custom`, not `pmset -g`                      | `pmset -g` shows only the active power source and mixes in notes                        |
| A root helper with fixed arguments behind a sudoers rule    | Switching can't ask for a password; the rule grants only what the helper accepts        |
| The helper in `/usr/local/libexec`, not the Homebrew binary | The user can replace the Homebrew binary; a root-owned path they can't                  |
| Write only the `pmset` values that differ                   | Fewer writes, and a re-applied profile touches nothing that's already right             |
| Refuse to switch over a difference unless `--force`         | A change made by hand is never lost unseen                                              |
| Refuse to cut off the SSH session that runs `use`           | A switch over the VPN must not lock the user out                                        |
| Plugins in `~/.claude/settings.json`, not `--settings`      | Every way of starting Claude Code reads it, without a wrapper or a flag                 |
| A bare plugin name matches every marketplace                | The defaults can name crit without naming a marketplace                                 |
| A launchd agent, not a daemon                               | It runs as the user, reads the user's config, and reaches root only through the helper  |
| One annotated example, tested against the defaults          | `config init --full` and the docs show it, and a test keeps it equal to `Default()`     |
| A kernel lock on a file, not a file that is the lock        | A process that was killed never leaves one behind that blocks the next                  |
| A second watcher waits, and doesn't exit                    | launchd would start one that exits again and again                                      |
| The watcher exits when its binary was replaced              | An upgrade takes effect without the user knowing about the launchd agent                |
| The watcher goes on with the last valid config              | A typo must not stop `low_battery` or `power_cut`                                       |
| Sign and notarize, not strip the quarantine in the cask     | Only a notarized binary passes Gatekeeper, and stripping the quarantine skips its check |

## CLI

| Command                                        | What it does                                                                               |
|------------------------------------------------|--------------------------------------------------------------------------------------------|
| `sam install`                                  | Saves the base, installs the root helper, the sudoers rule and the watcher's launchd agent |
| `sam use <profile> [--force]`                  | Switches to a profile                                                                      |
| `sam profiles [--json]`                        | Lists the profiles and the active one                                                      |
| `sam status [--json]`                          | The active profile, the live settings, and where they differ                               |
| `sam base save`                                | Takes changes made by hand into the base                                                   |
| `sam watch`                                    | Run by launchd: switches automatically on power, adapter, battery and lid events           |
| `sam uninstall [--force]`                      | Restores the base and removes everything `install` added                                   |
| `sam config init [--full] [--force\|--stdout]` | Writes the config file, or prints it, with the cabled network adapter that is connected    |
| `sam config show [--json]`                     | The config sam uses: the file merged with the defaults                                     |
| `sam config path`                              | Where the config file is, or goes                                                          |
| `sam completion bash\|zsh\|fish`               | Shell completion for both names, including profile names                                   |
| `specs-agentic-mode version`                   | Print the version                                                                          |
| `specs-agentic-mode --version`                 | Same as `version --dont-prettify`                                                          |
| `specs-agentic-mode --debug <command>`         | Write debug diagnostics to stderr                                                          |

## Package structure

```text
specs-agentic-mode/
├── main.go          # cmd.ExecuteContext() with Ctrl-C, the single error print, os.Exit
├── herdr/
│   ├── agentic-mode/    # the Herdr mod
│   └── test/            # its tests, with stubs for Herdr's modules
└── internal/
    ├── cmd/         # one file per Cobra command
    ├── config/      # finds, decodes and validates specs-agentic-mode.yml and its profiles
    ├── mac/         # reads the live state: pmset, ioreg, launchctl, sysctl, the network adapters and routers, and their parsers
    ├── profile/     # the expected state, the differences, and the helper calls that apply a profile
    ├── state/       # the state directory: the base, the active profile, the power cut, the locks
    ├── helper/      # the embedded root helper and the sudoers rule
    ├── launchd/     # the watcher's launchd agent and its log
    ├── claude/      # the Claude Code plugins in Claude Code's settings
    ├── watch/       # the watcher
    ├── xdg/         # $XDG_CONFIG_HOME and $XDG_STATE_HOME with their defaults
    ├── infra/       # the Runner every program runs through
    │   └── infratest/   # the fake Runner for the tests
    └── util/
        └── exit/    # the exit codes, and the error that carries one out of a command
```
