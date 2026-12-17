package mac_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/infra/infratest"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}

	return data
}

func TestParseCustom(t *testing.T) {
	laptop, err := mac.ParseCustom(fixture(t, "custom-laptop.txt"))
	if err != nil {
		t.Fatalf("ParseCustom: %v", err)
	}

	want := map[mac.Source]mac.Values{
		mac.Power:   {"sleep": 1, "standby": 1, "disksleep": 10, "powernap": 1, "displaysleep": 30},
		mac.Battery: {"sleep": 1, "standby": 1, "disksleep": 10, "powernap": 1, "displaysleep": 20},
	}
	if !reflect.DeepEqual(laptop, want) {
		t.Errorf("laptop = %v, want %v", laptop, want)
	}

	desktop, err := mac.ParseCustom(fixture(t, "custom-desktop.txt"))
	if err != nil || len(desktop) != 1 || desktop[mac.Power]["displaysleep"] != 30 {
		t.Errorf("desktop = %v, %v; want AC Power only", desktop, err)
	}
}

func TestParseCustom_Invalid(t *testing.T) {
	for _, out := range []string{"", "Battery Power:\n sleep 1\n", "AC Power:\n sleep one\n"} {
		if _, err := mac.ParseCustom([]byte(out)); !errors.Is(err, mac.ErrParse) {
			t.Errorf("ParseCustom(%q) = %v, want ErrParse", out, err)
		}
	}
}

func TestParseSleepDisabled(t *testing.T) {
	for name, want := range map[string]bool{
		"g.txt":                        false,
		"g-sleep-disabled.txt":         true,
		"g-without-sleep-disabled.txt": false,
	} {
		if got := mac.ParseSleepDisabled(fixture(t, name)); got != want {
			t.Errorf("%s: ParseSleepDisabled = %v, want %v", name, got, want)
		}
	}
}

func TestParsePS(t *testing.T) {
	tests := []struct {
		name    string
		source  mac.Source
		percent int // -1 for no battery
	}{
		{"ps-ac.txt", mac.Power, 80},
		{"ps-battery.txt", mac.Battery, 42},
		{"ps-desktop.txt", mac.Power, -1},
	}

	for _, tt := range tests {
		got, err := mac.ParsePS(fixture(t, tt.name))
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}

		if got.Source != tt.source || (tt.percent < 0) != (got.BatteryPercent == nil) ||
			(got.BatteryPercent != nil && *got.BatteryPercent != tt.percent) {
			t.Errorf("%s: ParsePS = %+v, want %s at %d%%", tt.name, got, tt.source, tt.percent)
		}
	}

	if _, err := mac.ParsePS([]byte("")); !errors.Is(err, mac.ErrParse) {
		t.Errorf("ParsePS of nothing = %v, want ErrParse", err)
	}
}

func TestParseClamshell(t *testing.T) {
	for name, want := range map[string]mac.Lid{
		"ioreg-closed.txt": {Present: true, Closed: true},
		"ioreg-open.txt":   {Present: true},
		"ioreg-none.txt":   {},
	} {
		if got := mac.ParseClamshell(fixture(t, name)); got != want {
			t.Errorf("%s: ParseClamshell = %+v, want %+v", name, got, want)
		}
	}
}

// Read runs the programs by absolute path, and needs no root.
func TestReader_Read(t *testing.T) {
	outputs := map[string]string{
		"/usr/bin/pmset -g custom":                       "custom-laptop.txt",
		"/usr/bin/pmset -g":                              "g-sleep-disabled.txt",
		"/usr/bin/pmset -g ps":                           "ps-battery.txt",
		"/usr/sbin/ioreg -r -k AppleClamshellState -d 1": "ioreg-closed.txt",
		"/bin/launchctl print system/com.openssh.sshd":   "launchctl-sshd.txt",
	}

	runner := &infratest.Runner{Handle: func(c infratest.Call) ([]byte, error) {
		name, ok := outputs[c.Command.String()]
		if !ok {
			t.Fatalf("unexpected call %s", c.Command)
		}

		return fixture(t, name), nil
	}}

	st, err := mac.Reader{Runner: runner}.Read(t.Context())
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	if !st.Settings.DisableSleep || !st.Settings.SSH || st.Settings.Power[mac.Battery]["displaysleep"] != 20 {
		t.Errorf("Settings = %+v", st.Settings)
	}

	if !st.Supply.OnBattery() || *st.Supply.BatteryPercent != 42 || !st.Lid.Closed {
		t.Errorf("State = %+v", st)
	}
}

func TestReader_ReadSSH(t *testing.T) {
	tests := []struct {
		name    string
		err     error
		want    bool
		wantErr bool
	}{
		{"on", nil, true, false},
		{"off", infratest.ExitError{Code: 113}, false, false},
		{"failed", infratest.ExitError{Code: 5}, false, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &infratest.Runner{Handle: func(infratest.Call) ([]byte, error) { return nil, tt.err }}

			got, err := mac.Reader{Runner: runner}.ReadSSH(t.Context())
			if got != tt.want || (err != nil) != tt.wantErr {
				t.Errorf("ReadSSH = %v, %v; want %v, error %v", got, err, tt.want, tt.wantErr)
			}

			// launchctl's "Could not find service" is an answer, not something to show.
			if c := runner.Calls()[0].Command; c.Stderr == nil {
				t.Error("launchctl's stderr goes to the user")
			}
		})
	}
}

func TestSettings_Clone(t *testing.T) {
	s := mac.Settings{Power: map[mac.Source]mac.Values{mac.Power: {"sleep": 1}}}
	c := s.Clone()
	c.Power[mac.Power]["sleep"] = 0

	if s.Power[mac.Power]["sleep"] != 1 {
		t.Error("Clone shares the values")
	}
}

func TestSource_Flag(t *testing.T) {
	if mac.Power.Flag() != "-c" || mac.Battery.Flag() != "-b" {
		t.Error("the pmset flags are wrong")
	}
}

// Every interface counts, the one without a link too: that's an adapter in a
// power cut, with the router off.
func TestParseEther(t *testing.T) {
	got := mac.ParseEther(fixture(t, "ifconfig.txt"))
	if want := []string{"00:00:5e:00:53:01", "00:00:5e:00:53:02"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ParseEther = %v, want %v", got, want)
	}
}
