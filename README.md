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

`specs-agentic-mode` reads `specs-agentic-mode.yml` (or `specs-agentic-mode.yaml`) from the working directory, else from
`$XDG_CONFIG_HOME/specs-agentic-mode/` (`~/.config/specs-agentic-mode/`). Every key is optional; an unknown key is an error.

```yaml
greeting: Hello
```

## Development

Every command runs through [Task](https://taskfile.dev) and Docker; see [AGENTS.md](AGENTS.md).

```bash
task checkall   # every check CI runs
task build      # ./specs-agentic-mode for this machine
```

The first of these creates `go.sum` with `go mod tidy`; commit it.

## License

The MIT License (MIT). Please see [License File](LICENSE) for more information.
