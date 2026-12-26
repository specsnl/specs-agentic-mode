package mac_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/infra/infratest"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
)

func TestReadWatchers(t *testing.T) {
	r := mac.Reader{Runner: &infratest.Runner{Handle: func(c infratest.Call) ([]byte, error) {
		if got := c.Command.String(); got != "/bin/ps -axo pid=,uid=,ucomm=,command=" {
			t.Errorf("it runs %s", got)
		}

		return fixture(t, "ps-watch.txt"), nil
	}}}

	want := []mac.Watcher{{PID: 924, UID: 501}, {PID: 1200, UID: 501}, {PID: 1300, UID: 502}}
	if got, err := r.ReadWatchers(t.Context()); err != nil || !slices.Equal(got, want) {
		t.Errorf("ReadWatchers = %+v, %v; want %+v", got, err, want)
	}
}

func TestReadWatchers_Fails(t *testing.T) {
	boom := errors.New("boom")

	for want, handle := range map[error]func(infratest.Call) ([]byte, error){
		boom:         func(infratest.Call) ([]byte, error) { return nil, boom },
		mac.ErrParse: func(infratest.Call) ([]byte, error) { return []byte("ps: illegal option\n"), nil },
	} {
		if _, err := (mac.Reader{Runner: &infratest.Runner{Handle: handle}}).ReadWatchers(t.Context()); !errors.Is(err, want) {
			t.Errorf("ReadWatchers = %v, want %v", err, want)
		}
	}
}
