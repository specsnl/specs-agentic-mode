# specs-agentic-mode

Switch a Mac between profiles: `server`, `hybrid` and `laptop`. A profile sets the power behaviour, SSH and the
Claude Code plugins, so the same Mac can be an always-on machine for coding agents at home and a normal laptop on the
go. Installed as `specs-agentic-mode` and as `sam`.

**Documentation: <https://sam.specs.dev/>**

## Install

```bash
brew install specsnl/tap/specs-agentic-mode
sam install
```

Then `sam use server`, `sam status`, and `sam use laptop` to go back. See
[Getting started](https://sam.specs.dev/docs/getting-started/).

## Development

Every command runs through [Task](https://taskfile.dev) and Docker; see [AGENTS.md](AGENTS.md) and the design in
[docs/design.md](docs/design.md).

```bash
task checkall   # every check CI runs
task build      # ./specs-agentic-mode for this machine
task docs:serve # the docs site at http://localhost:1313
```

## License

The MIT License (MIT). Please see [License File](LICENSE) for more information.
