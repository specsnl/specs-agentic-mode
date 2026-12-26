package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/specsnl/specs-agentic-mode/internal/config"
)

// write puts a config file named name with content in dir, and returns its path.
func write(t *testing.T, dir, name, content string) string {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func parse(t *testing.T, yaml string) config.Config {
	t.Helper()

	cfg, err := config.Parse([]byte(yaml))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	return cfg
}

func TestLoad_FromTheXDGConfigHome(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".config", config.AppName)

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	path := write(t, dir, "specs-agentic-mode.yaml", "fallback_profile: hybrid\n")

	cfg, err := config.Load(func(key string) string {
		if key == "HOME" {
			return home
		}

		return ""
	})
	if err != nil || cfg.Path != path || cfg.FallbackProfile != "hybrid" {
		t.Errorf("Load = %+v, %v; want fallback hybrid from %s", cfg, err, path)
	}
}

func TestLoadFrom_Found(t *testing.T) {
	for _, name := range config.FileNames {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := write(t, dir, name, "fallback_profile: hybrid\n")

			cfg, err := config.LoadFrom(dir)
			if err != nil {
				t.Fatalf("LoadFrom: %v", err)
			}

			if cfg.FallbackProfile != "hybrid" || cfg.Path != path {
				t.Errorf("LoadFrom = %+v, want fallback hybrid from %s", cfg, path)
			}
		})
	}
}

func TestLoadFrom_NoFileIsTheDefaults(t *testing.T) {
	cfg, err := config.LoadFrom(filepath.Join(t.TempDir(), "missing"))
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}

	if !reflect.DeepEqual(cfg, config.Default()) || cfg.Path != "" {
		t.Errorf("LoadFrom = %+v, want the defaults and no path", cfg)
	}
}

func TestLoadFrom_Ambiguous(t *testing.T) {
	dir := t.TempDir()
	for _, name := range config.FileNames {
		write(t, dir, name, "")
	}

	if _, err := config.LoadFrom(dir); !errors.Is(err, config.ErrAmbiguous) {
		t.Errorf("LoadFrom = %v, want ErrAmbiguous", err)
	}
}

func TestLoadFile_ErrorNamesTheFile(t *testing.T) {
	path := write(t, t.TempDir(), config.FileNames[0], "fallback_profile: nowhere\n")

	_, err := config.LoadFile(path)
	if !errors.Is(err, config.ErrInvalid) || !strings.Contains(err.Error(), path) {
		t.Errorf("LoadFile = %v, want ErrInvalid naming %s", err, path)
	}
}

func TestDefault(t *testing.T) {
	cfg := config.Default()

	if err := cfg.Validate(); err != nil {
		t.Fatalf("the defaults are invalid: %v", err)
	}

	if got := cfg.Names(); !reflect.DeepEqual(got, []string{"hybrid", "laptop", "server"}) {
		t.Errorf("Names = %v", got)
	}

	server := cfg.Profiles["server"]
	if server.IdleSleep != config.IdleSleepNever || server.LidClosed != config.LidClosedAwake ||
		!*server.SSH || server.Claude.DisablePlugins[0] != "crit" || server.Away.AdapterMAC != "" {
		t.Errorf("server = %+v", server)
	}

	if cfg.Watch.Interval() != 30*time.Second || cfg.Watch.AwayChecks != 2 {
		t.Errorf("watch = %+v", cfg.Watch)
	}

	laptop := cfg.Profiles["laptop"]
	if laptop.IdleSleep != config.IdleSleepBase || laptop.LidClosed != config.LidClosedBase || laptop.SSH != nil {
		t.Errorf("laptop is not the base: %+v", laptop)
	}

	// Every call is a fresh copy.
	*cfg.Profiles["server"].SSH = false
	if !*config.Default().Profiles["server"].SSH {
		t.Error("changing a Default changed the next one")
	}
}

func TestParse_EmptyIsTheDefaults(t *testing.T) {
	for _, data := range []string{"", "\n", "# nothing\n", "profiles:\n"} {
		if cfg := parse(t, data); !reflect.DeepEqual(cfg, config.Default()) {
			t.Errorf("Parse(%q) = %+v, want the defaults", data, cfg)
		}
	}
}

// A partial file changes what it says and keeps the rest of each profile.
func TestParse_PartialFileMergesPerProfile(t *testing.T) {
	cfg := parse(t, `
profiles:
  server:
    ssh: false
    display_sleep_minutes: { battery: 2 }
    claude:
      enable_plugins: [other@market]
    away:
      adapter_mac: "AA:BB:CC:00:11:22"
`)

	server := cfg.Profiles["server"]

	if *server.SSH {
		t.Error("ssh is not overridden")
	}

	if server.IdleSleep != config.IdleSleepNever || server.LidClosed != config.LidClosedAwake {
		t.Errorf("the defaults the file leaves out are gone: %+v", server)
	}

	if *server.DisplaySleepMinutes.Power != 5 || *server.DisplaySleepMinutes.Battery != 2 {
		t.Errorf("display_sleep_minutes = %+v, want power 5 (default) and battery 2", server.DisplaySleepMinutes)
	}

	if !reflect.DeepEqual(server.Claude.DisablePlugins, []string{"crit"}) ||
		!reflect.DeepEqual(server.Claude.EnablePlugins, []string{"other@market"}) {
		t.Errorf("claude = %+v", server.Claude)
	}

	if server.Away.AdapterMAC != "aa:bb:cc:00:11:22" || server.Away.SwitchTo != "laptop" {
		t.Errorf("away = %+v, want the MAC in lowercase and the default switch_to", server.Away)
	}

	if !reflect.DeepEqual(cfg.Profiles["hybrid"], config.Default().Profiles["hybrid"]) {
		t.Error("a profile the file leaves out is not the default")
	}
}

// A watch key left out keeps its default.
func TestParse_WatchMergesPerKey(t *testing.T) {
	cfg := parse(t, "watch:\n  interval_seconds: 10\n")

	if cfg.Watch.Interval() != 10*time.Second || cfg.Watch.AwayChecks != 2 {
		t.Errorf("watch = %+v, want 10 seconds and the default away_checks", cfg.Watch)
	}
}

func TestParse_Network(t *testing.T) {
	cfg := parse(t, "fallback_profile: hybrid\nprofiles:\n  laptop:\n    network:\n      - { gateway_mac: \"AA:BB:CC:DD:EE:01\" }\n      - { gateway_mac: \"aa:bb:cc:dd:ee:02\", switch_to: server }\n")

	want := []config.Network{{GatewayMAC: "aa:bb:cc:dd:ee:01", SwitchTo: "hybrid"}, {GatewayMAC: "aa:bb:cc:dd:ee:02", SwitchTo: "server"}}
	if got := cfg.Profiles["laptop"].Network; !reflect.DeepEqual(got, want) {
		t.Errorf("network = %+v, want %+v", got, want)
	}
}

// A switch without a switch_to goes to fallback_profile; one with keeps it.
func TestParse_SwitchToDefaultsToTheFallback(t *testing.T) {
	const office = "profiles:\n  office:\n    low_battery: { min_battery_percent: 50 }\n    away: { adapter_mac: \"aa:bb:cc:dd:ee:ff\" }\n"

	tests := []struct {
		name, yaml, want string
	}{
		{"default fallback", office, "laptop"},
		{"own fallback", "fallback_profile: hybrid\n" + office, "hybrid"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := parse(t, tt.yaml)

			p := cfg.Profiles["office"]
			if p.LowBattery.SwitchTo != tt.want || p.Away.SwitchTo != tt.want {
				t.Errorf("switch_to = %q and %q, want %q", p.LowBattery.SwitchTo, p.Away.SwitchTo, tt.want)
			}

			// The defaults name laptop themselves, whatever the fallback.
			if got := cfg.Profiles["hybrid"].LowBattery.SwitchTo; got != "laptop" {
				t.Errorf("hybrid's switch_to = %q, want laptop", got)
			}
		})
	}
}

func TestParse_NullTurnsASwitchOff(t *testing.T) {
	cfg := parse(t, "profiles:\n  server:\n    power_cut: null\n    claude:\n      disable_plugins: []\n")

	server := cfg.Profiles["server"]
	if server.PowerCut != nil || server.Claude.DisablePlugins != nil {
		t.Errorf("server = %+v, want power_cut off and no plugins", server)
	}
}

// A profile the defaults don't have starts empty: the base.
// A power_cut from before in_use_minutes, also in a profile without a default.
func TestParse_InUseMinutes(t *testing.T) {
	const cut = "max_minutes: 60, min_battery_percent: 20, wake_every_minutes: 30"

	for _, tt := range []struct {
		name, profile, cut string
		want               time.Duration
	}{
		{"left out in server", "server", "max_minutes: 60", 5 * time.Minute},
		{"set in server", "server", "in_use_minutes: 1", time.Minute},
		{"left out in another profile", "travel", cut, 5 * time.Minute},
		{"set in another profile", "travel", cut + ", in_use_minutes: 60", time.Hour},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := parse(t, "profiles:\n  "+tt.profile+":\n    power_cut: { "+tt.cut+" }\n")

			if got := cfg.Profiles[tt.profile].PowerCut.InUse(); got != tt.want {
				t.Errorf("InUse = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParse_AddedProfile(t *testing.T) {
	cfg := parse(t, `
fallback_profile: travel
profiles:
  travel:
    description: On the train
    display_sleep_minutes: { battery: 1 }
`)

	travel := cfg.Profiles["travel"]
	want := &config.Profile{
		Description:         "On the train",
		IdleSleep:           config.IdleSleepBase,
		LidClosed:           config.LidClosedBase,
		DisplaySleepMinutes: config.DisplaySleep{Battery: new(1)},
	}

	if !reflect.DeepEqual(travel, want) {
		t.Errorf("travel = %+v, want %+v", travel, want)
	}

	if cfg.FallbackProfile != "travel" || len(cfg.Profiles) != 4 {
		t.Errorf("cfg = %+v", cfg)
	}
}

// A typo is an error rather than a setting that silently does nothing.
func TestParse_UnknownKey(t *testing.T) {
	for _, data := range []string{
		"fallback: laptop\n",
		"profiles:\n  server:\n    idle: never\n",
		"profiles:\n  travel:\n    claude:\n      plugins: [crit]\n",
		"profiles:\n  server:\n    away:\n      mac: aa:bb:cc:dd:ee:ff\n",
		"watch:\n  interval: 10\n",
	} {
		_, err := config.Parse([]byte(data))
		if !errors.Is(err, config.ErrInvalid) || !strings.Contains(err.Error(), "not found") {
			t.Errorf("Parse(%q) = %v, want ErrInvalid for the unknown key", data, err)
		}
	}
}

func TestParse_InvalidValues(t *testing.T) {
	tests := []struct {
		name, yaml, want string
	}{
		{"profile name", "profiles:\n  Work: {}\n", "profiles.Work: a profile name"},
		{"fallback", "fallback_profile: travel\n", `fallback_profile: "travel" is not a profile`},
		{"idle_sleep", "profiles:\n  laptop:\n    idle_sleep: sometimes\n", `profiles.laptop.idle_sleep: "sometimes"`},
		{"lid_closed", "profiles:\n  laptop:\n    lid_closed: open\n", `profiles.laptop.lid_closed: "open"`},
		{"display", "profiles:\n  laptop:\n    display_sleep_minutes: { power: -1 }\n", "display_sleep_minutes.power: -1"},
		{"display max", "profiles:\n  laptop:\n    display_sleep_minutes: { battery: 5000 }\n", "display_sleep_minutes.battery: 5000"},
		{"plugin", "profiles:\n  laptop:\n    claude: { disable_plugins: [\"a b\"] }\n", `"a b" is not a plugin id`},
		{"plugin twice", "profiles:\n  laptop:\n    claude: { disable_plugins: [x], enable_plugins: [x] }\n", `"x" is also in`},
		{"mac", "profiles:\n  server:\n    away: { adapter_mac: aa-bb }\n", `"aa-bb" is not a MAC address`},
		{"switch_to missing", "profiles:\n  server:\n    away: { switch_to: travel }\n", `away.switch_to: "travel" is not a profile`},
		{"switch_to self", "profiles:\n  hybrid:\n    low_battery: { switch_to: hybrid }\n", `"hybrid" is this profile`},
		{"switch_to empty, fallback is this profile", "profiles:\n  laptop:\n    low_battery: { min_battery_percent: 10 }\n", "low_battery.switch_to: missing, and fallback_profile, where a switch goes without one, is this profile"},
		{"away switch_to empty, fallback is this profile", "fallback_profile: travel\nprofiles:\n  travel:\n    away: { adapter_mac: \"aa:bb:cc:dd:ee:ff\" }\n", "profiles.travel.away.switch_to: missing, and fallback_profile"},
		{"percent", "profiles:\n  hybrid:\n    low_battery: { min_battery_percent: 100 }\n", "min_battery_percent: 100"},
		{"max minutes", "profiles:\n  server:\n    power_cut: { max_minutes: 0 }\n", "power_cut.max_minutes: 0"},
		{"wake minutes", "profiles:\n  server:\n    power_cut: { wake_every_minutes: 2000 }\n", "wake_every_minutes: 2000"},
		{"in use minutes", "profiles:\n  server:\n    power_cut: { in_use_minutes: 0 }\n", "power_cut.in_use_minutes: 0 is not between 1 and 60"},
		{"in use minutes max", "profiles:\n  server:\n    power_cut: { in_use_minutes: 61 }\n", "power_cut.in_use_minutes: 61"},
		{"type", "profiles:\n  server:\n    ssh: maybe\n", "cannot unmarshal"},
		{"network mac", "profiles:\n  laptop:\n    network: [{ gateway_mac: router, switch_to: hybrid }]\n", `profiles.laptop.network[0].gateway_mac: "router" is not a MAC address`},
		{"network twice", "profiles:\n  laptop:\n    network:\n      - { gateway_mac: \"aa:bb:cc:dd:ee:ff\", switch_to: hybrid }\n      - { gateway_mac: \"AA:BB:CC:DD:EE:FF\", switch_to: server }\n", "profiles.laptop.network[1].gateway_mac: aa:bb:cc:dd:ee:ff is also network[0]"},
		{"network switch_to", "profiles:\n  laptop:\n    network: [{ gateway_mac: \"aa:bb:cc:dd:ee:ff\", switch_to: travel }]\n", `network[0].switch_to: "travel" is not a profile`},
		{"network fallback is this profile", "profiles:\n  laptop:\n    network: [{ gateway_mac: \"aa:bb:cc:dd:ee:ff\" }]\n", "network[0].switch_to: missing, and fallback_profile"},
		{"interval", "watch:\n  interval_seconds: 4\n", "watch.interval_seconds: 4 is not between 5 and 600"},
		{"interval max", "watch:\n  interval_seconds: 601\n", "watch.interval_seconds: 601"},
		{"away_checks", "watch:\n  away_checks: 0\n", "watch.away_checks: 0 is not between 1 and 10"},
		{"away_checks max", "watch:\n  away_checks: 11\n", "watch.away_checks: 11"},
		{"watch type", "watch:\n  away_checks: often\n", "cannot unmarshal"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := config.Parse([]byte(tt.yaml))
			if !errors.Is(err, config.ErrInvalid) || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Parse = %v, want ErrInvalid containing %q", err, tt.want)
			}
		})
	}
}

// Automatic switches that repeat for as long as the Mac stays on battery as it
// is are an error, once per circle; the ones that end somewhere aren't.
func TestValidate_Circles(t *testing.T) {
	const (
		x = `adapter_mac: "aa:bb:cc:dd:ee:01"`
		y = `adapter_mac: "aa:bb:cc:dd:ee:02"`
	)

	profiles := func(lines ...string) string { return "profiles:\n  " + strings.Join(lines, "\n  ") + "\n" }

	for _, tt := range []struct {
		name, yaml string
		want       []string
	}{
		{
			"low_battery",
			profiles(
				"a: { low_battery: { min_battery_percent: 50, switch_to: b } }",
				"b: { low_battery: { min_battery_percent: 50, switch_to: a } }",
			),
			[]string{"a (low_battery), b (low_battery) and back to a"},
		},
		{
			"low_battery at different percentages, with a default profile",
			profiles("laptop: { low_battery: { min_battery_percent: 1, switch_to: hybrid } }"),
			[]string{"hybrid (low_battery), laptop (low_battery) and back to hybrid"},
		},
		{
			"low_battery through the fallback",
			"fallback_profile: b\n" + profiles(
				"a: { low_battery: { min_battery_percent: 50 } }",
				"b: { low_battery: { min_battery_percent: 20, switch_to: a } }",
			),
			[]string{"a (low_battery), b (low_battery) and back to a"},
		},
		{
			"low_battery over three profiles, and one that leads there",
			profiles(
				"a: { low_battery: { min_battery_percent: 50, switch_to: c } }",
				"b: { low_battery: { min_battery_percent: 40, switch_to: a } }",
				"c: { low_battery: { min_battery_percent: 30, switch_to: b } }",
				"d: { low_battery: { min_battery_percent: 60, switch_to: c } }",
			),
			[]string{"a (low_battery), c (low_battery), b (low_battery) and back to a"},
		},
		{
			"two circles",
			profiles(
				"a: { low_battery: { min_battery_percent: 50, switch_to: b } }",
				"b: { low_battery: { min_battery_percent: 50, switch_to: a } }",
				"c: { low_battery: { min_battery_percent: 50, switch_to: d } }",
				"d: { low_battery: { min_battery_percent: 50, switch_to: c } }",
			),
			[]string{
				"a (low_battery), b (low_battery) and back to a",
				"c (low_battery), d (low_battery) and back to c",
			},
		},
		{
			"low_battery at home, with one away_checks",
			"watch: { away_checks: 1 }\n" + profiles(
				"a: { away: { "+x+" }, low_battery: { min_battery_percent: 50, switch_to: b } }",
				"b: { away: { "+y+" }, low_battery: { min_battery_percent: 50, switch_to: a } }",
			),
			[]string{"a (low_battery), b (low_battery) and back to a"},
		},
		{
			"away",
			profiles("a: { away: { "+x+", switch_to: b } }", "b: { away: { "+y+", switch_to: a } }"),
			[]string{"a (away), b (away) and back to a"},
		},
		{
			"away through the fallback, over three profiles",
			"fallback_profile: a\n" + profiles(
				"a: { away: { "+x+", switch_to: b } }",
				"b: { away: { "+x+", switch_to: c } }",
				"c: { away: { "+x+" } }",
			),
			[]string{"a (away), b (away), c (away) and back to a"},
		},
		{
			"away, on a battery too full for a low_battery that ends",
			profiles(
				"a: { away: { "+x+", switch_to: b }, low_battery: { min_battery_percent: 20, switch_to: laptop } }",
				"b: { away: { "+x+", switch_to: a } }",
			),
			[]string{"a (away), b (away) and back to a"},
		},
		{
			"away without an adapter_mac",
			profiles("a: { away: { "+x+", switch_to: b } }", "b: { away: { switch_to: a } }"),
			nil,
		},
		{
			"away and low_battery",
			profiles(
				"a: { away: { "+x+", switch_to: b } }",
				"b: { low_battery: { min_battery_percent: 20, switch_to: a } }",
			),
			[]string{"a (away), b (low_battery) and back to a"},
		},
		{
			// a goes to laptop below 50%, and b stays from 30%.
			"away and low_battery, never on the same battery",
			profiles(
				"a: { away: { "+x+", switch_to: b }, low_battery: { min_battery_percent: 50, switch_to: laptop } }",
				"b: { low_battery: { min_battery_percent: 30, switch_to: a } }",
			),
			nil,
		},
		{
			"away and low_battery, with away first",
			"watch: { away_checks: 1 }\n" + profiles(
				"a: { away: { "+x+", switch_to: b }, low_battery: { min_battery_percent: 50, switch_to: laptop } }",
				"b: { low_battery: { min_battery_percent: 30, switch_to: a } }",
			),
			[]string{"a (away), b (low_battery) and back to a"},
		},
		{
			// a needs the adapter to get to its low_battery, and b needs it gone.
			"away and low_battery, never with the same adapter",
			"watch: { away_checks: 1 }\n" + profiles(
				"a: { away: { "+x+" }, low_battery: { min_battery_percent: 50, switch_to: b } }",
				"b: { away: { "+x+", switch_to: a } }",
			),
			nil,
		},
		{
			"away and low_battery, with one of two adapters",
			"watch: { away_checks: 1 }\n" + profiles(
				"a: { away: { "+x+" }, low_battery: { min_battery_percent: 50, switch_to: b } }",
				"b: { away: { "+y+", switch_to: a } }",
			),
			[]string{"a (low_battery), b (away) and back to a"},
		},
		{
			"chains that end",
			profiles(
				"server: { away: { "+x+" }, low_battery: { min_battery_percent: 10, switch_to: hybrid } }",
				"a: { away: { "+y+", switch_to: server }, low_battery: { min_battery_percent: 50, switch_to: server } }",
			),
			nil,
		},
		{
			"networks in both directions",
			profiles(
				`hybrid: { network: [{ gateway_mac: "00:00:5e:00:53:01", switch_to: laptop }] }`,
				`laptop: { network: [{ gateway_mac: "00:00:5e:00:53:02", switch_to: hybrid }] }`,
			),
			nil,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := config.Parse([]byte(tt.yaml))

			var got []string

			if err != nil {
				if !errors.Is(err, config.ErrInvalid) {
					t.Errorf("Parse = %v, want ErrInvalid", err)
				}

				for line := range strings.Lines(strings.TrimPrefix(err.Error(), "invalid config: ")) {
					got = append(got, strings.TrimSpace(strings.TrimPrefix(line, "the automatic switches go in a circle: ")))
				}
			}

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("circles = %q, want %q", got, tt.want)
			}
		})
	}
}

// Every problem is reported, not only the first.
func TestValidate_ReportsEveryProblem(t *testing.T) {
	_, err := config.Parse([]byte("fallback_profile: x\nprofiles:\n  laptop:\n    idle_sleep: y\n"))
	if err == nil || !strings.Contains(err.Error(), "fallback_profile") || !strings.Contains(err.Error(), "idle_sleep") {
		t.Errorf("Parse = %v, want both problems", err)
	}
}

func TestConfig_Profile(t *testing.T) {
	cfg := config.Default()

	if p, err := cfg.Profile("server"); err != nil || p != cfg.Profiles["server"] {
		t.Errorf("Profile(server) = %v, %v", p, err)
	}

	if _, err := cfg.Profile("travel"); !errors.Is(err, config.ErrUnknownProfile) {
		t.Errorf("Profile(travel) = %v, want ErrUnknownProfile", err)
	}
}

func TestHash(t *testing.T) {
	base := parse(t, "").Profiles["server"].Hash()

	same := []string{
		"profiles:\n  server:\n    description: Something else\n",
		"profiles:\n  server:\n    away: { adapter_mac: \"aa:bb:cc:dd:ee:ff\" }\n",
		"profiles:\n  server:\n    power_cut: null\n",
		"profiles:\n  server:\n    idle_sleep: never\n",
	}
	for _, data := range same {
		if got := parse(t, data).Profiles["server"].Hash(); got != base {
			t.Errorf("Hash after %q changed; it covers only what use applies", data)
		}
	}

	changed := []string{
		"profiles:\n  server:\n    ssh: false\n",
		"profiles:\n  server:\n    idle_sleep: never_on_power\n",
		"profiles:\n  server:\n    lid_closed: awake_on_power\n",
		"profiles:\n  server:\n    display_sleep_minutes: { power: 6 }\n",
		"profiles:\n  server:\n    claude: { enable_plugins: [x] }\n",
	}
	for _, data := range changed {
		if got := parse(t, data).Profiles["server"].Hash(); got == base {
			t.Errorf("Hash after %q is unchanged", data)
		}
	}

	a := parse(t, "profiles:\n  laptop:\n    claude: { disable_plugins: [a, b] }\n").Profiles["laptop"].Hash()
	b := parse(t, "profiles:\n  laptop:\n    claude: { disable_plugins: [b, a] }\n").Profiles["laptop"].Hash()

	if a != b {
		t.Error("the order of the plugins changes the hash")
	}

	if parse(t, "").Profiles["laptop"].Hash() != parse(t, "profiles:\n  laptop:\n    idle_sleep: base\n").Profiles["laptop"].Hash() {
		t.Error("idle_sleep: base and no idle_sleep hash differently")
	}
}
