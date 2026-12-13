package cmd_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/cmd"
)

// run builds the tree the way main does, points both streams at buffers, and
// executes. If a test cannot see the output, a command wrote to
// os.Stdout/os.Stderr directly and the wiring is wrong.
func run(t *testing.T, args ...string) (string, string, error) {
	t.Helper()

	var stdout, stderr bytes.Buffer

	root := cmd.NewRootCmd()
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	// Never nil: Cobra reads os.Args for nil, which holds the test binary's flags.
	root.SetArgs(append([]string{}, args...))

	err := root.Execute()

	return stdout.String(), stderr.String(), err
}

// The help is the CLI's surface: a command or flag that appears or goes away
// shows up in testdata/help.golden. Without arguments the root prints it too.
func TestRoot_Help(t *testing.T) {
	for _, args := range [][]string{nil, {"--help"}, {"help"}} {
		stdout, stderr, err := run(t, args...)
		if err != nil || stderr != "" {
			t.Fatalf("%v: %v, stderr %q", args, err, stderr)
		}

		cmd.AssertGolden(t, "help", stdout)
	}
}

// --debug turns slog on, on stderr; without it slog writes nothing (see the
// empty stderr the version tests assert).
func TestRoot_Debug(t *testing.T) {
	stdout, stderr, err := run(t, "--debug", "version", "--dont-prettify")
	if err != nil {
		t.Fatalf("--debug version: %v", err)
	}

	if stdout != cmd.Version+"\n" {
		t.Errorf("stdout = %q, want only the version", stdout)
	}

	if want := `level=DEBUG msg=running command="specs-agentic-mode version"`; !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q, want a line with %q", stderr, want)
	}
}

// A RunE on the root must not turn a typo into a silent help screen.
func TestRoot_UnknownCommandStillFails(t *testing.T) {
	if _, _, err := run(t, "bogus"); err == nil {
		t.Fatal("want an error for an unknown command, got none")
	}
}

// Without SilenceUsage every runtime failure drags the usage block along;
// without SilenceErrors Cobra prints its own copy next to main's.
func TestRoot_SilencesUsageAndErrors(t *testing.T) {
	root := cmd.NewRootCmd()
	if !root.SilenceUsage || !root.SilenceErrors {
		t.Fatalf("SilenceUsage = %v, SilenceErrors = %v, want both true", root.SilenceUsage, root.SilenceErrors)
	}

	_, stderr, err := run(t, "version", "extra")
	if err == nil {
		t.Fatal("want an error, got none")
	}

	if stderr != "" {
		t.Errorf("stderr = %q, want nothing; main owns the single print", stderr)
	}
}

// --version is local to the root: a subcommand has no version of its own.
func TestRoot_VersionFlagIsNotPersistent(t *testing.T) {
	_, _, err := run(t, "version", "--version")
	if err == nil || !strings.Contains(err.Error(), "unknown flag") {
		t.Errorf("error = %v, want an unknown flag", err)
	}
}
