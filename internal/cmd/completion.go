package cmd

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
)

// Aliases are the other names the binary is installed by: the cask links it
// as each of them too (.goreleaser.yml), and the completion scripts register
// them.
var Aliases = []string{"sam"}

func newCompletionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "completion bash|zsh|fish",
		Short: "Print the shell completion script, for specs-agentic-mode and sam",
		Long: `Print the completion script for bash, zsh or fish. It completes both names,
specs-agentic-mode and ` + strings.Join(Aliases, ", ") + `, and the profile names of ` + "`use`" + `.

The Homebrew cask installs the scripts. Without it:

  bash: source <(specs-agentic-mode completion bash)
  zsh:  specs-agentic-mode completion zsh > "${fpath[1]}/_specs-agentic-mode"
  fish: specs-agentic-mode completion fish > ~/.config/fish/completions/specs-agentic-mode.fish
        specs-agentic-mode completion fish > ~/.config/fish/completions/sam.fish

fish loads a completion by command name, so it needs the script under both names.`,
		Args:      cobra.ExactArgs(1),
		ValidArgs: []string{"bash", "zsh", "fish"},
		RunE: func(cmd *cobra.Command, args []string) error {
			return writeCompletion(cmd.OutOrStdout(), cmd.Root(), args[0])
		},
	}
}

func writeCompletion(w io.Writer, root *cobra.Command, shell string) error {
	name := root.Name()

	var buf bytes.Buffer

	switch shell {
	case "bash":
		if err := root.GenBashCompletionV2(&buf, true); err != nil {
			return fmt.Errorf("generate the bash completion: %w", err)
		}

		// complete ... -F __start_<name> <name>: the same function for the aliases.
		start := "-F __start_" + name + " " + name + "\n"
		script := strings.ReplaceAll(buf.String(), start, strings.TrimSuffix(start, "\n")+" "+strings.Join(Aliases, " ")+"\n")
		_, err := io.WriteString(w, script)

		return err //nolint:wrapcheck // a write to the command's stream
	case "zsh":
		if err := root.GenZshCompletion(&buf); err != nil {
			return fmt.Errorf("generate the zsh completion: %w", err)
		}

		// #compdef on line 1 registers the names when the script is autoloaded
		// from $fpath; compdef on line 2 when it's sourced.
		names := name + " " + strings.Join(Aliases, " ")
		script := strings.Replace(buf.String(), "#compdef "+name+"\n", "#compdef "+names+"\n", 1)
		script = strings.Replace(script, "compdef _"+name+" "+name+"\n", "compdef _"+name+" "+names+"\n", 1)
		_, err := io.WriteString(w, script)

		return err //nolint:wrapcheck // a write to the command's stream
	case "fish":
		if err := root.GenFishCompletion(&buf, true); err != nil {
			return fmt.Errorf("generate the fish completion: %w", err)
		}

		for _, alias := range Aliases {
			fmt.Fprintf(&buf, "complete -c %s -w %s\n", alias, name)
		}

		_, err := w.Write(buf.Bytes())

		return err //nolint:wrapcheck // a write to the command's stream
	}

	return fmt.Errorf("no completion for %q: bash, zsh or fish", shell)
}
