package mac_test

import (
	"errors"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/infra/infratest"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
)

func TestReader_ReadSSHConnected(t *testing.T) {
	for _, tt := range []struct {
		name    string
		out     string
		err     error
		want    bool
		wantErr error
	}{
		{name: "herdr over ssh", out: string(fixture(t, "ps-ssh.txt")), want: true},
		{name: "a terminal", out: "  900   501 sshd-session     sshd-session: me@ttys003\n", want: true},
		{name: "before OpenSSH 9.8", out: "  900   501 sshd             sshd: me@ttys003\n", want: true},
		{name: "nobody", out: string(fixture(t, "ps-watch.txt"))},
		{name: "not logged in yet", out: "  900     0 sshd-session     sshd-session: me [preauth]\n"},
		{name: "a search for it", out: "  900   501 grep             grep sshd-session: me@notty\n"},
		{name: "an ssh client", out: "  900   501 ssh              ssh me@example.com\n"},
		{name: "no processes", out: "ps: illegal option\n", wantErr: mac.ErrParse},
		{name: "failed", err: errFailed, wantErr: errFailed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runner := &infratest.Runner{Handle: func(c infratest.Call) ([]byte, error) {
				if got := c.Command.String(); got != "/bin/ps -axo pid=,uid=,ucomm=,command=" {
					t.Errorf("ran %s", got)
				}

				return []byte(tt.out), tt.err
			}}

			got, err := mac.Reader{Runner: runner}.ReadSSHConnected(t.Context())
			if got != tt.want || !errors.Is(err, tt.wantErr) {
				t.Errorf("ReadSSHConnected = %v, %v; want %v, %v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}
