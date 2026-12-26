# specs-agentic-mode

- **Binary:** `specs-agentic-mode`
- **Module:** `github.com/specsnl/specs-agentic-mode`

Switch a Mac between profiles: server, hybrid and laptop. Scaffolded from
[`specsnl/specs-go-cli-template`](https://github.com/specsnl/specs-go-cli-template); structure and conventions
mirror [`specsnl/labelsync`](https://github.com/specsnl/labelsync) and
[`specsnl/tofu-age`](https://github.com/specsnl/tofu-age).

## Commands

**Every command runs through [Task](https://taskfile.dev).** Never invoke `docker compose`, `go`, or `npx`
directly — the Taskfile wraps Docker Compose services that pin the Go, golangci-lint, goreleaser and Node
versions, and set the shared build caches. Running the underlying tool directly uses whatever happens to be
installed locally, which is not what CI runs. The exception is `mod:install` and `mod:remove`: they run on the host,
since `herdr-app` and Herdr's folder are only there, with nothing but the tools of macOS.

The `volume-init` service creates the cache directories in the shared volume and hands them to the host user.
Task runs it before any other service, with `docker compose run --rm` and at most once per invocation, so a run
leaves no stopped containers behind.

Run `task --list` for the full set. The ones used most:

| Command                | What it does                                                                                  |
|------------------------|-----------------------------------------------------------------------------------------------|
| `task checkall`        | CI runs: `tidy:check`, `lint`, `lint:docker`, `test`, `mod:test`, `release:check`, `md:check` |
| `task tidy:check`      | `go mod tidy -diff` — fails if `go.mod`/`go.sum` are untidy                                   |
| `task tidy`            | `go mod tidy`                                                                                 |
| `task lint`            | `golangci-lint run` — the linters, and gofmt for unformatted files                            |
| `task lint:fix`        | `golangci-lint run --fix` — also rewrites unformatted files                                   |
| `task fmt`             | `golangci-lint fmt` — format the Go code with gofmt                                           |
| `task lint:docker`     | `hadolint Dockerfile`                                                                         |
| `task test`            | `go test -race ./...`                                                                         |
| `task test:update`     | Rewrite the `testdata/*.golden` files from what the tests produce now; read the diff          |
| `task mod:test`        | The Herdr mod's tests, `herdr/test/`, with Node's own test runner                             |
| `task mod:install`     | Check the Herdr mod and copy it into Herdr on this Mac; also updates and reloads it           |
| `task mod:remove`      | Remove the mod's folder from Herdr                                                            |
| `task md:check`        | markdownlint over every Markdown file                                                         |
| `task md:fix`          | Align Markdown tables, then apply autofixable rules                                           |
| `task build`           | Build `./specs-agentic-mode` for this machine                                                 |
| `task release:check`   | Validate `.goreleaser.yml`                                                                    |
| `task release:dry-run` | Build a snapshot release — the archives and `checksums.txt` — into `dist/`                    |
| `task docs:serve`      | Hugo dev server with live reload at <http://localhost:1313>                                   |
| `task docs:preview`    | Build the static site and serve it over nginx at <http://localhost:8080>                      |
| `task docs:build`      | Build the static site into `docs/public/`                                                     |
| `task docs:mod:tidy`   | Tidy the Hextra Hugo module in `docs/go.mod`                                                  |
| `task dc:shell`        | Shell into the `go-builder` service                                                           |

Run `task checkall` before pushing; it mirrors CI, apart from the Go tests on macOS, which only CI runs. Every step
reports; none of them writes. `task build` runs `task lint` first, but not the tests or the Markdown checks.

A new project ships without `go.sum`. The first task that needs it — `build`, `test`, `lint`, `checkall` and the
like — runs `go mod tidy` to create it. Commit that `go.sum`: CI runs `go mod tidy -diff` and fails without it.

## Workflow

- **Always work on a branch off `main`.** Implementing an issue starts with
  `git checkout -b <type>/<short-slug> main` — never commit to `main` directly. Changes reach `main` through a
  pull request, merged with a merge commit.
- **One issue, one branch, one pull request.** Reference the issue in the PR description so it closes on merge.
- **Run `task checkall` before pushing.**
- **Close the loop against the issue.** Before opening the PR, re-read the issue, tick the checkboxes the change
  satisfies, and say plainly in the PR what is left unticked and why.

## Releasing

Push a `v`-prefixed tag (`v1.2.0`, or `v1.2.0-rc.1` for a release candidate). The `Release` workflow then:

- runs goreleaser, which signs the darwin binaries with the specsnl Developer ID, has Apple notarize them, and
  publishes the archives and `checksums.txt` to a GitHub release;
- updates the `specs-agentic-mode@rc` cask in `specsnl/homebrew-tap` on every tag, and the `specs-agentic-mode` cask on
  finals only;

Signing needs five organisation secrets, the files in base64:

- `MACOS_SIGN_P12` and `MACOS_SIGN_PASSWORD`: the Developer ID Application certificate and its password;
- `MACOS_NOTARY_KEY`, `MACOS_NOTARY_KEY_ID` and `MACOS_NOTARY_ISSUER_ID`: the App Store Connect API key.

A release fails without them, so an unsigned binary never ships; `task release:dry-run` builds unsigned.

The rulesets for `main` and for tags are in `.github/rulesets/`; import them under the repository's Settings → Rules →
Rulesets.

## Conventions

- **The product goes to stdout; diagnostics and errors go to stderr.**
- **`main` is the only place that calls `os.Exit`, and the only place that prints an error.** Commands return
  errors. The root sets `SilenceUsage` and `SilenceErrors`, so Cobra prints neither a usage block nor its own
  copy of the error.
- **Exit codes come from `internal/util/exit`.** Any error exits 1. A command that has to exit with another code
  returns an `*exit.Err`; one with a nil `Err` reports an outcome the command already wrote, and `main` prints
  nothing for it. Add new codes to `exit.go`, and never renumber one: scripts branch on them.
- **Ctrl-C cancels `cmd.Context()`.** `main` runs the tree with a context that SIGINT and SIGTERM cancel, tells the
  user it is stopping, and exits 130 (SIGINT) or 143 (SIGTERM) without printing the command's error. Pass
  `cmd.Context()` to everything that can block, so a command stops cleanly; a second Ctrl-C kills the process.
  `context.Cause(cmd.Context())` has a `Signal()` method that says which signal it was.
- **Diagnostics for whoever debugs specs-agentic-mode go through `log/slog`**, which writes to stderr with `--debug`
  and nothing without. What a user should read goes to the command's own streams.
- **Sentinel errors are always wrapped with `%w`**, so `errors.Is` keeps matching through every layer that adds
  context.
- **Code changes require tests and docs.** Add or update `*_test.go` files covering the changed behaviour, and
  update [docs/design.md](./docs/design.md) when the change affects a documented design decision. Update the
  README only when what specs-agentic-mode *is*, or how it is installed, changes.
- **Tests default to stdlib `testing`.** No test framework dependency. Prefer table-driven tests, and drive
  commands through `cmd.NewRootCmd()` with `SetOut`/`SetErr` pointed at buffers, so a test asserts on exactly
  what reaches each stream.
- **Output longer than a line is compared with a golden file** in the package's `testdata/`, through
  `assertGolden` (`internal/cmd/golden_test.go`, in package `cmd`; the external tests call it as
  `cmd.AssertGolden`). `task test:update`
  rewrites the files; the root's help is one, so a new command or flag shows up there.
- **Run programs through the `infra.Runner`, never `os/exec` directly.** A command gets its runner from
  `d.runnerFor(cmd)`; the tests in `internal/cmd` build the tree with `newRootCmd(deps{...})` through the harness
  in `harness_test.go`, whose `infratest.Runner` records every call and answers it through `Handle`, so no test
  runs a real program. depguard fails `task lint` on an `os/exec` import outside `internal/infra`.
- **A cancelled program gets `Grace` (10s) to exit before it is killed.** After Ctrl-C the `ExecRunner` sends it
  nothing, since the terminal already sent it SIGINT; after anything else it sends SIGTERM.
- **Anything else a test has to replace goes into `deps`** in `root.go`: the environment, a clock, the helper's
  path. `NewRootCmd` passes the real ones. The harness gives each test its own `HOME` and a fake Mac
  (`mactest.Mac`) that answers `pmset`, `ioreg`, `launchctl`, `sysctl`, `networksetup`, `ifconfig` and `scutil`;
  the harness itself answers `ps` with the watcher that launchd runs.
- **The Herdr mod is tested outside Herdr**, in `herdr/test/`, so nothing of it is copied into Herdr with the mod. The
  tests load `main.js` with stubs for the `herdr`, `gpui-kit` and `gpui-base` modules, and `FakeHerdr` in `fake.mjs`
  answers the programs it runs and can hold one, to test what happens meanwhile. A function the mod newly imports from
  `herdr` needs a stub in `stubs/herdr.mjs`. The mod and its tests have no dependencies. To try
  `mod:install` and `mod:remove` without touching your own Herdr, set `HERDR_APP_HOME` to a temporary folder.
- **Root goes through the helper only.** `internal/helper/helper.sh` is the whole of what sam can do as root; it
  checks its arguments itself and runs with `sudo -n`. Raise its `HELPER_VERSION` whenever it changes, so `status`
  can tell an installed one is older. Its tests run it with stubs for `pmset`, `systemsetup` and `launchctl`. The
  tests of `InstallScript` and `UninstallScript` run a copy whose paths are in a temporary directory; the scripts
  themselves take no path to write to, since that would let a caller choose where root writes.
- **Every command checks the live settings first** (`check.go`) and prints the differences to stderr. A command
  that reports them itself, or touches nothing, sets the `annotationNoCheck` annotation.
- **What changes the state holds the lock.** A command calls `d.lockState` before `d.load`, once, and the watcher holds
  it for a whole check. Helpers such as `switchTo` run inside it and never take it: a second lock would wait for the
  first.
- **Parsers are tested on captured real output** in `internal/mac/testdata`, with placeholder values only: no
  serials, UUIDs, MAC addresses, host or user names.
- **The config file is `specs-agentic-mode.yml` (or `.yaml`)**, read by `internal/config` from
  `$XDG_CONFIG_HOME/specs-agentic-mode` only: the settings are per Mac, and the watcher runs from `/`. A new profile
  setting is a field on `config.Profile` with a `yaml` tag (`omitempty`, so `config show` leaves it out when unset),
  its default in `Default()`, its checks in `Validate()`, and a line in `internal/config/example.yml`, the annotated
  file that `config init --full` writes and the docs show; tests fail without it. A setting `use` applies also goes
  into `config.Settings`, so it counts in the profile's hash. A file
  is merged per profile with the defaults. Unknown keys are an error, so a typo never passes as a setting that does
  nothing. Tests call `config.LoadFrom` or `config.Parse`, never `Load`, which reads the real directories.
- **The XDG directories come from `internal/xdg`**, `~/.config` and `~/.local/state` by default, also on macOS, so
  sam and the shell agree on the paths.
- **`Version` stays at `internal/cmd.Version`.** The Dockerfile and `.goreleaser.yml` inject it by that path with
  `-ldflags -X`, and a test asserts that they still do.
- **Keep paired versions in step:** the golangci-lint image in `compose.yml` and `version` in `ci.yml`. Hugo and
  goreleaser are paired by themselves, so raise them only in `compose.yml`: `docs.yml` takes its version from the
  `ghcr.io/gohugoio/hugo` tag, and `ci.yml` and `release.yml` take theirs from the `goreleaser/goreleaser` tag.
- **The actions in `release.yml` are pinned by commit hash**, with the version in a comment behind it, because that job
  holds the signing secrets; a test fails on one pinned by tag. Dependabot updates both.

## Package layout

```text
specs-agentic-mode/
├── main.go          # cmd.ExecuteContext() with Ctrl-C, the single error print, os.Exit
├── herdr/
│   ├── agentic-mode/    # the Herdr mod: main.js and mod.json; `herdr-app check herdr/agentic-mode`
│   └── test/            # its tests, and the stand-in for Herdr they run it in
└── internal/
    ├── cmd/         # one file per Cobra command: root, version; deps, the test seam, in root.go
    ├── config/      # finds, merges and validates specs-agentic-mode.yml and its profiles
    ├── helper/      # the root helper (helper.sh, embedded), its sudoers rule and install scripts
    ├── launchd/     # the watcher's launchd agent and its log
    ├── mac/         # reads the live state: pmset, ioreg, launchctl, sysctl, the network adapters and routers, and their parsers
    │   └── mactest/     # a fake Mac that answers those programs, for the tests
    ├── profile/     # the expected state per profile, and the differences
    ├── state/       # the state directory: the base, the active profile, the power cut and the locks
    ├── claude/      # the Claude Code plugins per profile, in Claude Code's settings
    ├── watch/       # the watcher's logic, behind an Env the tests fake
    ├── infra/       # the Runner every program runs through
    │   └── infratest/   # the fake Runner for the tests
    ├── xdg/         # $XDG_CONFIG_HOME and $XDG_STATE_HOME with their defaults
    └── util/
        └── exit/    # the exit codes, and the error that carries one out of a command
```

## Documentation

| File                               | Description                                                                                                                                            |
|------------------------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------|
| [docs/design.md](./docs/design.md) | The design: goals, decisions, CLI, package structure                                                                                                   |
| `docs/content/`                    | The Hugo site on the Hextra theme, published at <https://sam.specs.dev/> by the `Deploy Documentation` workflow on pushes to `main` that touch `docs/` |
