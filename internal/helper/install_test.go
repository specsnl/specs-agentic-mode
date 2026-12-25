package helper_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/helper"
	"github.com/specsnl/specs-agentic-mode/internal/infra"
)

// rootStubs stand in for the programs that need root, or that differ between
// macOS and the Linux container.
var rootStubs = map[string]string{
	// The real modes, with the user running the test as root. The folders
	// around the fake root count as macOS's own.
	"stat": `for path; do :; done
case $path in
"$NOT_ROOTS") echo "501 755"; exit ;;
"$ROOT"/*) ;;
*) echo "0 755"; exit ;;
esac
if [ "$(uname)" = Darwin ]; then
	out=$(/usr/bin/stat "$@")
else
	[ "$1 $2" = "-f %u %Lp" ] || exit 64
	out=$(/usr/bin/stat -c '%u %a' "$path")
fi
[ "${out% *}" = "$(id -u)" ] && out="0 ${out#* }"
echo "$out"`,
	"install": `[ "$1 $2 $3 $4" = "-o root -g wheel" ] || exit 64
shift 4
exec /usr/bin/install "$@"`,
	"visudo": `[ "$1" = -cf ] || exit 64
cat "$2" >"$CHECKED" || exit 65
[ -z "$VISUDO_REJECTS" ]`,
}

// fakeRoot is a directory that stands in for / when a script that runs as root
// runs in a test.
type fakeRoot struct {
	t    *testing.T
	root string
	bin  string
	// checked is a copy of the rule visudo checked last.
	checked string
}

func newFakeRoot(t *testing.T) fakeRoot {
	t.Helper()

	// Without links: on macOS the temporary directory is behind one.
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	r := fakeRoot{t: t, root: filepath.Join(dir, "root"), bin: filepath.Join(dir, "bin"), checked: filepath.Join(dir, "checked")}
	r.mkdir("/usr/local", 0o755)
	r.mkdir("/etc/sudoers.d", 0o755)

	if err := os.Mkdir(r.bin, 0o755); err != nil {
		t.Fatal(err)
	}

	for name, body := range rootStubs {
		if err := os.WriteFile(filepath.Join(r.bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil { //nolint:gosec // a stub
			t.Fatal(err)
		}
	}

	return r
}

// path is where a path of the Mac is in the fake root.
func (r fakeRoot) path(p string) string { return filepath.Join(r.root, p) }

func (r fakeRoot) mkdir(p string, mode os.FileMode) {
	r.t.Helper()

	if err := os.MkdirAll(r.path(p), 0o755); err != nil {
		r.t.Fatal(err)
	}

	// Again, since the umask applies to MkdirAll.
	if err := os.Chmod(r.path(p), mode); err != nil {
		r.t.Fatal(err)
	}
}

// run runs a copy of script whose paths are in the fake root, and returns its
// exit code and stderr. Only the copy can be pointed elsewhere: the real script
// has the paths in its text.
func (r fakeRoot) run(script string, env []string, args ...string) (int, string) {
	r.t.Helper()

	script = strings.NewReplacer(
		"/usr/local", r.path("/usr/local"),
		"/etc/sudoers.d", r.path("/etc/sudoers.d"),
	).Replace(script)

	var stderr bytes.Buffer

	envArgs := append([]string{
		"-i", "PATH=" + r.bin + ":/usr/bin:/bin", "ROOT=" + r.root, "CHECKED=" + r.checked, "NOT_ROOTS=", "VISUDO_REJECTS=",
	}, env...)
	envArgs = append(envArgs, "/bin/sh", "-c", script, "specs-agentic-mode")

	err := infra.ExecRunner{Stdout: io.Discard, Stderr: &stderr}.Run(r.t.Context(),
		infra.Command{Name: "/usr/bin/env", Args: append(envArgs, args...)})
	if err == nil {
		return 0, stderr.String()
	}

	code, ok := infra.ExitCode(err)
	if !ok {
		r.t.Fatal(err)
	}

	return code, stderr.String()
}

// install runs InstallScript with script and rule as what it installs.
func (r fakeRoot) install(script, rule []byte, env ...string) (int, string) {
	r.t.Helper()

	dir := r.t.TempDir()
	scriptPath, rulePath := filepath.Join(dir, "helper"), filepath.Join(dir, "sudoers")

	for path, data := range map[string][]byte{scriptPath: script, rulePath: rule} {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			r.t.Fatal(err)
		}
	}

	return r.run(helper.InstallScript, env, scriptPath, rulePath)
}

// assertFile checks that the file at p holds exactly want, with mode.
func (r fakeRoot) assertFile(p string, want []byte, mode os.FileMode) {
	r.t.Helper()

	info, err := os.Stat(r.path(p))
	if err != nil {
		r.t.Error(err)

		return
	}

	if info.Mode() != mode {
		r.t.Errorf("%s has mode %v, want %v", p, info.Mode(), mode)
	}

	if got, err := os.ReadFile(r.path(p)); err != nil || !bytes.Equal(got, want) {
		r.t.Errorf("%s = %q, %v; want %q", p, got, err, want)
	}
}

// assertOnly checks that the files in the fake root are want and no others.
func (r fakeRoot) assertOnly(want ...string) {
	r.t.Helper()

	var got []string

	err := filepath.WalkDir(r.root, func(path string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			got = append(got, strings.TrimPrefix(path, r.root))
		}

		return err
	})
	if err != nil {
		r.t.Fatal(err)
	}

	// WalkDir goes in lexical order, so /etc comes first.
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		r.t.Errorf("the files are %q, want %q", got, want)
	}
}

func sudoers(t *testing.T) []byte {
	t.Helper()

	rule, err := helper.Sudoers("alice")
	if err != nil {
		t.Fatal(err)
	}

	return rule
}

func TestInstallScript(t *testing.T) {
	r := newFakeRoot(t)
	rule := sudoers(t)

	if code, stderr := r.install(helper.Script, rule); code != 0 || stderr != "" {
		t.Fatalf("install: exit %d, stderr %q", code, stderr)
	}

	r.assertOnly(helper.SudoersPath, helper.Path)
	r.assertFile(helper.Path, helper.Script, 0o755)
	r.assertFile(helper.SudoersPath, rule, 0o440)

	if checked, err := os.ReadFile(r.checked); err != nil || !bytes.Equal(checked, rule) {
		t.Errorf("visudo checked %q, %v; want the rule", checked, err)
	}
}

// A clean Mac may have no /usr/local at all.
func TestInstallScript_NoUsrLocal(t *testing.T) {
	r := newFakeRoot(t)

	if err := os.Remove(r.path("/usr/local")); err != nil {
		t.Fatal(err)
	}

	if code, stderr := r.install(helper.Script, sudoers(t)); code != 0 {
		t.Fatalf("install: exit %d, stderr %q", code, stderr)
	}

	r.assertOnly(helper.SudoersPath, helper.Path)

	if info, err := os.Stat(r.path("/usr/local/libexec")); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("/usr/local/libexec = %v, %v; want mode 0755", info, err)
	}
}

func TestInstallScript_Update(t *testing.T) {
	r := newFakeRoot(t)

	if code, stderr := r.install([]byte("an older and longer helper"), []byte("an older rule\n")); code != 0 {
		t.Fatalf("the first install: exit %d, stderr %q", code, stderr)
	}

	rule := sudoers(t)
	if code, stderr := r.install(helper.Script, rule); code != 0 || stderr != "" {
		t.Fatalf("the update: exit %d, stderr %q", code, stderr)
	}

	r.assertOnly(helper.SudoersPath, helper.Path)
	r.assertFile(helper.Path, helper.Script, 0o755)
	r.assertFile(helper.SudoersPath, rule, 0o440)
}

func TestInstallScript_RefusesAnUnsafeFolder(t *testing.T) {
	const local, libexec = "/usr/local", "/usr/local/libexec"

	tests := []struct {
		name     string
		dir      string
		mode     os.FileMode
		notRoots bool
	}{
		{"group-writable", local, 0o775, false},
		{"world-writable", local, 0o757, false},
		{"libexec group-writable", libexec, 0o775, false},
		{"not root's", local, 0o755, true},
		{"libexec not root's", libexec, 0o755, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newFakeRoot(t)
			r.mkdir(tt.dir, tt.mode)

			var env []string
			if tt.notRoots {
				env = append(env, "NOT_ROOTS="+r.path(tt.dir))
			}

			code, stderr := r.install(helper.Script, sudoers(t), env...)
			if code != 1 || !strings.Contains(stderr, r.path(tt.dir)+" must be owned by root and writable by root only") {
				t.Errorf("install: exit %d, stderr %q; want a refusal that names %s", code, stderr, tt.dir)
			}

			r.assertOnly()
		})
	}
}

func TestInstallScript_VisudoRejects(t *testing.T) {
	r := newFakeRoot(t)

	code, stderr := r.install(helper.Script, sudoers(t), "VISUDO_REJECTS=1")
	if code != 1 || !strings.Contains(stderr, "doesn't pass visudo") {
		t.Errorf("install: exit %d, stderr %q; want a refusal", code, stderr)
	}

	r.assertOnly()
}

// A refused update leaves the helper and the rule that were there.
func TestInstallScript_VisudoRejectsAnUpdate(t *testing.T) {
	r := newFakeRoot(t)
	oldHelper, oldRule := []byte("an older helper\n"), []byte("an older rule\n")

	if code, stderr := r.install(oldHelper, oldRule); code != 0 {
		t.Fatalf("the first install: exit %d, stderr %q", code, stderr)
	}

	if code, _ := r.install(helper.Script, sudoers(t), "VISUDO_REJECTS=1"); code != 1 {
		t.Errorf("the update: exit %d, want 1", code)
	}

	r.assertOnly(helper.SudoersPath, helper.Path)
	r.assertFile(helper.Path, oldHelper, 0o755)
	r.assertFile(helper.SudoersPath, oldRule, 0o440)
}

func TestUninstallScript(t *testing.T) {
	r := newFakeRoot(t)

	if code, stderr := r.install(helper.Script, sudoers(t)); code != 0 {
		t.Fatalf("install: exit %d, stderr %q", code, stderr)
	}

	other := "/etc/sudoers.d/other"
	if err := os.WriteFile(r.path(other), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	// The second time the files are already gone.
	for range 2 {
		if code, stderr := r.run(helper.UninstallScript, nil); code != 0 || stderr != "" {
			t.Errorf("uninstall: exit %d, stderr %q", code, stderr)
		}

		r.assertOnly(other)
	}

	if _, err := os.Stat(r.path("/usr/local")); errors.Is(err, os.ErrNotExist) {
		t.Error("uninstall removed /usr/local")
	}
}
