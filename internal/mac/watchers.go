package mac

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/specsnl/specs-agentic-mode/internal/infra"
)

// PS lists the processes, also those of other users.
const PS = "/bin/ps"

// Watcher is a process that runs `sam watch`, and the user it runs as.
type Watcher struct {
	PID int
	UID int
}

// ReadWatchers returns the watchers of every user, by process ID.
func (r Reader) ReadWatchers(ctx context.Context) ([]Watcher, error) {
	out, err := r.Runner.Output(ctx, infra.Command{Name: PS, Args: []string{"-axo", "pid=,uid=,ucomm=,command="}})
	if err != nil {
		return nil, fmt.Errorf("read the processes: %w", err)
	}

	return ParseWatchers(out)
}

var (
	// processLine is a line of ps: the process ID, the uid, and the rest.
	processLine = regexp.MustCompile(`^ *(\d+) +(\d+) (.*)$`)

	// watchLine is the rest for a watcher. The first word is the name of the
	// program's file, cut off at 16 characters, which the kernel keeps: it tells
	// sam from an editor or a shell with the same words among its arguments, and
	// is the binary's own name when it was started through a link.
	watchLine = regexp.MustCompile(`^(?:sam|specs-agentic-mo) +(?:.*/)?(?:sam|specs-agentic-mode)(?: -\S+)* watch(?: -\S+)*$`)
)

// ParseWatchers parses `ps -axo pid=,uid=,ucomm=,command=`.
func ParseWatchers(out []byte) ([]Watcher, error) {
	var (
		watchers []Watcher
		lines    int
	)

	for line := range strings.Lines(string(out)) {
		m := processLine.FindStringSubmatch(strings.TrimRight(line, " \n"))
		if m == nil {
			continue
		}

		lines++

		if !watchLine.MatchString(m[3]) {
			continue
		}

		pid, err := strconv.Atoi(m[1])
		if err != nil {
			return nil, fmt.Errorf("ps: %w: process ID %s", ErrParse, m[1])
		}

		uid, err := strconv.Atoi(m[2])
		if err != nil {
			return nil, fmt.Errorf("ps: %w: user ID %s", ErrParse, m[2])
		}

		watchers = append(watchers, Watcher{PID: pid, UID: uid})
	}

	if lines == 0 {
		return nil, fmt.Errorf("ps: %w: no processes", ErrParse)
	}

	// ps sorts by terminal first.
	slices.SortFunc(watchers, func(a, b Watcher) int { return a.PID - b.PID })

	return watchers, nil
}
