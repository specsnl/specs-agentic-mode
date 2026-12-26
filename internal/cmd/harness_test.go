package cmd

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/specsnl/specs-agentic-mode/internal/config"
	"github.com/specsnl/specs-agentic-mode/internal/helper"
	"github.com/specsnl/specs-agentic-mode/internal/infra"
	"github.com/specsnl/specs-agentic-mode/internal/infra/infratest"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/mac/mactest"
	"github.com/specsnl/specs-agentic-mode/internal/profile"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

// harness runs specs-agentic-mode the way main does, on fakes: every program a
// command runs goes to runner, which records it and answers through its Handle,
// by default from mac, a fake laptop. HOME is a temporary directory, so the
// config and the state are the test's own.
type harness struct {
	t *testing.T

	stdin  string
	runner *infratest.Runner
	mac    *mactest.Mac
	env    map[string]string
	home   string
	helper string
	now    time.Time
	uid    int

	// exe is the running binary.
	exe string

	// watching is the watcher's agent loaded in launchd, and its process.
	watching bool

	// version is the version the watcher that launchd starts writes in its lock
	// file; empty is this one.
	version string

	// processes are lines ps shows besides launchd and the watcher.
	processes []string

	// stream fakes pmset -g pslog; nil blocks until the context ends.
	stream func(ctx context.Context, c infra.Command, line func(string)) error
}

func newHarness(t *testing.T) *harness {
	t.Helper()

	home := t.TempDir()
	m := mactest.New()

	h := &harness{
		t:      t,
		runner: &infratest.Runner{Handle: m.Handle},
		mac:    m,
		env:    map[string]string{"HOME": home},
		home:   home,
		helper: filepath.Join(home, "helper"),
		now:    time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
		uid:    501,
		exe:    "/opt/homebrew/Caskroom/specs-agentic-mode/0.1.0/specs-agentic-mode",
	}

	m.Other = h.root

	return h
}

// root does what the install and uninstall scripts would do as root, to the
// test's helper path, and answers launchctl.
func (h *harness) root(c infratest.Call) ([]byte, error) {
	args := c.Command.Args

	switch c.Command.Name {
	case mac.Launchctl:
		return nil, h.launchctl(args[0])
	case mac.PS:
		return h.ps(), nil
	}

	if c.Command.Name != "/usr/bin/sudo" || len(args) < 3 || args[0] != "/bin/sh" {
		return nil, nil
	}

	switch args[2] {
	case helper.InstallScript:
		return nil, os.WriteFile(h.helper, []byte(args[4]), 0o600)
	case helper.UninstallScript:
		return nil, os.RemoveAll(h.helper)
	}

	return nil, nil
}

// launchctl does what launchd would do with the watcher's agent.
func (h *harness) launchctl(subcommand string) error {
	switch subcommand {
	case "print":
		if !h.watching {
			return infratest.ExitError{Code: 113}
		}
	case "bootout":
		if !h.watching {
			return infratest.ExitError{Code: 3}
		}

		h.watching = false
	case "bootstrap":
		h.watching = true
		h.writeOwner()
	}

	return nil
}

// watcherPID is the process launchd starts as the watcher.
const watcherPID = 924

// ps lists launchd, the watcher when it runs, and h.processes.
func (h *harness) ps() []byte {
	lines := []string{"    1     0 launchd          /sbin/launchd"}

	if h.watching {
		lines = append(lines, fmt.Sprintf("%5d   501 specs-agentic-mo /opt/homebrew/bin/specs-agentic-mode watch", watcherPID))
	}

	return []byte(strings.Join(append(lines, h.processes...), "\n") + "\n")
}

// writeOwner writes the lock file as the watcher that launchd started does.
func (h *harness) writeOwner() {
	data := fmt.Appendf(nil, `{"pid":%d,"version":%q}`, watcherPID, cmp.Or(h.version, Version))

	err := os.WriteFile(h.store().Path(state.WatcherFile), data, 0o600)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		h.t.Error(err)
	}
}

// sudoCalls returns the scripts run as root through sudo, which may ask for
// a password: not the helper's `sudo -n` calls.
func (h *harness) sudoCalls() []infratest.Call {
	var calls []infratest.Call

	for _, c := range h.runner.Calls() {
		if c.Command.Name == "/usr/bin/sudo" && c.Interactive {
			calls = append(calls, c)
		}
	}

	return calls
}

// store is the test's state directory.
func (h *harness) store() state.Store {
	return state.Store{Dir: filepath.Join(h.home, ".local", "state", config.AppName)}
}

// installPlugins writes Claude Code's list of installed plugins.
func (h *harness) installPlugins(ids ...string) {
	h.t.Helper()

	dir := filepath.Join(h.home, ".claude", "plugins")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		h.t.Fatal(err)
	}

	plugins := map[string][]struct{}{}
	for _, id := range ids {
		plugins[id] = []struct{}{{}}
	}

	data, err := json.Marshal(map[string]any{"version": 2, "plugins": plugins})
	if err != nil {
		h.t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "installed_plugins.json"), data, 0o600); err != nil {
		h.t.Fatal(err)
	}
}

// writeConfig writes the config file.
func (h *harness) writeConfig(yaml string) {
	h.t.Helper()

	dir := filepath.Join(h.home, ".config", config.AppName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		h.t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, config.FileNames[0]), []byte(yaml), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

// installed saves the fake Mac's settings as the base and makes name the active
// profile, applied as the default config has it, with the Mac set to match and
// the watcher running.
func (h *harness) installed(name string) {
	h.t.Helper()

	base := h.mac.State().Settings

	if err := h.store().SaveBase(state.Base{Settings: base, SavedAt: h.now}); err != nil {
		h.t.Fatal(err)
	}

	p := config.Default().Profiles[name]
	if err := h.store().SaveActive(state.Active{Profile: name, Hash: p.Hash(), Applied: p.Settings(), Since: h.now}); err != nil {
		h.t.Fatal(err)
	}

	h.watching = true
	h.writeOwner()

	exp := profile.Expect(base, p.Settings(), h.mac.State().Supply.Source)
	h.mac.Set(func(st *mac.State) { st.Settings = exp.Settings })

	if err := os.WriteFile(h.helper, helper.Script, 0o600); err != nil {
		h.t.Fatal(err)
	}
}

// deps is the test seam for the harness's fake Mac, home and clock.
func (h *harness) deps() deps {
	return deps{
		runner:     h.runner,
		getenv:     func(key string) string { return h.env[key] },
		now:        func() time.Time { return h.now },
		helperPath: h.helper,
		user:       func() (string, int, error) { return "alice", h.uid, nil },
		executable: func() (string, error) { return h.exe, nil },
		stream: func(ctx context.Context, c infra.Command, line func(string)) error {
			if h.stream != nil {
				return h.stream(ctx, c, line)
			}

			<-ctx.Done()

			return ctx.Err()
		},
	}
}

// run executes args and returns what reached stdout and stderr, and the error
// main would print.
func (h *harness) run(args ...string) (string, string, error) {
	h.t.Helper()

	return h.runContext(context.Background(), args...)
}

// runContext is run with a context, for a command that runs until it's
// cancelled.
func (h *harness) runContext(ctx context.Context, args ...string) (string, string, error) {
	h.t.Helper()

	var stdout, stderr bytes.Buffer

	root := newRootCmd(h.deps())
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetIn(strings.NewReader(h.stdin))
	// Never nil: Cobra reads os.Args for nil, which holds the test binary's flags.
	root.SetArgs(append([]string{}, args...))

	err := root.ExecuteContext(ctx)

	return stdout.String(), stderr.String(), err
}

// The harness builds the same tree as main, and version runs nothing.
func TestHarness_Version(t *testing.T) {
	h := newHarness(t)

	stdout, stderr, err := h.run("version", "--dont-prettify")
	if err != nil || stdout != Version+"\n" || stderr != "" {
		t.Errorf("version = %q, %q, %v", stdout, stderr, err)
	}

	if calls := h.runner.Calls(); len(calls) != 0 {
		t.Errorf("version ran %+v, want nothing", calls)
	}
}

func TestDeps_RunnerFor(t *testing.T) {
	cmd := newRootCmd(deps{})

	var stdout, stderr bytes.Buffer

	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)

	r, ok := deps{}.runnerFor(cmd).(infra.ExecRunner)
	if !ok {
		t.Fatalf("runnerFor without a runner = %T, want an infra.ExecRunner", deps{}.runnerFor(cmd))
	}

	if r.Stdout != &stdout || r.Stderr != &stderr {
		t.Error("the ExecRunner is not on the command's streams")
	}

	fake := &infratest.Runner{}
	if got := (deps{runner: fake}).runnerFor(cmd); got != fake {
		t.Errorf("runnerFor = %v, want the fake", got)
	}
}
