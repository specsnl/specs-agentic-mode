# specs-agentic-mode

Switch a Mac between profiles: server, hybrid and laptop.

Documentation: <https://sam.specs.dev/>

## Install

Download the archive for your platform from the [latest release](https://github.com/specsnl/specs-agentic-mode/releases/latest).
Each release has `specs-agentic-mode_<os>_<arch>.tar.gz` for darwin on amd64
and arm64, and a `checksums.txt`.

Or with Homebrew:

```bash
brew install specsnl/tap/specs-agentic-mode
```

`specsnl/tap/specs-agentic-mode@rc` tracks the newest tag, release candidates included.

The cask installs the bash, zsh and fish completions. If your shell doesn't pick them up, see
[Homebrew's shell completion guide](https://docs.brew.sh/Shell-Completion). Without Homebrew, see
`specs-agentic-mode completion --help`.

## Usage

```bash
specs-agentic-mode version
```

## Configuration

`specs-agentic-mode` reads `specs-agentic-mode.yml` (or `specs-agentic-mode.yaml`) from
`$XDG_CONFIG_HOME/specs-agentic-mode/` (`~/.config/specs-agentic-mode/`). Without it, the default profiles `server`,
`hybrid` and `laptop` apply. A file is merged per profile with them; an added profile starts from the Mac's own
settings, and an unknown key is an error.

```yaml
profiles:
  server:
    display_sleep_minutes: { power: 10 }
  travel:
    description: On the train
    display_sleep_minutes: { battery: 2 }
```

## Claude Code plugins

A profile can turn Claude Code plugins off or on, such as crit, which waits for a review in the browser that nobody
at a server answers. `sam use` writes them to `~/.local/state/specs-agentic-mode/claude-settings.json`, or deletes the
file when the profile has none; `~/.claude/settings.json` is never touched. Add this function to `~/.zshrc` so every
new `claude` session gets the file through `--settings`:

```zsh
claude() {
  local s="${XDG_STATE_HOME:-$HOME/.local/state}/specs-agentic-mode/claude-settings.json"
  if [[ -f $s ]]; then command claude --settings "$s" "$@"; else command claude "$@"; fi
}
```

Running sessions keep their plugins until they restart.

## Development

Every command runs through [Task](https://taskfile.dev) and Docker; see [AGENTS.md](AGENTS.md).

```bash
task checkall   # every check CI runs
task build      # ./specs-agentic-mode for this machine
```

The first of these creates `go.sum` with `go mod tidy`; commit it.

## License

The MIT License (MIT). Please see [License File](LICENSE) for more information.
