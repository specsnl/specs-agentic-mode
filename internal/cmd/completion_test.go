package cmd

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestCompletion_Zsh(t *testing.T) {
	h := newHarness(t)

	stdout, _, err := h.run("completion", "zsh")
	if err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(stdout, "\n")
	if lines[0] != "#compdef specs-agentic-mode sam" || lines[1] != "compdef _specs-agentic-mode specs-agentic-mode sam" {
		t.Errorf("zsh starts with %q", lines[:2])
	}
}

func TestCompletion_Bash(t *testing.T) {
	h := newHarness(t)

	stdout, _, err := h.run("completion", "bash")
	if err != nil {
		t.Fatal(err)
	}

	completes := regexp.MustCompile(`(?m)^\s*complete .*-F __start_specs-agentic-mode (.*)$`).FindAllStringSubmatch(stdout, -1)
	if len(completes) == 0 {
		t.Fatal("bash has no complete line")
	}

	for _, c := range completes {
		if c[1] != "specs-agentic-mode sam" {
			t.Errorf("bash completes %q, want both names", c[1])
		}
	}
}

func TestCompletion_Fish(t *testing.T) {
	h := newHarness(t)

	stdout, _, err := h.run("completion", "fish")
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(stdout, "complete -c specs-agentic-mode ") ||
		!strings.HasSuffix(stdout, "complete -c sam -w specs-agentic-mode\n") {
		t.Errorf("fish doesn't wrap sam:\n%s", stdout[max(0, len(stdout)-300):])
	}
}

func TestCompletion_Errors(t *testing.T) {
	h := newHarness(t)

	for _, args := range [][]string{{"completion"}, {"completion", "powershell"}} {
		if _, _, err := h.run(args...); err == nil {
			t.Errorf("%v succeeds", args)
		}
	}

	if h.runner.Calls() != nil {
		t.Error("completion ran the check")
	}
}

// The cask links the binary as every alias, and nothing else.
func TestAliases_MatchTheCask(t *testing.T) {
	data, err := os.ReadFile("../../.goreleaser.yml")
	if err != nil {
		t.Fatal(err)
	}

	var got []string

	for _, m := range regexp.MustCompile(`binary "specs-agentic-mode", target: "([^"]+)"`).FindAllStringSubmatch(string(data), -1) {
		got = append(got, m[1])
	}

	if !slices.Equal(got, Aliases) {
		t.Errorf(".goreleaser.yml links %q, Aliases is %q", got, Aliases)
	}

	if !strings.Contains(string(data), "args: [completion]") {
		t.Error(".goreleaser.yml doesn't generate the completions")
	}

	// fish loads a completion by command name: every alias needs its own file.
	for _, alias := range Aliases {
		want := `generate_completions_from_executable "specs-agentic-mode", "completion", base_name: "` + alias + `", shells: [:fish]`
		if !strings.Contains(string(data), want) {
			t.Errorf(".goreleaser.yml doesn't generate %s.fish: no %s", alias, want)
		}
	}
}
