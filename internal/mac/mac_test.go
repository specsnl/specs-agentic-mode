package mac_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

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

func TestReader_ReadIdle(t *testing.T) {
	for _, tt := range []struct {
		name    string
		out     []byte
		err     error
		want    time.Duration
		wantErr error
	}{
		{name: "idle", out: fixture(t, "ioreg-idle.txt"), want: 13207455569708 * time.Nanosecond},
		{name: "in use", out: []byte(`"HIDIdleTime" = 0`)},
		{name: "missing", out: fixture(t, "ioreg-none.txt"), wantErr: mac.ErrParse},
		{name: "too large", out: []byte(`"HIDIdleTime" = 99999999999999999999`), wantErr: mac.ErrParse},
		{name: "failed", err: errFailed, wantErr: errFailed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runner := &infratest.Runner{Handle: func(c infratest.Call) ([]byte, error) {
				if got := c.Command.String(); got != "/usr/sbin/ioreg -r -c IOHIDSystem -d 1" {
					t.Errorf("ran %s", got)
				}

				return tt.out, tt.err
			}}

			got, err := mac.Reader{Runner: runner}.ReadIdle(t.Context())
			if got != tt.want || !errors.Is(err, tt.wantErr) {
				t.Errorf("ReadIdle = %v, %v; want %v, %v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestReader_ReadExternalScreen(t *testing.T) {
	// In standby the link goes down and the screen stays connected.
	on := fixture(t, "ioreg-screen.txt")
	standby := bytes.ReplaceAll(on, []byte(`"8.1 Gbps (HBR3)"`), []byte(`"No Link"`))

	for _, tt := range []struct {
		name    string
		out     []byte
		err     error
		want    bool
		wantErr error
	}{
		{name: "on", out: on, want: true},
		{name: "in standby", out: standby, want: true},
		{name: "off, or an empty HDMI port", out: fixture(t, "ioreg-screen-none.txt")},
		{name: "no port", out: nil},
		{name: "no count", out: []byte("+-o DisplayPort\n    {\n    }\n"), wantErr: mac.ErrParse},
		{name: "failed", err: errFailed, wantErr: errFailed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runner := &infratest.Runner{Handle: func(c infratest.Call) ([]byte, error) {
				if got := c.Command.String(); got != "/usr/sbin/ioreg -r -c IOPortTransportStateDisplayPort -d 1" {
					t.Errorf("ran %s", got)
				}

				return tt.out, tt.err
			}}

			got, err := mac.Reader{Runner: runner}.ReadExternalScreen(t.Context())
			if got != tt.want || !errors.Is(err, tt.wantErr) {
				t.Errorf("ReadExternalScreen = %v, %v; want %v, %v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestReader_ReadBootSession(t *testing.T) {
	for _, tt := range []struct {
		name    string
		out     []byte
		err     error
		want    string
		wantErr error
	}{
		{name: "uuid", out: fixture(t, "sysctl-bootsession.txt"), want: "00000000-0000-4000-8000-000000000001"},
		{name: "empty", out: []byte("\n"), wantErr: mac.ErrParse},
		{name: "something else", out: []byte("{ sec = 1, usec = 2 }\n"), wantErr: mac.ErrParse},
		{name: "failed", err: errFailed, wantErr: errFailed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			const why = "sysctl: unknown oid 'kern.bootsessionuuid'"

			runner := &infratest.Runner{Handle: func(c infratest.Call) ([]byte, error) {
				if got := c.Command.String(); got != "/usr/sbin/sysctl -n kern.bootsessionuuid" {
					t.Errorf("ran %s", got)
				}

				if tt.err != nil {
					_, _ = io.WriteString(c.Command.Stderr, why+"\n")
				}

				return tt.out, tt.err
			}}

			got, err := mac.Reader{Runner: runner}.ReadBootSession(t.Context())
			if got != tt.want || !errors.Is(err, tt.wantErr) {
				t.Errorf("ReadBootSession = %q, %v; want %q, %v", got, err, tt.want, tt.wantErr)
			}

			if tt.err != nil && !strings.Contains(err.Error(), why) {
				t.Errorf("ReadBootSession = %v; want an error with %q", err, why)
			}
		})
	}
}

var errFailed = errors.New("failed")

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

func TestParseHardwarePorts(t *testing.T) {
	ports := mac.ParseHardwarePorts(fixture(t, "networksetup-ports.txt"))

	if len(ports) != 7 {
		t.Fatalf("ParseHardwarePorts = %d ports, want 7: %+v", len(ports), ports)
	}

	want := mac.Port{Name: "USB 10/100/1G/2.5G LAN", Device: "en7", MAC: "00:00:5e:00:53:07"}
	if ports[1] != want {
		t.Errorf("ports[1] = %+v, want %+v (the address in lowercase)", ports[1], want)
	}

	if got := mac.ParseHardwarePorts([]byte("Hardware Port: Bluetooth PAN\nDevice: en9\nEthernet Address: N/A\n")); len(got) != 1 || got[0].MAC != "" {
		t.Errorf("a port without an address = %+v", got)
	}
}

func TestParseLinks(t *testing.T) {
	got := mac.ParseLinks(fixture(t, "ifconfig-cabled.txt"))
	if want := map[string]bool{"en0": true, "en13": true}; !reflect.DeepEqual(got, want) {
		t.Errorf("ParseLinks = %v, want %v", got, want)
	}
}

// Wi-Fi, Thunderbolt, the bridge and the virtual ports with a locally
// administered address are left out; the adapter without a link is kept.
func TestCabled(t *testing.T) {
	got := mac.Cabled(mac.ParseHardwarePorts(fixture(t, "networksetup-ports.txt")), mac.ParseLinks(fixture(t, "ifconfig-cabled.txt")))

	want := []mac.Adapter{
		{Name: "USB 10/100/1G/2.5G LAN", Device: "en7", MAC: "00:00:5e:00:53:07"},
		{Name: "USB 10/100/1G/2.5G/5G/10G LAN", Device: "en13", MAC: "00:00:5e:00:53:13", Active: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Cabled = %+v, want %+v", got, want)
	}
}

func TestReader_ReadCabled(t *testing.T) {
	outputs := map[string]string{
		"/usr/sbin/networksetup -listallhardwareports": "networksetup-ports.txt",
		"/sbin/ifconfig": "ifconfig-cabled.txt",
	}

	runner := &infratest.Runner{Handle: func(c infratest.Call) ([]byte, error) {
		name, ok := outputs[c.Command.String()]
		if !ok {
			t.Fatalf("unexpected call %s", c.Command)
		}

		return fixture(t, name), nil
	}}

	adapters, err := mac.Reader{Runner: runner}.ReadCabled(t.Context())
	if err != nil || len(adapters) != 2 || !adapters[1].Active {
		t.Errorf("ReadCabled = %+v, %v", adapters, err)
	}

	failing := &infratest.Runner{Handle: func(infratest.Call) ([]byte, error) { return nil, errors.New("boom") }}
	if _, err := (mac.Reader{Runner: failing}).ReadCabled(t.Context()); err == nil {
		t.Error("ReadCabled ignores a failing networksetup")
	}
}

func TestReader_IfconfigStderr(t *testing.T) {
	const warning = "ifconfig: ioctl(SIOCGIFAFLAG_IN6): Device not configured"

	reads := map[string]func(mac.Reader) error{
		"ReadAdapters": func(r mac.Reader) error { _, err := r.ReadAdapters(t.Context()); return err },
		"ReadCabled":   func(r mac.Reader) error { _, err := r.ReadCabled(t.Context()); return err },
	}

	for name, read := range reads {
		t.Run(name, func(t *testing.T) {
			// ifconfig warns about interfaces it can't query and still succeeds:
			// the warning goes nowhere.
			var fail error

			runner := &infratest.Runner{Handle: func(c infratest.Call) ([]byte, error) {
				if c.Command.Name != mac.Ifconfig {
					return fixture(t, "networksetup-ports.txt"), nil
				}

				if c.Command.Stderr == nil {
					t.Fatal("ifconfig's stderr goes to the user")
				}

				_, _ = io.WriteString(c.Command.Stderr, warning+"\n")

				return fixture(t, "ifconfig-cabled.txt"), fail
			}}

			if err := read(mac.Reader{Runner: runner}); err != nil {
				t.Fatalf("%s = %v", name, err)
			}

			// A failing ifconfig says why.
			fail = infratest.ExitError{Code: 1}

			if err := read(mac.Reader{Runner: runner}); err == nil || !strings.Contains(err.Error(), warning) {
				t.Errorf("%s = %v; want an error with %q", name, err, warning)
			}
		})
	}
}

func TestParseServiceKeys(t *testing.T) {
	got := mac.ParseServiceKeys(fixture(t, "scutil-list.txt"))

	if len(got) != 3 || got[2] != "State:/Network/Service/00000000-0000-0000-0000-000000000003/IPv4" {
		t.Errorf("ParseServiceKeys = %q", got)
	}
}

func TestParseServiceIPv4(t *testing.T) {
	got := mac.ParseServiceIPv4(fixture(t, "scutil-show.txt"))

	// The same router over the cable and over Wi-Fi; the VPN has no router
	// hardware address and is left out.
	want := []mac.Gateway{
		{IP: "192.0.2.1", Device: "en13", MAC: "00:00:5e:00:53:01"},
		{IP: "192.0.2.1", Device: "en0", MAC: "00:00:5e:00:53:01"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseServiceIPv4 = %+v, want %+v", got, want)
	}
}

func TestReader_ReadGateways(t *testing.T) {
	var scripts []string

	runner := &infratest.Runner{Handle: func(c infratest.Call) ([]byte, error) {
		if c.Command.Name != mac.Scutil || c.Command.Stdin == nil {
			t.Fatalf("unexpected call %s", c.Command)
		}

		script, err := io.ReadAll(c.Command.Stdin)
		if err != nil {
			t.Fatal(err)
		}

		scripts = append(scripts, string(script))

		if strings.HasPrefix(string(script), "list ") {
			return fixture(t, "scutil-list.txt"), nil
		}

		return fixture(t, "scutil-show.txt"), nil
	}}

	gateways, err := mac.Reader{Runner: runner}.ReadGateways(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if got := mac.GatewayMACs(gateways); !reflect.DeepEqual(got, []string{"00:00:5e:00:53:01"}) {
		t.Errorf("GatewayMACs = %v", got)
	}

	if len(scripts) != 2 || strings.Count(scripts[1], "show State:/Network/Service/") != 3 {
		t.Errorf("scutil got %q", scripts)
	}

	failing := &infratest.Runner{Handle: func(infratest.Call) ([]byte, error) { return nil, errors.New("boom") }}
	if _, err := (mac.Reader{Runner: failing}).ReadGateways(t.Context()); err == nil {
		t.Error("ReadGateways ignores a failing scutil")
	}
}
