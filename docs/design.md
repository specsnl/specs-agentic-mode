# specs-agentic-mode design

The plan: goals, decisions, the CLI, and the package structure. Keep it in step as decisions change.

## Goals

Switch a Mac between profiles: server, hybrid and laptop.

## Decisions

| Decision | Why |
|----------|-----|
|          |     |

## CLI

| Command                                | What it does                      |
|----------------------------------------|-----------------------------------|
| `specs-agentic-mode version`           | Print the version                 |
| `specs-agentic-mode --version`         | Same as `version --dont-prettify` |
| `specs-agentic-mode --debug <command>` | Write debug diagnostics to stderr |

## Package structure

```text
specs-agentic-mode/
├── main.go          # cmd.ExecuteContext() with Ctrl-C, the single error print, os.Exit
└── internal/
    ├── cmd/         # one file per Cobra command
    ├── config/      # finds and decodes specs-agentic-mode.yml
    ├── infra/       # the Runner every program runs through
    │   └── infratest/   # the fake Runner for the tests
    └── util/
        └── exit/    # the exit codes, and the error that carries one out of a command
```
