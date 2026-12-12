// Package helper is sam's root helper: the script that runs pmset and turns
// Remote Login on and off as root, through a sudoers rule.
package helper

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
)

// Path is where install puts the helper: root-owned, outside Homebrew.
const Path = "/usr/local/libexec/specs-agentic-mode-helper"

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
