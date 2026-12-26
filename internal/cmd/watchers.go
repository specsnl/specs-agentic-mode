package cmd

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

const (
	// watcherStart is how long install waits for the watcher it started.
	watcherStart = 5 * time.Second

	watcherStartPoll = 250 * time.Millisecond
)

// watchers are the processes that run `sam watch` on this Mac.
type watchers struct {
	// own are this user's, by process ID, and others those of other users.
	own, others []int

	// acting is the one of own that has the watcher's lock; zero when none
	// has, as with a watcher from before 0.2, or one that is still starting.
	acting state.Owner
}

func (d deps) findWatchers(cmd *cobra.Command, store state.Store) (watchers, error) {
	_, uid, err := d.currentUser()
	if err != nil {
		return watchers{}, err
	}

	found, err := mac.Reader{Runner: d.runnerFor(cmd)}.ReadWatchers(cmd.Context())
	if err != nil {
		return watchers{}, err
	}

	var ws watchers

	for _, w := range found {
		if w.UID == uid {
			ws.own = append(ws.own, w.PID)
		} else {
			ws.others = append(ws.others, w.PID)
		}
	}

	// The file outlives its process, so it only counts for a watcher that runs.
	if o := store.LoadOwner(state.WatcherFile); slices.Contains(ws.own, o.PID) {
		ws.acting = o
	}

	return ws, nil
}

// list names the processes.
func (ws watchers) list() string {
	var parts []string

	for _, pid := range ws.own {
		parts = append(parts, fmt.Sprintf("process %d", pid))
	}

	for _, pid := range ws.others {
		parts = append(parts, fmt.Sprintf("process %d of another user", pid))
	}

	return strings.Join(parts, ", ")
}

// warnings are what is wrong with the watchers of an installed sam, each with
// how to fix it.
func (ws watchers) warnings() []string {
	var warnings []string

	switch {
	case len(ws.own) == 0:
		warnings = append(warnings, "your watcher doesn't run, so nothing switches automatically: `sam install` starts it")
	case ws.acting.PID == 0:
		warnings = append(warnings, fmt.Sprintf("the version of the watcher (process %d) is unknown: "+
			"it may still be starting; one from before sam 0.2 stays until `sam install` replaces it", ws.own[0]))
	case ws.acting.Version != Version:
		warnings = append(warnings, fmt.Sprintf("the watcher (process %d) runs version %s, and this sam is %s: "+
			"after an upgrade it restarts by itself within about a minute; if it doesn't, `sam install` restarts it",
			ws.acting.PID, ws.acting.Version, Version))
	}

	return append(warnings, ws.tooMany()...)
}

// tooMany warns when more than one watcher runs, also without an installation.
func (ws watchers) tooMany() []string {
	n := len(ws.own) + len(ws.others)
	if n < 2 {
		return nil
	}

	var fixes []string

	if len(ws.own) > 1 {
		fixes = append(fixes, "stop the ones that `sam install` didn't start")
	}

	if len(ws.others) > 0 {
		fixes = append(fixes, "only one user of a Mac should have sam installed")
	}

	return []string{fmt.Sprintf("%d watchers run (%s): %s", n, ws.list(), strings.Join(fixes, ", and "))}
}

type statusWatcher struct {
	// Running is whether a watcher of this user runs.
	Running bool `json:"running"`

	// PID and Version are of the one that acts. The version is left out when
	// it's unknown.
	PID     int    `json:"pid,omitempty"`
	Version string `json:"version,omitempty"`

	// Others are the other watchers on the Mac.
	Others []statusProcess `json:"others"`
}

type statusProcess struct {
	PID int `json:"pid"`

	// OtherUser is set for a watcher of another user.
	OtherUser bool `json:"other_user"`
}

// addWatchers adds the watchers and what is wrong with them. Those warnings go
// first, since the Herdr mod shows only the first one: without a watcher nothing
// else in the status happens.
func (st *status) addWatchers(ws watchers, err error) {
	if err != nil {
		st.Warnings = slices.Insert(st.Warnings, 0, fmt.Sprintf("whether the watcher runs is unknown: %v", err))

		return
	}

	warnings := ws.tooMany()
	if st.Installed {
		warnings = ws.warnings()
	}

	st.Warnings = slices.Insert(st.Warnings, 0, warnings...)
	st.Watcher = &statusWatcher{Running: len(ws.own) > 0, PID: ws.acting.PID, Version: ws.acting.Version, Others: []statusProcess{}}

	if st.Watcher.Running && st.Watcher.PID == 0 {
		st.Watcher.PID = ws.own[0]
	}

	for _, pid := range ws.own {
		if pid != st.Watcher.PID {
			st.Watcher.Others = append(st.Watcher.Others, statusProcess{PID: pid})
		}
	}

	for _, pid := range ws.others {
		st.Watcher.Others = append(st.Watcher.Others, statusProcess{PID: pid, OtherUser: true})
	}
}

func watcherLine(w *statusWatcher) string {
	switch {
	case w == nil:
		return "unknown"
	case !w.Running:
		return "not running"
	case w.Version == "":
		return fmt.Sprintf("running, version unknown (process %d)", w.PID)
	default:
		return fmt.Sprintf("running, version %s (process %d)", w.Version, w.PID)
	}
}

// checkWatcher waits until the watcher that install started is the only one and
// runs this version, and warns when that takes too long: launchctl doesn't say
// whether the watcher runs.
func (d deps) checkWatcher(cmd *cobra.Command, store state.Store) error {
	ctx := cmd.Context()

	for deadline := time.Now().Add(watcherStart); ; {
		ws, err := d.findWatchers(cmd, store)
		if err != nil && ctx.Err() == nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: whether the watcher runs is unknown: %v\n", err)

			return nil
		}

		warnings := ws.warnings()
		if len(warnings) == 0 {
			fmt.Fprintf(cmd.OutOrStdout(), "The watcher runs, version %s (process %d).\n", ws.acting.Version, ws.acting.PID)

			return nil
		}

		if !time.Now().Before(deadline) {
			for _, warning := range warnings {
				fmt.Fprintln(cmd.ErrOrStderr(), "warning:", warning)
			}

			return nil
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for the watcher: %w", context.Cause(ctx))
		case <-time.After(watcherStartPoll):
		}
	}
}

// warnWatchersLeft names the watchers that still run after an uninstall. sam
// never stops one that its own launchd agent didn't start.
func (d deps) warnWatchersLeft(cmd *cobra.Command, store state.Store) {
	ws, err := d.findWatchers(cmd, store)

	switch {
	case err != nil:
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: whether a watcher still runs is unknown: %v\n", err)
	case len(ws.own)+len(ws.others) > 0:
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: a watcher still runs (%s): sam only stops the one that `sam install` started\n", ws.list())
	}
}
