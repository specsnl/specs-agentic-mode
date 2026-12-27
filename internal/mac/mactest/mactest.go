// Package mactest is a fake Mac for the tests: it answers the programs
// mac.Reader runs from a mac.State, in the shape the real ones print.
package mactest

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/specsnl/specs-agentic-mode/internal/infra/infratest"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
)

// Mac is a fake Mac. Handle answers the reads, and does what the root helper
// would for `sudo -n <helper> ...`; Other answers every other call.
type Mac struct {
	mu          sync.Mutex
	state       mac.State
	helperCalls [][]string

	// HelperError fails every helper call, as a missing sudoers rule would.
	HelperError error

	// Other answers the calls that aren't reads; nil answers them with nothing.
	Other func(c infratest.Call) ([]byte, error)

	// Ports are the hardware ports networksetup lists and ifconfig shows, with
	// a link when Active; set it before the run.
	Ports []mac.Adapter

	// Gateways are the routers of the networks the Mac is on, which netstat
	// and arp show.
	Gateways []mac.Gateway

	// Idle is the time since the last input; set it before the run.
	Idle time.Duration

	// Screen is whether an external screen is attached; set it before the run.
	Screen bool

	// BootSession is the UUID of this start of the Mac; set it before the run.
	BootSession string
}

// New returns a fake laptop on power with the lid open, SSH off, and macOS's
// own settings.
func New() *Mac {
	return &Mac{state: Laptop(), BootSession: "00000000-0000-4000-8000-000000000001"}
}

// Laptop is the state of a laptop with the settings it came with.
func Laptop() mac.State {
	return mac.State{
		Settings: mac.Settings{
			Power: map[mac.Source]mac.Values{
				mac.Power:   {"sleep": 1, "standby": 1, "disksleep": 10, "powernap": 1, "displaysleep": 10},
				mac.Battery: {"sleep": 1, "standby": 1, "disksleep": 10, "powernap": 1, "displaysleep": 2},
			},
		},
		Supply: mac.Supply{Source: mac.Power, BatteryPercent: new(80)},
		Lid:    mac.Lid{Present: true},
	}
}

// State returns a copy of the current state.
func (m *Mac) State() mac.State {
	m.mu.Lock()
	defer m.mu.Unlock()

	st := m.state
	st.Settings = st.Settings.Clone()

	return st
}

// Set changes the state, as a person or macOS would.
func (m *Mac) Set(change func(st *mac.State)) {
	m.mu.Lock()
	defer m.mu.Unlock()

	change(&m.state)
}

// Handle answers a call; give it to infratest.Runner.
func (m *Mac) Handle(c infratest.Call) ([]byte, error) {
	m.mu.Lock()
	st := m.state
	m.mu.Unlock()

	switch c.Command.String() {
	case mac.PMSet + " -g custom":
		return custom(st.Settings), nil
	case mac.PMSet + " -g":
		return fmt.Appendf(nil, "System-wide power settings:\n SleepDisabled\t\t%d\nCurrently in use:\n sleep 1\n", b2i(st.Settings.DisableSleep)), nil
	case mac.PMSet + " -g ps":
		return ps(st.Supply), nil
	case mac.IOReg + " -r -k AppleClamshellState -d 1":
		if !st.Lid.Present {
			return nil, nil
		}

		return fmt.Appendf(nil, "+-o IOPMrootDomain\n    {\n      \"AppleClamshellState\" = %s\n    }\n", yesNo(st.Lid.Closed)), nil
	case mac.IOReg + " -r -c IOHIDSystem -d 1":
		return fmt.Appendf(nil, "+-o IOHIDSystem\n    {\n      \"HIDIdleTime\" = %d\n    }\n", m.Idle.Nanoseconds()), nil
	case mac.IOReg + " -r -c IOPortTransportStateDisplayPort -d 1":
		return fmt.Appendf(nil, "+-o DisplayPort\n    {\n      \"SinkCount\" = %d\n    }\n", b2i(m.Screen)), nil
	case mac.Sysctl + " -n " + mac.BootSessionKey:
		return []byte(m.BootSession + "\n"), nil
	case mac.Networksetup + " -listallhardwareports":
		return hardwarePorts(m.Ports), nil
	case mac.Ifconfig:
		return ifconfig(m.Ports), nil
	case mac.Scutil:
		return scutil(c.Command.Stdin, m.Gateways)
	case mac.Launchctl + " print " + mac.SSHService:
		if !st.Settings.SSH {
			return nil, infratest.ExitError{Code: 113}
		}

		return []byte("system/com.openssh.sshd = {\n}\n"), nil
	}

	if args := c.Command.Args; c.Command.Name == "/usr/bin/sudo" && len(args) >= 3 && args[0] == "-n" {
		return nil, m.helper(args[2:])
	}

	if m.Other != nil {
		return m.Other(c)
	}

	return nil, nil
}

// HelperCalls returns the helper commands the Mac ran, in order.
func (m *Mac) HelperCalls() [][]string {
	m.mu.Lock()
	defer m.mu.Unlock()

	return slices.Clone(m.helperCalls)
}

// helper does what the root helper would do with args.
func (m *Mac) helper(args []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.HelperError != nil {
		return m.HelperError
	}

	m.helperCalls = append(m.helperCalls, slices.Clone(args))

	switch args[0] {
	case "pmset":
		sources := []mac.Source{mac.Power, mac.Battery}

		switch args[1] {
		case "-c":
			sources = []mac.Source{mac.Power}
		case "-b":
			sources = []mac.Source{mac.Battery}
		}

		for i := 2; i+1 < len(args); i += 2 {
			v, err := strconv.Atoi(args[i+1])
			if err != nil {
				return err
			}

			if args[i] == "disablesleep" {
				m.state.Settings.DisableSleep = v == 1

				continue
			}

			for _, src := range sources {
				if values, ok := m.state.Settings.Power[src]; ok {
					values[args[i]] = v
				}
			}
		}
	case "ssh":
		m.state.Settings.SSH = args[1] == "on"
	}

	return nil
}

func custom(s mac.Settings) []byte {
	var b strings.Builder

	for _, source := range []mac.Source{mac.Battery, mac.Power} {
		values, ok := s.Power[source]
		if !ok {
			continue
		}

		heading := "AC Power:"
		if source == mac.Battery {
			heading = "Battery Power:"
		}

		b.WriteString(heading + "\n Sleep On Power Button 1\n hibernatefile        /var/vm/sleepimage\n")

		keys := make([]string, 0, len(values))
		for k := range values {
			keys = append(keys, k)
		}

		slices.Sort(keys)

		for _, k := range keys {
			fmt.Fprintf(&b, " %-20s %d\n", k, values[k])
		}
	}

	return []byte(b.String())
}

func ps(s mac.Supply) []byte {
	from := "AC Power"
	if s.OnBattery() {
		from = "Battery Power"
	}

	out := fmt.Sprintf("Now drawing from '%s'\n", from)
	if s.BatteryPercent != nil {
		out += fmt.Sprintf(" -InternalBattery-0 (id=12345678)\t%d%%; charged; 0:00 remaining present: true\n", *s.BatteryPercent)
	}

	return []byte(out)
}

func b2i(b bool) int {
	if b {
		return 1
	}

	return 0
}

func yesNo(b bool) string {
	if b {
		return "Yes"
	}

	return "No"
}

func hardwarePorts(ports []mac.Adapter) []byte {
	var b strings.Builder

	for _, p := range ports {
		fmt.Fprintf(&b, "\nHardware Port: %s\nDevice: %s\nEthernet Address: %s\n", p.Name, p.Device, p.MAC)
	}

	b.WriteString("\nVLAN Configurations\n===================\n")

	return []byte(b.String())
}

func ifconfig(ports []mac.Adapter) []byte {
	var b strings.Builder

	for _, p := range ports {
		status := "inactive"
		if p.Active {
			status = "active"
		}

		fmt.Fprintf(&b, "%s: flags=8863<UP,BROADCAST,SMART,RUNNING,SIMPLEX,MULTICAST> mtu 1500\n\tether %s\n\tstatus: %s\n", p.Device, p.MAC, status)
	}

	return []byte(b.String())
}

// scutil answers list with a service per gateway, and show with each one's
// IPv4 state.
func scutil(stdin io.Reader, gateways []mac.Gateway) ([]byte, error) {
	script, err := io.ReadAll(stdin)
	if err != nil {
		return nil, err
	}

	var out []byte

	for i, g := range gateways {
		key := fmt.Sprintf("State:/Network/Service/00000000-0000-0000-0000-%012d/IPv4", i+1)

		if strings.HasPrefix(string(script), "list ") {
			out = fmt.Appendf(out, "  subKey [%d] = %s\n", i, key)
		} else if strings.Contains(string(script), "show "+key) {
			out = fmt.Appendf(out, "<dictionary> {\n  InterfaceName : %s\n  NetworkSignature : IPv4.Router=%s;IPv4.RouterHardwareAddress=%s\n  Router : %s\n}\n",
				g.Device, g.IP, g.MAC, g.IP)
		}
	}

	return out, nil
}
