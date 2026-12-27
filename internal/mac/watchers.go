package mac

import (
	"context"
	"regexp"
	"slices"
)

// Watcher is a process that runs `sam watch`, and the user it runs as.
type Watcher struct {
	PID int
	UID int
}

// ReadWatchers returns the watchers of every user, by process ID.
func (r Reader) ReadWatchers(ctx context.Context) ([]Watcher, error) {
	out, err := r.readProcesses(ctx)
	if err != nil {
		return nil, err
	}

	return ParseWatchers(out)
}

// watchLine is the program and command of a watcher. The first word is the name
// of the program's file, cut off at 16 characters, which the kernel keeps: it
// tells sam from an editor or a shell with the same words among its arguments,
// and is the binary's own name when it was started through a link.
var watchLine = regexp.MustCompile(`^(?:sam|specs-agentic-mo) +(?:.*/)?(?:sam|specs-agentic-mode)(?: -\S+)* watch(?: -\S+)*$`)

// ParseWatchers parses `ps -axo pid=,uid=,ucomm=,command=`.
func ParseWatchers(out []byte) ([]Watcher, error) {
	processes, err := parseProcesses(out)
	if err != nil {
		return nil, err
	}

	var watchers []Watcher

	for _, p := range processes {
		if watchLine.MatchString(p.command) {
			watchers = append(watchers, Watcher{PID: p.pid, UID: p.uid})
		}
	}

	// ps sorts by terminal first.
	slices.SortFunc(watchers, func(a, b Watcher) int { return a.PID - b.PID })

	return watchers, nil
}
