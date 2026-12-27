// Package mac reads the Mac's live state without root: the power settings per
// power source, disablesleep, SSH, the power source and battery, and the lid.
package mac

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/specsnl/specs-agentic-mode/internal/infra"
)

// Source is a power source.
type Source string

const (
	// Power is the adapter: pmset's "AC Power" and -c.
	Power Source = "power"
	// Battery is pmset's "Battery Power" and -b.
	Battery Source = "battery"
)

// Sources are the power sources, in the order they are shown.
var Sources = []Source{Power, Battery}

// Flag is the source's pmset flag.
func (s Source) Flag() string {
	if s == Battery {
		return "-b"
	}

	return "-c"
}

// PowerKeys are the pmset settings per power source that sam saves in the base
// and sets.
var PowerKeys = []string{"sleep", "standby", "disksleep", "powernap", "displaysleep"}

// Values are pmset settings by key.
type Values map[string]int

// Settings is everything sam sets: what the base saves and a profile changes.
type Settings struct {
	// Power holds PowerKeys per power source. A Mac without a battery has no
	// Battery, and a key the Mac doesn't have is missing.
	Power map[Source]Values `json:"power"`

	// DisableSleep is pmset's disablesleep: no sleep, not even with the lid
	// closed.
	DisableSleep bool `json:"disablesleep"`

	// SSH is Remote Login.
	SSH bool `json:"ssh"`
}

// Clone returns a deep copy.
func (s Settings) Clone() Settings {
	c := s
	c.Power = make(map[Source]Values, len(s.Power))

	for source, values := range s.Power {
		c.Power[source] = maps.Clone(values)
	}

	return c
}

// Supply is the power source the Mac is drawing from, and its battery.
type Supply struct {
	Source Source `json:"source"`

	// BatteryPercent is the charge of the internal battery; nil without one.
	BatteryPercent *int `json:"battery_percent"`
}

// OnBattery reports whether the Mac is drawing from its battery.
func (s Supply) OnBattery() bool { return s.Source == Battery }

// Lid is the lid's state; a Mac without one (a desktop) has neither.
type Lid struct {
	Present bool `json:"present"`
	Closed  bool `json:"closed"`
}

// State is the live state.
type State struct {
	Settings Settings `json:"settings"`
	Supply   Supply   `json:"supply"`
	Lid      Lid      `json:"lid"`
}

// The programs, by absolute path: launchd's PATH is short, and a program
// earlier on the user's PATH must not answer instead.
const (
	PMSet     = "/usr/bin/pmset"
	IOReg     = "/usr/sbin/ioreg"
	Launchctl = "/bin/launchctl"
)

// SSHService is Remote Login's launchd service.
const SSHService = "system/com.openssh.sshd"

// launchctlNotFound is launchctl's exit code for a service it can't find.
const launchctlNotFound = 113

// ErrParse is output in a shape the parsers don't know.
var ErrParse = errors.New("unexpected output")

// Reader reads the live state through a Runner.
type Reader struct {
	Runner infra.Runner
}

// Read reads the whole live state.
func (r Reader) Read(ctx context.Context) (State, error) {
	var (
		st  State
		err error
	)

	if st.Settings, err = r.ReadSettings(ctx); err != nil {
		return State{}, err
	}

	if st.Supply, err = r.ReadSupply(ctx); err != nil {
		return State{}, err
	}

	if st.Lid, err = r.ReadLid(ctx); err != nil {
		return State{}, err
	}

	return st, nil
}

// ReadSettings reads what sam sets.
func (r Reader) ReadSettings(ctx context.Context) (Settings, error) {
	custom, err := r.output(ctx, PMSet, "-g", "custom")
	if err != nil {
		return Settings{}, err
	}

	power, err := ParseCustom(custom)
	if err != nil {
		return Settings{}, err
	}

	global, err := r.output(ctx, PMSet, "-g")
	if err != nil {
		return Settings{}, err
	}

	ssh, err := r.ReadSSH(ctx)
	if err != nil {
		return Settings{}, err
	}

	return Settings{Power: power, DisableSleep: ParseSleepDisabled(global), SSH: ssh}, nil
}

// ReadSupply reads the power source and the battery.
func (r Reader) ReadSupply(ctx context.Context) (Supply, error) {
	out, err := r.output(ctx, PMSet, "-g", "ps")
	if err != nil {
		return Supply{}, err
	}

	return ParsePS(out)
}

// ReadLid reads whether the lid is closed.
func (r Reader) ReadLid(ctx context.Context) (Lid, error) {
	out, err := r.output(ctx, IOReg, "-r", "-k", "AppleClamshellState", "-d", "1")
	if err != nil {
		return Lid{}, err
	}

	return ParseClamshell(out), nil
}

// ReadSSH reports whether Remote Login is on: launchd has its service when it
// is, and doesn't know it when it's off.
func (r Reader) ReadSSH(ctx context.Context) (bool, error) {
	var stderr bytes.Buffer

	_, err := r.Runner.Output(ctx, infra.Command{Name: Launchctl, Args: []string{"print", SSHService}, Stderr: &stderr})
	if err == nil {
		return true, nil
	}

	if code, ok := infra.ExitCode(err); ok && code == launchctlNotFound {
		return false, nil
	}

	return false, fmt.Errorf("read whether SSH is on: %w: %s", err, strings.TrimSpace(stderr.String()))
}

func (r Reader) output(ctx context.Context, name string, args ...string) ([]byte, error) {
	out, err := r.Runner.Output(ctx, infra.Command{Name: name, Args: args})
	if err != nil {
		return nil, fmt.Errorf("read the power settings: %w", err)
	}

	return out, nil
}

// sections maps pmset -g custom's headings to sources. "UPS Power" is left
// out: sam doesn't set it.
var sections = map[string]Source{"AC Power:": Power, "Battery Power:": Battery}

// ParseCustom parses `pmset -g custom`: PowerKeys per power source.
func ParseCustom(out []byte) (map[Source]Values, error) {
	power := map[Source]Values{}

	var current Values

	for line := range strings.Lines(string(out)) {
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			current = nil

			if source, ok := sections[strings.TrimSpace(line)]; ok {
				current = Values{}
				power[source] = current
			}

			continue
		}

		fields := strings.Fields(line)
		if current == nil || len(fields) != 2 || !slices.Contains(PowerKeys, fields[0]) {
			continue
		}

		v, err := strconv.Atoi(fields[1])
		if err != nil {
			return nil, fmt.Errorf("pmset -g custom: %w: %q", ErrParse, strings.TrimSpace(line))
		}

		current[fields[0]] = v
	}

	if len(power[Power]) == 0 {
		return nil, fmt.Errorf("pmset -g custom: %w: no AC Power settings", ErrParse)
	}

	return power, nil
}

// ParseSleepDisabled parses `pmset -g`: disablesleep shows as SleepDisabled 1
// when it's on; a missing line is off.
func ParseSleepDisabled(out []byte) bool {
	for line := range strings.Lines(string(out)) {
		if fields := strings.Fields(line); len(fields) >= 2 && fields[0] == "SleepDisabled" {
			return fields[1] == "1"
		}
	}

	return false
}

var (
	drawingFrom = regexp.MustCompile(`Now drawing from '([^']+)'`)
	battery     = regexp.MustCompile(`(?m)^\s*-InternalBattery-\d+.*?\t(\d+)%`)
)

// ParsePS parses `pmset -g ps`.
func ParsePS(out []byte) (Supply, error) {
	m := drawingFrom.FindSubmatch(out)
	if m == nil {
		return Supply{}, fmt.Errorf("pmset -g ps: %w: no power source", ErrParse)
	}

	supply := Supply{Source: Power}
	if string(m[1]) == "Battery Power" {
		supply.Source = Battery
	}

	if b := battery.FindSubmatch(out); b != nil {
		percent, err := strconv.Atoi(string(b[1]))
		if err != nil {
			return Supply{}, fmt.Errorf("pmset -g ps: %w: battery %q", ErrParse, b[1])
		}

		supply.BatteryPercent = &percent
	}

	return supply, nil
}

var clamshell = regexp.MustCompile(`"AppleClamshellState" = (Yes|No)`)

// ParseClamshell parses `ioreg -r -k AppleClamshellState`; a Mac without a lid
// has no AppleClamshellState.
func ParseClamshell(out []byte) Lid {
	m := clamshell.FindSubmatch(out)
	if m == nil {
		return Lid{}
	}

	return Lid{Present: true, Closed: string(m[1]) == "Yes"}
}

var hidIdleTime = regexp.MustCompile(`"HIDIdleTime" = (\d+)`)

// ParseIdle parses `ioreg -r -c IOHIDSystem`: the nanoseconds since the last
// input.
func ParseIdle(out []byte) (time.Duration, error) {
	m := hidIdleTime.FindSubmatch(out)
	if m == nil {
		return 0, fmt.Errorf("ioreg -c IOHIDSystem: %w: no HIDIdleTime", ErrParse)
	}

	ns, err := strconv.ParseInt(string(m[1]), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("ioreg -c IOHIDSystem: %w: HIDIdleTime %s", ErrParse, m[1])
	}

	return time.Duration(ns), nil
}

// ReadIdle returns the time since the last keyboard, mouse or trackpad input.
func (r Reader) ReadIdle(ctx context.Context) (time.Duration, error) {
	out, err := r.Runner.Output(ctx, infra.Command{Name: IOReg, Args: []string{"-r", "-c", "IOHIDSystem", "-d", "1"}})
	if err != nil {
		return 0, fmt.Errorf("read the time since the last input: %w", err)
	}

	return ParseIdle(out)
}

// displayPort is the IOKit class of a DisplayPort connection. HDMI ports and
// screens behind a dock have one too, the screen of the Mac itself doesn't.
const displayPort = "IOPortTransportStateDisplayPort"

var sinkCount = regexp.MustCompile(`"SinkCount" = (\d+)`)

// ParseExternalScreen parses `ioreg -r -c IOPortTransportStateDisplayPort`:
// whether a connection has a screen at its other end, also one in standby. When
// a screen is turned off, its count is 0 or its connection disappears; without
// any connection there is no output.
func ParseExternalScreen(out []byte) (bool, error) {
	counts := sinkCount.FindAllSubmatch(out, -1)
	if len(counts) == 0 && len(bytes.TrimSpace(out)) > 0 {
		return false, fmt.Errorf("ioreg -c %s: %w: no SinkCount", displayPort, ErrParse)
	}

	return slices.ContainsFunc(counts, func(m [][]byte) bool { return string(m[1]) != "0" }), nil
}

// ReadExternalScreen reports whether an external screen is attached.
func (r Reader) ReadExternalScreen(ctx context.Context) (bool, error) {
	out, err := r.Runner.Output(ctx, infra.Command{Name: IOReg, Args: []string{"-r", "-c", displayPort, "-d", "1"}})
	if err != nil {
		return false, fmt.Errorf("read whether there is an external screen: %w", err)
	}

	return ParseExternalScreen(out)
}

// Sysctl is sysctl, by absolute path.
const Sysctl = "/usr/sbin/sysctl"

// BootSessionKey is the UUID the kernel makes at every start of the Mac. It
// stays the same while the Mac sleeps or its clock is set; kern.boottime moves
// with the clock.
const BootSessionKey = "kern.bootsessionuuid"

var uuid = regexp.MustCompile(`^[0-9A-Fa-f]{8}(-[0-9A-Fa-f]{4}){3}-[0-9A-Fa-f]{12}$`)

// ParseBootSession parses `sysctl -n kern.bootsessionuuid`.
func ParseBootSession(out []byte) (string, error) {
	id := strings.TrimSpace(string(out))
	if !uuid.MatchString(id) {
		return "", fmt.Errorf("sysctl %s: %w: %q", BootSessionKey, ErrParse, id)
	}

	return id, nil
}

// ReadBootSession returns the UUID of this start of the Mac.
func (r Reader) ReadBootSession(ctx context.Context) (string, error) {
	var stderr bytes.Buffer

	out, err := r.Runner.Output(ctx, infra.Command{Name: Sysctl, Args: []string{"-n", BootSessionKey}, Stderr: &stderr})
	if err != nil {
		return "", fmt.Errorf("read which start of the Mac this is: %w: %s", err, strings.TrimSpace(stderr.String()))
	}

	return ParseBootSession(out)
}

// Ifconfig is ifconfig, by absolute path.
const Ifconfig = "/sbin/ifconfig"

var ether = regexp.MustCompile(`(?m)^\s+ether ([0-9a-fA-F:]{17})\b`)

// ParseEther returns the MAC addresses in `ifconfig` output, in lowercase:
// every interface there is, connected or not.
func ParseEther(out []byte) []string {
	var macs []string

	for _, m := range ether.FindAllSubmatch(out, -1) {
		macs = append(macs, strings.ToLower(string(m[1])))
	}

	return macs
}

// ReadAdapters returns the MAC addresses of the network interfaces there are.
func (r Reader) ReadAdapters(ctx context.Context) ([]string, error) {
	out, err := r.ifconfig(ctx)
	if err != nil {
		return nil, err
	}

	return ParseEther(out), nil
}

// ifconfig runs ifconfig and keeps its stderr out of sight: it warns about
// interfaces it can't query, "Device not configured", and still succeeds. The
// warnings only show in the error when it fails.
func (r Reader) ifconfig(ctx context.Context) ([]byte, error) {
	var stderr bytes.Buffer

	out, err := r.Runner.Output(ctx, infra.Command{Name: Ifconfig, Stderr: &stderr})
	if err != nil {
		return nil, fmt.Errorf("read the network interfaces: %w: %s", err, strings.TrimSpace(stderr.String()))
	}

	return out, nil
}

// Networksetup is networksetup, by absolute path.
const Networksetup = "/usr/sbin/networksetup"

// Port is a hardware port as `networksetup -listallhardwareports` lists it.
type Port struct {
	Name   string `json:"name"`
	Device string `json:"device"`
	// MAC is in lowercase; empty for a port without one.
	MAC string `json:"mac"`
}

// Adapter is a cabled network adapter, and whether it has a link now.
type Adapter struct {
	Port

	Active bool `json:"active"`
}

var (
	portLine   = regexp.MustCompile(`^(Hardware Port|Device|Ethernet Address): (.*)$`)
	macAddress = regexp.MustCompile(`^[0-9a-f]{2}(:[0-9a-f]{2}){5}$`)
	ifaceLine  = regexp.MustCompile(`^(\S+): flags=`)
)

// ParseHardwarePorts returns the ports in `networksetup -listallhardwareports`
// output.
func ParseHardwarePorts(out []byte) []Port {
	var (
		ports []Port
		port  *Port
	)

	for line := range strings.Lines(string(out)) {
		m := portLine.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}

		switch m[1] {
		case "Hardware Port":
			ports = append(ports, Port{Name: m[2]})
			port = &ports[len(ports)-1]
		case "Device":
			if port != nil {
				port.Device = m[2]
			}
		case "Ethernet Address":
			if addr := strings.ToLower(m[2]); port != nil && macAddress.MatchString(addr) {
				port.MAC = addr
			}
		}
	}

	return ports
}

// ParseLinks returns the interfaces in `ifconfig` output whose status is
// active.
func ParseLinks(out []byte) map[string]bool {
	links := map[string]bool{}

	var iface string

	for line := range strings.Lines(string(out)) {
		if m := ifaceLine.FindStringSubmatch(line); m != nil {
			iface = m[1]

			continue
		}

		if iface != "" && strings.TrimSpace(line) == "status: active" {
			links[iface] = true
		}
	}

	return links
}

// Cabled returns the ports that are cabled network adapters: not Wi-Fi,
// Bluetooth, Thunderbolt or a bridge, and with a globally unique MAC address,
// since one that is locally administered is a virtual interface. links says
// which have a link.
func Cabled(ports []Port, links map[string]bool) []Adapter {
	var adapters []Adapter

	for _, p := range ports {
		if p.MAC == "" || locallyAdministered(p.MAC) || strings.HasPrefix(p.Device, "bridge") {
			continue
		}

		if slices.ContainsFunc([]string{"Wi-Fi", "AirPort", "Bluetooth", "Thunderbolt"}, func(prefix string) bool {
			return strings.HasPrefix(p.Name, prefix)
		}) {
			continue
		}

		adapters = append(adapters, Adapter{Port: p, Active: links[p.Device]})
	}

	return adapters
}

func locallyAdministered(mac string) bool {
	first, err := strconv.ParseUint(mac[:2], 16, 8)

	return err == nil && first&0x02 != 0
}

// ReadCabled returns the cabled network adapters, and which have a link.
func (r Reader) ReadCabled(ctx context.Context) ([]Adapter, error) {
	ports, err := r.Runner.Output(ctx, infra.Command{Name: Networksetup, Args: []string{"-listallhardwareports"}})
	if err != nil {
		return nil, fmt.Errorf("list the hardware ports: %w", err)
	}

	ifconfig, err := r.ifconfig(ctx)
	if err != nil {
		return nil, err
	}

	return Cabled(ParseHardwarePorts(ports), ParseLinks(ifconfig)), nil
}

// Scutil reads the network state from configd, by absolute path.
const Scutil = "/usr/sbin/scutil"

// Gateway is the router of a network the Mac is on: its IP address, the
// interface it's reached through, and its MAC address, which tells one network
// from another. macOS keeps the Wi-Fi name, and the ARP and routing tables'
// MAC addresses, from a program without Local Network permission; configd's
// network signature it doesn't.
type Gateway struct {
	IP     string `json:"ip"`
	Device string `json:"device"`
	MAC    string `json:"mac"`
}

// serviceKeys is scutil's command for the IPv4 state of every network service.
const serviceKeys = "list State:/Network/Service/[^/]+/IPv4\n"

var serviceKey = regexp.MustCompile(`(?m)= (State:/Network/Service/[^/\s]+/IPv4)$`)

// ParseServiceKeys returns the keys in the output of scutil's list.
func ParseServiceKeys(out []byte) []string {
	var keys []string

	for _, m := range serviceKey.FindAllSubmatch(out, -1) {
		keys = append(keys, string(m[1]))
	}

	return keys
}

var routerMAC = regexp.MustCompile(`IPv4\.RouterHardwareAddress=([0-9a-fA-F:]+)`)

// ParseServiceIPv4 returns the routers in the output of scutil's show for
// services' IPv4 state: one per service with a router's hardware address in
// its network signature. A VPN's service has none and is left out.
func ParseServiceIPv4(out []byte) []Gateway {
	var (
		gateways []Gateway
		g        Gateway
	)

	for line := range strings.Lines(string(out)) {
		line = strings.TrimRight(line, "\n")

		switch {
		case line == "<dictionary> {":
			g = Gateway{}
		case line == "}":
			if g.MAC != "" {
				gateways = append(gateways, g)
			}
		case strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "   "):
			key, value, _ := strings.Cut(strings.TrimSpace(line), " : ")

			switch key {
			case "InterfaceName":
				g.Device = value
			case "Router":
				g.IP = value
			case "NetworkSignature":
				if m := routerMAC.FindStringSubmatch(value); m != nil {
					g.MAC = normalizeMAC(m[1])
				}
			}
		}
	}

	return gateways
}

// normalizeMAC writes a MAC address in the two-digit lowercase form; macOS
// leaves out leading zeros.
func normalizeMAC(s string) string {
	parts := strings.Split(strings.ToLower(s), ":")
	for i, p := range parts {
		if len(p) == 1 {
			parts[i] = "0" + p
		}
	}

	return strings.Join(parts, ":")
}

// ReadGateways returns the routers of the networks the Mac is on.
func (r Reader) ReadGateways(ctx context.Context) ([]Gateway, error) {
	list, err := r.Runner.Output(ctx, infra.Command{Name: Scutil, Stdin: strings.NewReader(serviceKeys)})
	if err != nil {
		return nil, fmt.Errorf("list the network services: %w", err)
	}

	keys := ParseServiceKeys(list)
	if len(keys) == 0 {
		return nil, nil
	}

	var show strings.Builder
	for _, key := range keys {
		fmt.Fprintf(&show, "show %s\n", key)
	}

	out, err := r.Runner.Output(ctx, infra.Command{Name: Scutil, Stdin: strings.NewReader(show.String())})
	if err != nil {
		return nil, fmt.Errorf("read the network services: %w", err)
	}

	return ParseServiceIPv4(out), nil
}

// GatewayMACs returns the gateways' MAC addresses, each once.
func GatewayMACs(gateways []Gateway) []string {
	var macs []string

	for _, g := range gateways {
		if !slices.Contains(macs, g.MAC) {
			macs = append(macs, g.MAC)
		}
	}

	return macs
}
