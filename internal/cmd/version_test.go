package cmd_test

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/cmd"
)

// The version is the product of the command, so it belongs on stdout.
func TestVersion(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"prettified by default", []string{"version"}, "specs-agentic-mode version " + cmd.Version + "\n"},
		{"bare with --dont-prettify", []string{"version", "--dont-prettify"}, cmd.Version + "\n"},
		{"bare with the root --version", []string{"--version"}, cmd.Version + "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, err := run(t, tc.args...)
			if err != nil {
				t.Fatalf("%v: %v", tc.args, err)
			}

			if stdout != tc.want {
				t.Errorf("stdout = %q, want %q", stdout, tc.want)
			}

			if stderr != "" {
				t.Errorf("version narrated on stderr: %q", stderr)
			}
		})
	}
}

// Nothing injects Version under `go test`, so the fallback is what a build
// without -ldflags ships as.
func TestVersion_DefaultsToDev(t *testing.T) {
	if cmd.Version != "dev" {
		t.Errorf("Version = %q, want %q", cmd.Version, "dev")
	}
}

// The Dockerfile names the variable by its full path, in a string the compiler
// never checks. Renaming or moving Version would leave it injecting into
// nothing, and every build would silently ship as "dev".
func TestVersion_DockerfileInjectsThisVariable(t *testing.T) {
	const (
		module = "github.com/specsnl/specs-agentic-mode"
		want   = module + "/internal/cmd.Version"
	)

	content, err := os.ReadFile("../../Dockerfile")
	if err != nil {
		t.Fatalf("read the Dockerfile: %v", err)
	}

	// The Dockerfile builds the path from ${GO_MODULE}, so the module has to be
	// its default and the suffix has to follow the variable.
	for _, fragment := range []string{
		"ARG GO_MODULE=" + module + "\n",
		"${GO_MODULE}" + strings.TrimPrefix(want, module) + "=",
	} {
		if !strings.Contains(string(content), fragment) {
			t.Errorf("the Dockerfile lacks %q; a build from it would not inject %s and would ship as %q", fragment, want, "dev")
		}
	}
}

// A release is built by goreleaser, so its path is a second string the
// compiler never checks.
func TestVersion_GoreleaserInjectsThisVariable(t *testing.T) {
	const want = "-X github.com/specsnl/specs-agentic-mode/internal/cmd.Version={{ .Version }}"

	content, err := os.ReadFile("../../.goreleaser.yml")
	if err != nil {
		t.Fatalf("read .goreleaser.yml: %v", err)
	}

	if !strings.Contains(string(content), want) {
		t.Errorf(".goreleaser.yml lacks %q; a release would not inject the version and would ship as %q", want, "dev")
	}
}

// With a final tagged on the commit of its last release candidate, goreleaser
// picks between the two tags itself and can build the final as the candidate.
func TestVersion_ReleaseBuildsThePushedTag(t *testing.T) {
	const want = "GORELEASER_CURRENT_TAG: ${{ github.ref_name }}"

	content, err := os.ReadFile("../../.github/workflows/release.yml")
	if err != nil {
		t.Fatalf("read release.yml: %v", err)
	}

	if !strings.Contains(string(content), want) {
		t.Errorf("release.yml lacks %q; a tag on an already-released commit could be built as the other tag", want)
	}
}

// The release job holds the signing secrets, and a tag of an action can be moved
// to other code.
func TestVersion_ReleasePinsItsActionsByCommit(t *testing.T) {
	content, err := os.ReadFile("../../.github/workflows/release.yml")
	if err != nil {
		t.Fatalf("read release.yml: %v", err)
	}

	uses := regexp.MustCompile(`(?m)^\s*(?:- )?uses:.*$`).FindAllString(string(content), -1)
	if len(uses) == 0 {
		t.Fatal("release.yml uses no actions; does this test still find them?")
	}

	pinned := regexp.MustCompile(`@[0-9a-f]{40} # v\d+\.\d+\.\d+$`)
	for _, line := range uses {
		if !pinned.MatchString(line) {
			t.Errorf("release.yml has %q; want a commit hash with its version, as in `@<hash> # v1.2.3`", strings.TrimSpace(line))
		}
	}
}

func TestVersion_RejectsArguments(t *testing.T) {
	if _, _, err := run(t, "version", "extra"); err == nil {
		t.Fatal("want an error for an unexpected argument, got none")
	}
}
