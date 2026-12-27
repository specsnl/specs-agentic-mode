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

// process is a line of ps; command is the name of the program's file and the
// command line.
type process struct {
	pid     int
	uid     int
	command string
}

var processLine = regexp.MustCompile(`^ *(\d+) +(\d+) (.*)$`)

func (r Reader) readProcesses(ctx context.Context) ([]byte, error) {
	out, err := r.Runner.Output(ctx, infra.Command{Name: PS, Args: []string{"-axo", "pid=,uid=,ucomm=,command="}})
	if err != nil {
		return nil, fmt.Errorf("read the processes: %w", err)
	}

	return out, nil
}

func parseProcesses(out []byte) ([]process, error) {
	var processes []process

	for line := range strings.Lines(string(out)) {
		m := processLine.FindStringSubmatch(strings.TrimRight(line, " \n"))
		if m == nil {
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

		processes = append(processes, process{pid: pid, uid: uid, command: m[3]})
	}

	if len(processes) == 0 {
		return nil, fmt.Errorf("ps: %w: no processes", ErrParse)
	}

	return processes, nil
}

// sshLine is an SSH connection that has logged in: sshd names its process after
// the user and the terminal, "notty" without one. Before OpenSSH 9.8 the
// process is called sshd. One that hasn't logged in yet has no @.
var sshLine = regexp.MustCompile(`^sshd(?:-session)? +sshd(?:-session)?: \S+@\S+$`)

// ReadSSHConnected reports whether anybody is connected to this Mac over SSH.
func (r Reader) ReadSSHConnected(ctx context.Context) (bool, error) {
	out, err := r.readProcesses(ctx)
	if err != nil {
		return false, err
	}

	return ParseSSHConnected(out)
}

// ParseSSHConnected parses `ps -axo pid=,uid=,ucomm=,command=`.
func ParseSSHConnected(out []byte) (bool, error) {
	processes, err := parseProcesses(out)
	if err != nil {
		return false, err
	}

	return slices.ContainsFunc(processes, func(p process) bool { return sshLine.MatchString(p.command) }), nil
}
