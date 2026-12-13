package profile_test

import (
	"reflect"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/config"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/mac/mactest"
	"github.com/specsnl/specs-agentic-mode/internal/profile"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

func settings(t *testing.T, yaml, name string) config.Settings {
	t.Helper()

	cfg, err := config.Parse([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}

	return cfg.Profiles[name].Settings()
}

func TestExpect_Laptop(t *testing.T) {
	base := mactest.Laptop().Settings

	exp := profile.Expect(base, settings(t, "", "laptop"), mac.Power)
	if !reflect.DeepEqual(exp.Settings, base) || len(exp.Owned) != 0 {
		t.Errorf("laptop = %+v, want the base and nothing owned", exp)
	}
}

func TestExpect_Server(t *testing.T) {
	base := mactest.Laptop().Settings
	exp := profile.Expect(base, settings(t, "", "server"), mac.Battery)

	want := map[mac.Source]mac.Values{
		mac.Power:   {"sleep": 0, "standby": 0, "disksleep": 0, "powernap": 0, "displaysleep": 5},
		mac.Battery: {"sleep": 0, "standby": 0, "disksleep": 0, "powernap": 0, "displaysleep": 5},
	}
	if !reflect.DeepEqual(exp.Settings.Power, want) || !exp.Settings.DisableSleep || !exp.Settings.SSH {
		t.Errorf("server = %+v", exp.Settings)
	}

	if len(exp.Owned) != 12 {
		t.Errorf("Owned = %v, want every power key, disablesleep and ssh", exp.Owned)
	}

	if base.Power[mac.Power]["sleep"] != 1 {
		t.Error("Expect changed the base")
	}
}

func TestExpect_PerKey(t *testing.T) {
	base := mactest.Laptop().Settings

	tests := []struct {
		name   string
		yaml   string
		source mac.Source
		check  func(exp profile.Expected) bool
	}{
		{
			"never_on_power keeps the battery's", "idle_sleep: never_on_power", mac.Power,
			func(e profile.Expected) bool {
				return e.Settings.Power[mac.Power]["sleep"] == 0 && e.Settings.Power[mac.Battery]["sleep"] == 1 &&
					e.Owned["power.powernap"] && !e.Owned["battery.sleep"]
			},
		},
		{
			"awake_on_power on power", "lid_closed: awake_on_power", mac.Power,
			func(e profile.Expected) bool { return e.Settings.DisableSleep && e.Owned[profile.DisableSleep] },
		},
		{
			"awake_on_power on battery", "lid_closed: awake_on_power", mac.Battery,
			func(e profile.Expected) bool { return !e.Settings.DisableSleep && e.Owned[profile.DisableSleep] },
		},
		{
			"with display", "lid_closed: awake_on_power_with_display", mac.Power,
			func(e profile.Expected) bool { return !e.Settings.DisableSleep && e.Owned[profile.DisableSleep] },
		},
		{
			"display on battery only", "display_sleep_minutes: { battery: 0 }", mac.Power,
			func(e profile.Expected) bool {
				return e.Settings.Power[mac.Battery]["displaysleep"] == 0 && e.Settings.Power[mac.Power]["displaysleep"] == 10 &&
					len(e.Owned) == 1
			},
		},
		{
			"ssh off", "ssh: false", mac.Power,
			func(e profile.Expected) bool { return !e.Settings.SSH && e.Owned[profile.SSH] },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := settings(t, "profiles:\n  p:\n    "+tt.yaml+"\n", "p")
			if exp := profile.Expect(base, s, tt.source); !tt.check(exp) {
				t.Errorf("Expect = %+v", exp)
			}
		})
	}
}

// A Mac without a battery, or without standby, gets only what it has.
func TestExpect_MissingKeys(t *testing.T) {
	base := mac.Settings{Power: map[mac.Source]mac.Values{mac.Power: {"sleep": 1, "displaysleep": 10}}}

	exp := profile.Expect(base, settings(t, "", "server"), mac.Power)
	if !reflect.DeepEqual(exp.Settings.Power, map[mac.Source]mac.Values{mac.Power: {"sleep": 0, "displaysleep": 5}}) {
		t.Errorf("Power = %v", exp.Settings.Power)
	}
}

func active(t *testing.T, name string) (*state.Active, *config.Profile) {
	t.Helper()

	p := config.Default().Profiles[name]

	return &state.Active{Profile: name, Hash: p.Hash(), Applied: p.Settings()}, p
}

func TestCompare_NoDifferences(t *testing.T) {
	live := mactest.Laptop()
	a, p := active(t, "laptop")

	if diffs := profile.Compare(live, live.Settings, a, p); diffs != nil {
		t.Errorf("Compare = %v, want nothing", diffs)
	}
}

func TestCompare_ThreeKinds(t *testing.T) {
	base := mactest.Laptop().Settings
	a, _ := active(t, "server")

	live := mactest.Laptop()
	live.Settings = profile.Expect(base, a.Applied, mac.Power).Settings
	live.Settings.Power[mac.Battery]["displaysleep"] = 7 // the profile sets it
	live.Settings.SSH = false                            // the profile sets it

	// A profile that changed in the config.
	changed, err := config.Parse([]byte("profiles:\n  server:\n    display_sleep_minutes: { power: 9 }\n"))
	if err != nil {
		t.Fatal(err)
	}

	got := profile.Compare(live, base, a, changed.Profiles["server"])
	want := []profile.Difference{
		{Kind: profile.KindProfile, Setting: "battery.displaysleep", Live: "7", Expected: "5", Profile: "server"},
		{Kind: profile.KindProfile, Setting: "ssh", Live: "off", Expected: "on", Profile: "server"},
		{Kind: profile.KindChanged, Profile: "server"},
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("Compare = %+v\nwant %+v", got, want)
	}

	// A setting hybrid doesn't set differs from the base.
	h, hp := active(t, "hybrid")
	live.Settings = profile.Expect(base, h.Applied, mac.Power).Settings
	live.Settings.Power[mac.Power]["displaysleep"] = 3

	got = profile.Compare(live, base, h, hp)
	want = []profile.Difference{{Kind: profile.KindBase, Setting: "power.displaysleep", Live: "3", Expected: "10"}}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("Compare = %+v\nwant %+v", got, want)
	}
}

// hybrid's disablesleep follows the power source.
func TestCompare_AwakeOnPowerFollowsTheSource(t *testing.T) {
	base := mactest.Laptop().Settings
	a, p := active(t, "hybrid")

	live := mactest.Laptop()
	live.Settings = profile.Expect(base, a.Applied, mac.Power).Settings
	live.Supply.Source = mac.Battery

	got := profile.Compare(live, base, a, p)
	if len(got) != 1 || got[0].Setting != profile.DisableSleep || got[0].Expected != "off" {
		t.Errorf("Compare on battery with disablesleep on = %+v", got)
	}
}

func TestCompare_Removed(t *testing.T) {
	live := mactest.Laptop()
	a, _ := active(t, "laptop")

	got := profile.Compare(live, live.Settings, a, nil)
	if len(got) != 1 || got[0].Kind != profile.KindRemoved {
		t.Errorf("Compare = %+v, want the profile removed", got)
	}
}

func TestCompare_WithoutActiveProfileIsTheBase(t *testing.T) {
	live := mactest.Laptop()
	base := live.Settings.Clone()
	live.Settings.SSH = true

	got := profile.Compare(live, base, nil, nil)
	if len(got) != 1 || got[0].Kind != profile.KindBase || got[0].Setting != "ssh" {
		t.Errorf("Compare = %+v", got)
	}
}

func TestDifference_String(t *testing.T) {
	for _, tt := range []struct {
		d    profile.Difference
		want string
	}{
		{
			profile.Difference{Kind: profile.KindBase, Setting: "power.sleep", Live: "3", Expected: "1"},
			"power.sleep is 3, differs from the base (1): `sam base save` keeps it",
		},
		{
			profile.Difference{Kind: profile.KindProfile, Setting: "ssh", Live: "off", Expected: "on", Profile: "server"},
			"ssh is off, differs from profile server (on): `sam use server` restores it, or change the config",
		},
		{
			profile.Difference{Kind: profile.KindChanged, Profile: "server"},
			"profile server has changed since it was applied: `sam use server` applies it",
		},
		{
			profile.Difference{Kind: profile.KindRemoved, Profile: "old"},
			"profile old is no longer in the config: `sam use <profile>` switches to another",
		},
	} {
		if got := tt.d.String(); got != tt.want {
			t.Errorf("String = %q\nwant %q", got, tt.want)
		}
	}
}

func TestSteps(t *testing.T) {
	base := mactest.Laptop().Settings

	if steps := profile.Steps(base, base); steps != nil {
		t.Errorf("Steps to the same settings = %q, want none", steps)
	}

	server := profile.Expect(base, settings(t, "", "server"), mac.Power).Settings

	want := [][]string{
		{"pmset", "-c", "sleep", "0", "standby", "0", "disksleep", "0", "powernap", "0", "displaysleep", "5"},
		{"pmset", "-b", "sleep", "0", "standby", "0", "disksleep", "0", "powernap", "0", "displaysleep", "5"},
		{"pmset", "-a", "disablesleep", "1"},
		{"ssh", "on"},
	}
	if got := profile.Steps(base, server); !reflect.DeepEqual(got, want) {
		t.Errorf("Steps to server = %q\nwant %q", got, want)
	}

	// Back to the base: only what differs.
	live := server.Clone()
	live.Power[mac.Battery]["displaysleep"] = 2

	want = [][]string{
		{"pmset", "-c", "sleep", "1", "standby", "1", "disksleep", "10", "powernap", "1", "displaysleep", "10"},
		{"pmset", "-b", "sleep", "1", "standby", "1", "disksleep", "10", "powernap", "1"},
		{"pmset", "-a", "disablesleep", "0"},
		{"ssh", "off"},
	}
	if got := profile.Steps(live, base); !reflect.DeepEqual(got, want) {
		t.Errorf("Steps to the base = %q\nwant %q", got, want)
	}
}

func TestTake(t *testing.T) {
	base := mactest.Laptop().Settings
	live := base.Clone()
	live.Power[mac.Battery]["displaysleep"] = 7
	live.SSH = true
	live.DisableSleep = true

	for _, id := range []string{"battery.displaysleep", profile.SSH, profile.DisableSleep} {
		profile.Take(&base, live, id)
	}

	if !reflect.DeepEqual(base, live) {
		t.Errorf("Take = %+v, want %+v", base, live)
	}
}
