// Package helper is sam's root helper: the script that runs pmset and turns
// Remote Login on and off as root, through a sudoers rule.
package helper

import (
	"bufio"
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Path is where install puts the helper: root-owned, outside Homebrew, which
// the user can write to.
const Path = "/usr/local/libexec/specs-agentic-mode-helper"

// SudoersPath is the sudoers rule that lets the user run the helper.
const SudoersPath = "/etc/sudoers.d/specs-agentic-mode"

// Script is the helper, as install writes it.
//
//go:embed helper.sh
var Script []byte

// Version is the embedded helper's version: raise HELPER_VERSION in helper.sh
// whenever it changes, so status can tell an installed one is older.
var Version = mustVersion(Script)

// ErrUsername is a user name that can't go into a sudoers rule.
var ErrUsername = errors.New("not a user name sam can put in a sudoers rule")

var username = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)

// Sudoers is the rule that lets user run the helper, with any arguments, as
// root without a password. The helper checks the arguments itself.
func Sudoers(user string) ([]byte, error) {
	if !username.MatchString(user) {
		return nil, fmt.Errorf("%w: %q", ErrUsername, user)
	}

	return fmt.Appendf(nil, "# Installed by specs-agentic-mode; `sam uninstall` removes it.\n%s ALL=(root) NOPASSWD: %s *\n",
		user, Path), nil
}

// InstallScript is the shell script install runs as root, with the helper and
// the sudoers rule in temporary files as $1 and $2. It refuses when anyone
// but root can write where the helper goes, and checks the rule with visudo
// before it's in place: a broken file in /etc/sudoers.d breaks sudo.
const InstallScript = `set -eu
umask 022
helper=$1 rule=$2
for dir in /usr/local /usr/local/libexec; do
	[ -e "$dir" ] || continue
	set -- $(stat -f '%u %Lp' "$dir")
	if [ "$1" != 0 ] || [ $((0$2 & 022)) -ne 0 ]; then
		echo "$dir must be owned by root and writable by root only: whoever can write there can replace the helper" >&2
		exit 1
	fi
done
mkdir -p /usr/local/libexec
new=/etc/sudoers.d/.specs-agentic-mode.new
install -o root -g wheel -m 0440 "$rule" "$new"
if ! visudo -cf "$new" >/dev/null; then
	rm -f "$new"
	echo "the sudoers rule doesn't pass visudo -c" >&2
	exit 1
fi
install -o root -g wheel -m 0755 "$helper" ` + Path + `
mv -f "$new" ` + SudoersPath + `
`

// UninstallScript is the shell script uninstall runs as root.
const UninstallScript = `set -eu
rm -f ` + SudoersPath + ` ` + Path + `
`

func mustVersion(script []byte) int {
	for line := range bytes.Lines(script) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(string(line)), versionPrefix); ok {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				return n
			}
		}
	}

	panic("helper.sh has no HELPER_VERSION line")
}

// versionPrefix starts the helper's version line.
const versionPrefix = "HELPER_VERSION="

// InstalledVersion reads the version line of the helper at path; 0 when it
// isn't installed.
func InstalledVersion(path string) (int, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}

	if err != nil {
		return 0, fmt.Errorf("read the helper: %w", err)
	}

	defer f.Close() //nolint:errcheck // read only

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		if v, ok := strings.CutPrefix(scanner.Text(), versionPrefix); ok {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				break
			}

			return n, nil
		}
	}

	return 0, fmt.Errorf("read the helper: %s has no version line", path)
}
