package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/specsnl/specs-agentic-mode/internal/claude"
	"github.com/specsnl/specs-agentic-mode/internal/helper"
	"github.com/specsnl/specs-agentic-mode/internal/infra"
	"github.com/specsnl/specs-agentic-mode/internal/infra/infratest"
	"github.com/specsnl/specs-agentic-mode/internal/launchd"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

func TestInstall(t *testing.T) {
	h := newHarness(t)
	own := h.mac.State().Settings

	stdout, stderr, err := h.run("install")
	if err != nil || stderr != "" {
		t.Fatalf("install: %v, stderr %q", err, stderr)
	}

	assertGolden(t, "install", strings.ReplaceAll(stdout, h.home, "$HOME"))

	base, err := h.store().LoadBase()
	if err != nil || !reflect.DeepEqual(base.Settings, own) || !base.SavedAt.Equal(h.now) {
		t.Errorf("base = %+v, %v; want the Mac's own settings", base, err)
	}

	active, ok, err := h.store().LoadActive()
	if !ok || err != nil || active.Profile != "laptop" {
		t.Errorf("active = %+v, %v, %v; want the fallback profile", active, ok, err)
	}

	rule, err := helper.Sudoers("alice")
	if err != nil {
		t.Fatal(err)
	}

	// Their text, not files: another program of the user could change those
	// while sudo waits for the password.
	want := []string{"/bin/sh", "-c", helper.InstallScript, "specs-agentic-mode", string(helper.Script), string(rule)}
	if calls := h.sudoCalls(); len(calls) != 1 || !slices.Equal(calls[0].Command.Args, want) {
		t.Errorf("sudo ran %+v, want %q", calls, want)
	}

	plist, err := os.ReadFile(launchd.PlistPath(h.home))
	if err != nil || !strings.Contains(string(plist), "<string>/opt/homebrew/bin/specs-agentic-mode</string>") {
		t.Errorf("plist = %s, %v; want the Homebrew link, not the Caskroom", plist, err)
	}

	if strings.Contains(string(plist), "EnvironmentVariables") {
		t.Errorf("the plist sets variables the shell doesn't: %s", plist)
	}

	if calls := h.mac.HelperCalls(); calls != nil {
		t.Errorf("install changed settings: %q", calls)
	}
}

// A second install keeps the base: it is the Mac's own settings, and the live
// ones may be a profile's by now.
func TestInstall_KeepsTheBase(t *testing.T) {
	h := newHarness(t)
	h.installed("server")

	before, _ := h.store().LoadBase()

	stdout, _, err := h.run("install")
	if err != nil {
		t.Fatalf("install: %v", err)
	}

	after, _ := h.store().LoadBase()
	if !reflect.DeepEqual(before, after) || !strings.Contains(stdout, "Kept the base saved on 2026-12-01") {
		t.Errorf("the base changed, or install didn't say: %q", stdout)
	}

	if active, _, _ := h.store().LoadActive(); active.Profile != "server" {
		t.Errorf("install changed the active profile to %s", active.Profile)
	}

	if len(h.sudoCalls()) != 1 {
		t.Error("install didn't update the helper")
	}
}

func TestInstall_RefusesAServerAsTheBase(t *testing.T) {
	h := newHarness(t)
	h.mac.Set(func(st *mac.State) {
		st.Settings.DisableSleep = true
		st.Settings.Power[mac.Power]["sleep"] = 0
	})

	_, _, err := h.run("install")
	if !errors.Is(err, ErrLooksLikeServer) {
		t.Fatalf("install = %v, want ErrLooksLikeServer", err)
	}

	if _, err := h.store().LoadBase(); !errors.Is(err, state.ErrNotInstalled) {
		t.Errorf("a base was saved: %v", err)
	}

	if len(h.sudoCalls()) != 0 {
		t.Error("install ran sudo after refusing")
	}
}

// Only one of the two is a Mac's own setting, not a server.
func TestLooksLikeServer(t *testing.T) {
	s := mac.Settings{Power: map[mac.Source]mac.Values{mac.Power: {"sleep": 0}, mac.Battery: {"sleep": 1}}}
	if looksLikeServer(s) {
		t.Error("idle sleep off alone looks like a server")
	}

	s.DisableSleep = true
	if !looksLikeServer(s) {
		t.Error("idle sleep off and disablesleep on don't look like a server")
	}

	s.Power[mac.Power]["sleep"] = 10
	if looksLikeServer(s) {
		t.Error("disablesleep on alone looks like a server")
	}
}

func TestInstall_NotAsRoot(t *testing.T) {
	h := newHarness(t)
	h.uid = 0

	if _, _, err := h.run("install"); err == nil || !strings.Contains(err.Error(), "not as root") {
		t.Errorf("install as root = %v", err)
	}
}

func TestInstall_SudoFails(t *testing.T) {
	h := newHarness(t)
	h.mac.Other = func(infratest.Call) ([]byte, error) { return nil, infratest.ExitError{Code: 1} }

	if _, _, err := h.run("install"); err == nil || !strings.Contains(err.Error(), "sudo") {
		t.Errorf("install = %v, want the sudo failure", err)
	}
}

// The watcher uses the directories of the shell that ran install.
func TestInstall_WatcherDirectories(t *testing.T) {
	h := newHarness(t)
	h.env["XDG_STATE_HOME"] = filepath.Join(h.home, "a & b")
	h.env["CLAUDE_CONFIG_DIR"] = filepath.Join(h.home, "claude")
	h.env["XDG_CONFIG_HOME"] = "relative"

	if _, _, err := h.run("install"); err != nil {
		t.Fatal(err)
	}

	plist, err := os.ReadFile(launchd.PlistPath(h.home))
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"<key>XDG_STATE_HOME</key>\n\t\t<string>" + h.home + "/a &amp; b</string>",
		"<key>CLAUDE_CONFIG_DIR</key>\n\t\t<string>" + h.home + "/claude</string>",
	} {
		if !strings.Contains(string(plist), want) {
			t.Errorf("the plist lacks %q:\n%s", want, plist)
		}
	}

	if strings.Contains(string(plist), "XDG_CONFIG_HOME") {
		t.Errorf("the plist has a relative XDG_CONFIG_HOME:\n%s", plist)
	}
}

// failBootstrap answers launchctl bootstrap as it does while launchd still
// stops the old watcher, until works says it's gone, and counts the tries.
func (h *harness) failBootstrap(works func(try int) bool) *int {
	tries := new(int)
	handle := h.runner.Handle

	h.runner.Handle = func(c infratest.Call) ([]byte, error) {
		if c.Command.Name != mac.Launchctl || c.Command.Args[0] != "bootstrap" {
			return handle(c)
		}

		*tries++
		if works(*tries) {
			return handle(c)
		}

		_, _ = io.WriteString(c.Command.Stderr, "Bootstrap failed: 5: Input/output error\n")

		return nil, infratest.ExitError{Code: 5}
	}

	return tries
}

// launchd may still be stopping the old watcher, for up to 5 seconds.
func TestInstall_RetriesBootstrap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.installed("server")

		start := time.Now()
		tries := h.failBootstrap(func(int) bool { return time.Since(start) > 5*time.Second })

		stdout, stderr, err := h.run("install")
		if err != nil || stderr != "" {
			t.Fatalf("install = %v, stderr %q", err, stderr)
		}

		if *tries < 2 || !strings.Contains(stdout, "Started the watcher") {
			t.Errorf("%d tries, stdout %q", *tries, stdout)
		}
	})
}

func TestInstall_BootstrapKeepsFailing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.installed("server")
		h.failBootstrap(func(int) bool { return false })

		start := time.Now()

		stdout, stderr, err := h.run("install")
		if code, ok := infra.ExitCode(err); !ok || code != 5 || strings.Contains(stdout, "Started the watcher") {
			t.Errorf("install = %v, stdout %q", err, stdout)
		}

		if stderr != "Bootstrap failed: 5: Input/output error\n" {
			t.Errorf("stderr = %q, want launchctl's message once", stderr)
		}

		if took := time.Since(start); took != bootstrapTimeout {
			t.Errorf("gave up after %s, want %s", took, bootstrapTimeout)
		}
	})
}

func TestInstall_BootstrapStopsOnCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.installed("server")

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		tries := h.failBootstrap(func(try int) bool {
			if try == 2 {
				cancel()
			}

			return false
		})

		if _, _, err := h.runContext(ctx, "install"); !errors.Is(err, context.Canceled) || *tries != 2 {
			t.Errorf("install = %v after %d tries, want it to stop after 2", err, *tries)
		}
	})
}

func TestUninstall(t *testing.T) {
	h := newHarness(t)
	h.installed("server")

	plist := launchd.PlistPath(h.home)
	if err := os.MkdirAll(filepath.Dir(plist), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(plist, []byte("<plist/>"), 0o600); err != nil {
		t.Fatal(err)
	}

	log := h.watcherLog("2026-12-01 09:00:00 watching\n")

	other := filepath.Join(filepath.Dir(launchd.LogDir(h.home)), "other.log")
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	handle := h.runner.Handle
	h.runner.Handle = func(c infratest.Call) ([]byte, error) {
		if _, err := os.Stat(log); h.watching && err != nil {
			t.Errorf("before %s, with the watcher running: %v", c.Command, err)
		}

		return handle(c)
	}

	base, _ := h.store().LoadBase()

	stdout, _, err := h.run("uninstall")
	if err != nil {
		t.Fatalf("uninstall: %v", err)
	}

	assertGolden(t, "uninstall", strings.ReplaceAll(stdout, h.home, "$HOME"))

	if got := h.mac.State().Settings; !reflect.DeepEqual(got, base.Settings) {
		t.Errorf("the Mac = %+v, want the base %+v", got, base.Settings)
	}

	calls := h.mac.HelperCalls()
	if last := calls[len(calls)-1]; last[0] != "wake-cancel" {
		t.Errorf("the last helper call is %q, want wake-cancel", last)
	}

	if first := h.changes()[0]; first != "bootout" || h.watching {
		t.Errorf("uninstall starts with %q, watching %v; want the watcher stopped first", first, h.watching)
	}

	if sudo := h.sudoCalls(); len(sudo) != 1 || sudo[0].Command.Args[2] != helper.UninstallScript {
		t.Errorf("sudo = %+v, want the uninstall script", sudo)
	}

	for _, path := range []string{h.store().Dir, launchd.PlistPath(h.home), filepath.Dir(log)} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is still there", path)
		}
	}

	if _, err := os.Stat(other); err != nil {
		t.Errorf("uninstall removed another program's log: %v", err)
	}
}

// inServer switches to server, which turns the plugin crit off, and returns
// Claude Code's settings file.
func (h *harness) inServer() string {
	h.t.Helper()

	h.installPlugins("crit@example-market")
	path := h.claudeSettings(userSettings)
	h.installed("laptop")

	if _, _, err := h.run("use", "server"); err != nil {
		h.t.Fatal(err)
	}

	h.runner = &infratest.Runner{Handle: h.runner.Handle}

	return path
}

// watcherLog writes the watcher's log and returns its path.
func (h *harness) watcherLog(data string) string {
	h.t.Helper()

	path := launchd.LogPath(h.home)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		h.t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		h.t.Fatal(err)
	}

	return path
}

// files returns the contents of Claude Code's settings and of every file in the
// state directory.
func (h *harness) files(settings string) map[string]string {
	h.t.Helper()

	entries, err := os.ReadDir(h.store().Dir)
	if err != nil {
		h.t.Fatal(err)
	}

	files := map[string]string{settings: readFile(h.t, settings)}
	for _, e := range entries {
		files[e.Name()] = readFile(h.t, h.store().Path(e.Name()))
	}

	return files
}

// changes returns the calls that change something, shortened: what launchctl
// does, the helper's arguments, and the scripts run as root.
func (h *harness) changes() []string {
	var changes []string

	for _, c := range h.runner.Calls() {
		switch args := c.Command.Args; {
		case c.Command.Name == mac.Launchctl && args[0] != "print":
			changes = append(changes, args[0])
		case c.Command.Name == sudo && c.Interactive:
			changes = append(changes, "sudo")
		case c.Command.Name == sudo:
			changes = append(changes, strings.Join(args[2:], " "))
		}
	}

	return changes
}

func TestUninstall_OverSSH(t *testing.T) {
	for name, connect := range map[string]func(h *harness){
		"ssh": func(h *harness) { h.env["SSH_CONNECTION"] = "192.0.2.1 50000 192.0.2.2 22" },
		"herdr": func(h *harness) {
			h.env["HC_TERMINAL_ID"] = "t1"
			h.processes = []string{sshConnection}
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			settings := h.inServer() // SSH on; the base has it off
			before := h.files(settings)
			connect(h)

			if _, _, err := h.run("uninstall"); !errors.Is(err, ErrWouldCutOff) {
				t.Fatalf("uninstall = %v, want ErrWouldCutOff", err)
			}

			if got := h.files(settings); !maps.Equal(got, before) || h.changes() != nil {
				t.Errorf("after refusing, files = %q and changes = %q; want %q and none", got, h.changes(), before)
			}

			if _, _, err := h.run("uninstall", "--force"); err != nil || h.mac.State().Settings.SSH {
				t.Errorf("uninstall --force = %v, ssh %v", err, h.mac.State().Settings.SSH)
			}
		})
	}
}

func TestUninstall_InHerdrAtTheMac(t *testing.T) {
	h := newHarness(t)
	h.inServer()
	h.env["HC_TERMINAL_ID"] = "t1"

	if _, _, err := h.run("uninstall"); err != nil {
		t.Errorf("uninstall without an SSH connection = %v", err)
	}
}

func TestUninstall_HelperMissing(t *testing.T) {
	h := newHarness(t)
	settings := h.inServer()
	before := h.files(settings)

	if err := os.Remove(h.helper); err != nil {
		t.Fatal(err)
	}

	if _, _, err := h.run("uninstall"); err == nil || !strings.Contains(err.Error(), "helper is missing") {
		t.Errorf("uninstall = %v", err)
	}

	if got := h.files(settings); !maps.Equal(got, before) || h.changes() != nil {
		t.Errorf("after refusing, files = %q and changes = %q; want %q and none", got, h.changes(), before)
	}
}

func TestUninstall_InvalidSettings(t *testing.T) {
	h := newHarness(t)
	settings := h.inServer()
	h.claudeSettings("{\n  \"theme\": \"dark\",\n}\n")

	before := h.files(settings)

	if _, _, err := h.run("uninstall"); !errors.Is(err, claude.ErrSettings) {
		t.Errorf("uninstall = %v, want claude.ErrSettings", err)
	}

	if got := h.files(settings); !maps.Equal(got, before) || h.changes() != nil {
		t.Errorf("after refusing, files = %q and changes = %q; want %q and none", got, h.changes(), before)
	}
}

// A settings file that reads fine but can't be written only shows when sam
// writes it: nothing else has changed by then, and the watcher runs again.
func TestUninstall_SettingsNotWritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write everywhere")
	}

	h := newHarness(t)
	settings := h.inServer()
	before := h.files(settings)

	if err := os.Chmod(filepath.Dir(settings), 0o500); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { os.Chmod(filepath.Dir(settings), 0o700) }) //nolint:errcheck,gosec // the temporary directory's cleanup reports it

	if _, _, err := h.run("uninstall"); !errors.Is(err, os.ErrPermission) {
		t.Errorf("uninstall = %v, want os.ErrPermission", err)
	}

	if got := h.files(settings); !maps.Equal(got, before) {
		t.Errorf("files = %q, want %q", got, before)
	}

	if want := []string{"bootout", "bootout", "bootstrap"}; !slices.Equal(h.changes(), want) || !h.watching {
		t.Errorf("changes = %q, watching %v; want %q", h.changes(), h.watching, want)
	}
}

// launchctl bootout returns while the watcher still finishes a check, which can
// switch: nothing is restored before it's gone, and then from what it left.
func TestUninstall_WaitsForTheWatcher(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.inServer()

		polls := 0
		handle := h.runner.Handle
		h.runner.Handle = func(c infratest.Call) ([]byte, error) {
			switch {
			case slices.Contains(c.Command.Args, "bootout"):
				polls = 3

				return nil, nil
			case polls > 0 && slices.Equal(c.Command.Args, []string{"print", launchd.Target(h.uid)}):
				if polls--; polls == 0 {
					h.watching = false
					h.mac.Set(func(st *mac.State) { st.Settings.Power[mac.Battery]["displaysleep"] = 42 })
				}
			case h.watching && c.Command.Name == sudo:
				t.Errorf("%s runs before the watcher is gone", c.Command)
			}

			return handle(c)
		}

		base, _ := h.store().LoadBase()

		if _, _, err := h.run("uninstall"); err != nil {
			t.Fatal(err)
		}

		if got := h.mac.State().Settings; !reflect.DeepEqual(got, base.Settings) {
			t.Errorf("the Mac = %+v, want the base %+v", got, base.Settings)
		}
	})
}

func TestUninstall_WatcherKeepsRunning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		settings := h.inServer()
		before := h.files(settings)

		handle := h.runner.Handle
		h.runner.Handle = func(c infratest.Call) ([]byte, error) {
			if slices.Contains(c.Command.Args, "bootout") {
				return nil, infratest.ExitError{Code: 36}
			}

			return handle(c)
		}

		if _, _, err := h.run("uninstall"); err == nil || !strings.Contains(err.Error(), "it still runs after 30s") {
			t.Errorf("uninstall = %v, want a timeout", err)
		}

		want := []string{"bootout", "bootout", "bootstrap"}
		if got := h.files(settings); !maps.Equal(got, before) || !slices.Equal(h.changes(), want) {
			t.Errorf("files = %q, changes = %q; want %q and %q", got, h.changes(), before, want)
		}
	})
}

// contextRunner runs nothing once the context is cancelled, like
// infra.ExecRunner.
type contextRunner struct{ infra.Runner }

func (r contextRunner) Output(ctx context.Context, c infra.Command) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	return r.Runner.Output(ctx, c)
}

func (r contextRunner) Run(ctx context.Context, c infra.Command) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}

	return r.Runner.Run(ctx, c)
}

// After a failure at any step the watcher runs again, if it did before, and
// a second uninstall finishes the job.
func TestUninstall_Fails(t *testing.T) {
	boom := errors.New("boom")

	for _, step := range []string{"bootout", "pmset", "wake-cancel", helper.UninstallScript} {
		for _, tt := range []struct {
			name              string
			watching, ctrlC   bool
			bootstrapFails    bool
			wantErr           error
			wantWatching      bool
			wantStderrWarning bool
		}{
			{name: "fails", watching: true, wantErr: boom, wantWatching: true},
			{name: "Ctrl-C", watching: true, ctrlC: true, wantErr: context.Canceled, wantWatching: true},
			{name: "no watcher", wantErr: boom},
			{name: "restart fails", watching: true, bootstrapFails: true, wantErr: boom, wantStderrWarning: true},
		} {
			if step == "bootout" && !tt.ctrlC {
				continue // a failing bootout is left to the wait
			}

			t.Run(strings.Fields(step)[0]+" "+tt.name, func(t *testing.T) {
				h := newHarness(t)
				settings := h.inServer()
				h.watching = tt.watching
				base, _ := h.store().LoadBase()

				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				handle := h.runner.Handle
				failing := true
				h.runner.Handle = func(c infratest.Call) ([]byte, error) {
					switch {
					case failing && tt.bootstrapFails && slices.Contains(c.Command.Args, "bootstrap"):
						return nil, errors.New("no bootstrap")
					case failing && c.Command.Name != mac.PMSet && slices.Contains(c.Command.Args, step):
						if tt.ctrlC {
							cancel()

							return nil, ctx.Err()
						}

						return nil, boom
					}

					return handle(c)
				}

				d := h.deps()
				d.runner = contextRunner{h.runner}

				var stderr bytes.Buffer

				root := newRootCmd(d)
				root.SetOut(io.Discard)
				root.SetErr(&stderr)
				root.SetArgs([]string{"uninstall"})

				if err := root.ExecuteContext(ctx); !errors.Is(err, tt.wantErr) {
					t.Errorf("uninstall = %v, want %v", err, tt.wantErr)
				}

				if h.watching != tt.wantWatching || strings.Contains(stderr.String(), "no bootstrap") != tt.wantStderrWarning {
					t.Errorf("watching = %v, want %v; stderr %q", h.watching, tt.wantWatching, stderr.String())
				}

				if !tt.watching && slices.Contains(h.changes(), "bootstrap") {
					t.Error("uninstall started a watcher that didn't run")
				}

				failing = false

				if _, _, err := h.run("uninstall"); err != nil {
					t.Fatalf("a second uninstall = %v", err)
				}

				if got := h.mac.State().Settings; !reflect.DeepEqual(got, base.Settings) {
					t.Errorf("the Mac = %+v, want the base %+v", got, base.Settings)
				}

				if got := readFile(t, settings); got != userSettings {
					t.Errorf("the Claude Code settings = %s", got)
				}

				if h.watching {
					t.Error("the watcher still runs")
				}
			})
		}
	}
}

// Removing the state fails after the helper is gone: a second uninstall has
// nothing to restore, so it doesn't need the helper.
func TestUninstall_FailsAfterTheHelperIsGone(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write everywhere")
	}

	h := newHarness(t)
	h.inServer()

	parent := filepath.Dir(h.store().Dir)
	if err := os.Chmod(parent, 0o500); err != nil {
		t.Fatal(err)
	}

	_, _, err := h.run("uninstall")

	if err := os.Chmod(parent, 0o700); err != nil {
		t.Fatal(err)
	}

	if !errors.Is(err, os.ErrPermission) || !h.watching {
		t.Errorf("uninstall = %v, watching %v; want os.ErrPermission and the watcher back", err, h.watching)
	}

	// The base goes with the state, or not: put it back to need the check.
	if err := h.store().SaveBase(state.Base{Settings: h.mac.State().Settings, SavedAt: h.now}); err != nil {
		t.Fatal(err)
	}

	if _, _, err := h.run("uninstall"); err != nil {
		t.Errorf("a second uninstall = %v", err)
	}
}

func TestStatus_HelperOlder(t *testing.T) {
	h := newHarness(t)
	h.installed("laptop")

	embedded := helper.Version
	helper.Version = embedded + 1

	t.Cleanup(func() { helper.Version = embedded })

	stdout, _, err := h.run("status")
	if err != nil {
		t.Fatal(err)
	}

	want := fmt.Sprintf("warning: the installed helper is version %d, older than this sam's %d: `sam install` updates it", embedded, embedded+1)
	if !strings.Contains(stdout, want) {
		t.Errorf("status doesn't warn about the old helper:\n%s", stdout)
	}
}
