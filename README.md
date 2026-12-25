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

### Release candidates

The `@rc` cask follows every tag, release candidates (`v1.2.0-rc.1`) included:

```bash
brew install specsnl/tap/specs-agentic-mode@rc
sam install
```

`brew upgrade specsnl/tap/specs-agentic-mode@rc` moves to the newest tag. Both casks install `specs-agentic-mode`
and `sam`, so install one at a time: to switch, `brew uninstall` the one you have first.

### After an upgrade

The watcher notices the new version and restarts itself within about a minute. Run `sam install` again when
`sam status` says the helper is older, and once after an upgrade from 0.1: its watcher doesn't restart itself.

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
