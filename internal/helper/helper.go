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

// InstallScript is the shell script install runs as root, with the text of the
// helper and of the sudoers rule as $1 and $2: in files, another program of the
// user could change them while sudo waits for the password. It refuses when
// anyone but root can write to a folder on the way to the helper, links
// included, and checks the rule with visudo before it's in place: a broken file
// in /etc/sudoers.d breaks sudo.
const InstallScript = `set -eu
` + rootPath + `umask 022
helper=$1 rule=$2
refuse() {
	echo "$1 must be owned by root and writable by root only: whoever can write there can replace the helper" >&2
	exit 1
}
check() {
	[ "$1" = / ] || check "$(dirname "$1")"
	if [ ! -e "$1" ]; then
		[ ! -L "$1" ] || refuse "$1"
		return 0
	fi
	if [ -L "$1" ]; then
		target=$(readlink "$1")
		case $target in
		/*) ;;
		*) target=$(dirname "$1")/$target ;;
		esac
		check "$(dirname "$target")/$(basename "$target")"
	fi
	found=$(stat -L -f '%u %Lp' "$1")
	[ "${found% *}" = 0 ] && [ $((0${found#* } & 022)) -eq 0 ] || refuse "$1"
}
check /usr/local/libexec
mkdir -p /usr/local/libexec
new_helper=/usr/local/libexec/.specs-agentic-mode-helper.new
new_rule=/etc/sudoers.d/.specs-agentic-mode.new
trap 'rm -f "$new_helper" "$new_rule"' EXIT
rm -f "$new_helper" "$new_rule"
printf '%s' "$helper" >"$new_helper"
printf '%s' "$rule" >"$new_rule"
chown root:wheel "$new_helper" "$new_rule"
chmod 0755 "$new_helper"
chmod 0440 "$new_rule"
if ! visudo -cf "$new_rule" >/dev/null; then
	echo "the sudoers rule doesn't pass visudo -c" >&2
	exit 1
fi
mv -f "$new_helper" ` + Path + `
mv -f "$new_rule" ` + SudoersPath + `
`

// UninstallScript is the shell script uninstall runs as root.
const UninstallScript = `set -eu
` + rootPath + `rm -f ` + SudoersPath + ` ` + Path + `
`

// rootPath is the PATH of the scripts: sudo may pass on the user's, which can
// start with a folder the user can write to.
const rootPath = `PATH=/usr/bin:/bin:/usr/sbin:/sbin
export PATH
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
