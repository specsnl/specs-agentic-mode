package cmd

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/config"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

var (
	wifi   = mac.Adapter{Name: "Wi-Fi", Device: "en0", MAC: "00:00:5e:00:53:01", Active: true}
	usbLAN = mac.Adapter{Name: "USB 10/100/1G/2.5G LAN", Device: "en7", MAC: "00:00:5e:00:53:07"}
	tenG   = mac.Adapter{Name: "USB 10/100/1G/2.5G/5G/10G LAN", Device: "en13", MAC: "00:00:5e:00:53:13", Active: true}
)

func (h *harness) configFile() string {
	return filepath.Join(h.home, ".config", config.AppName, config.FileNames[0])
}

func (h *harness) readConfig() string {
	h.t.Helper()

	data, err := os.ReadFile(h.configFile())
	if err != nil {
		h.t.Fatal(err)
	}

	return string(data)
}

func TestConfigInit(t *testing.T) {
	h := newHarness(t)
	h.mac.Ports = []mac.Adapter{wifi, usbLAN, tenG}
	h.mac.Gateways = []mac.Gateway{{IP: "192.0.2.1", Device: "en13", MAC: "00:00:5e:00:53:01"}}

	stdout, stderr, err := h.run("config", "init")
	if err != nil {
		t.Fatal(err)
	}

	if stdout != "" {
		t.Errorf("stdout = %q, want nothing", stdout)
	}

	want := "Wrote " + h.configFile() + ".\nserver's away.adapter_mac is 00:00:5e:00:53:13: USB 10/100/1G/2.5G/5G/10G LAN (en13).\n" +
		"The network the Mac is on has router 00:00:5e:00:53:01; the config shows how to switch on it.\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}

	assertGolden(t, "config-init", h.readConfig())

	for _, c := range h.runner.Calls() {
		if !slices.Contains([]string{mac.Networksetup, mac.Ifconfig, mac.Scutil}, c.Command.Name) {
			t.Errorf("config init ran %s", c.Command)
		}
	}
}

func TestConfigInit_NoAdapterConnected(t *testing.T) {
	h := newHarness(t)
	h.mac.Ports = []mac.Adapter{wifi, usbLAN}

	_, stderr, err := h.run("config", "init")
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(stderr, "adapter_mac is empty") {
		t.Errorf("stderr = %q", stderr)
	}

	assertGolden(t, "config-init-no-adapter", h.readConfig())
}

func TestConfigInit_SeveralAdapters(t *testing.T) {
	h := newHarness(t)

	second := usbLAN
	second.Active = true
	h.mac.Ports = []mac.Adapter{second, tenG}

	if _, _, err := h.run("config", "init"); err != nil {
		t.Fatal(err)
	}

	got := h.readConfig()
	if !strings.Contains(got, "More than one cabled network adapter") || !strings.Contains(got, `adapter_mac: ""`) {
		t.Errorf("config =\n%s", got)
	}
}

func TestConfigInit_NoAdapters(t *testing.T) {
	h := newHarness(t)

	if _, _, err := h.run("config", "init"); err != nil {
		t.Fatal(err)
	}

	if got := h.readConfig(); !strings.Contains(got, "No cabled network adapter found") {
		t.Errorf("config =\n%s", got)
	}
}

func TestConfigInit_Full(t *testing.T) {
	h := newHarness(t)
	h.mac.Ports = []mac.Adapter{tenG}

	if _, _, err := h.run("config", "init", "--full"); err != nil {
		t.Fatal(err)
	}

	got := h.readConfig()
	if want := string(config.Annotated(tenG.MAC, []string{"USB 10/100/1G/2.5G/5G/10G LAN (en13)"}, "")); got != want {
		t.Errorf("config =\n%s\nwant\n%s", got, want)
	}
}

func TestConfigInit_Exists(t *testing.T) {
	h := newHarness(t)
	h.mac.Ports = []mac.Adapter{tenG}
	h.writeConfig("fallback_profile: hybrid\n")

	if _, _, err := h.run("config", "init"); !errors.Is(err, config.ErrExists) || !strings.Contains(err.Error(), "--force") {
		t.Errorf("init over a config = %v, want ErrExists", err)
	}

	if got := h.readConfig(); got != "fallback_profile: hybrid\n" {
		t.Errorf("the config changed to:\n%s", got)
	}

	if _, _, err := h.run("config", "init", "--force"); err != nil {
		t.Fatal(err)
	}

	if got := h.readConfig(); !strings.Contains(got, tenG.MAC) {
		t.Errorf("--force didn't overwrite:\n%s", got)
	}
}

// --force overwrites the file there is, a .yaml too, rather than adding a
// second one next to it.
func TestConfigInit_ForceKeepsTheName(t *testing.T) {
	h := newHarness(t)

	dir := filepath.Join(h.home, ".config", config.AppName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	yaml := filepath.Join(dir, config.FileNames[1])
	if err := os.WriteFile(yaml, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, _, err := h.run("config", "init", "--force"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(h.configFile()); !os.IsNotExist(err) {
		t.Errorf("init wrote %s next to %s", h.configFile(), yaml)
	}
}

func TestConfigInit_Stdout(t *testing.T) {
	notes := []string{"USB 10/100/1G/2.5G/5G/10G LAN (en13)"}

	tests := map[string]struct {
		args []string
		want []byte
	}{
		"minimal": {[]string{"config", "init", "--stdout"}, config.Minimal(tenG.MAC, notes, "")},
		"full":    {[]string{"config", "init", "--stdout", "--full"}, config.Annotated(tenG.MAC, notes, "")},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.mac.Ports = []mac.Adapter{tenG}

			stdout, stderr, err := h.run(tt.args...)
			if err != nil {
				t.Fatal(err)
			}

			if stdout != string(tt.want) {
				t.Errorf("stdout =\n%s\nwant\n%s", stdout, tt.want)
			}

			if want := "server's away.adapter_mac is 00:00:5e:00:53:13: USB 10/100/1G/2.5G/5G/10G LAN (en13).\n"; stderr != want {
				t.Errorf("stderr = %q, want %q", stderr, want)
			}

			if _, err := os.Stat(filepath.Dir(h.configFile())); !os.IsNotExist(err) {
				t.Errorf("--stdout created the config directory: %v", err)
			}
		})
	}
}

func TestConfigInit_StdoutExists(t *testing.T) {
	h := newHarness(t)
	h.mac.Ports = []mac.Adapter{tenG}
	h.writeConfig("fallback_profile: hybrid\n")

	stdout, _, err := h.run("config", "init", "--stdout")
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(stdout, tenG.MAC) {
		t.Errorf("stdout =\n%s", stdout)
	}

	if got := h.readConfig(); got != "fallback_profile: hybrid\n" {
		t.Errorf("the config changed to:\n%s", got)
	}
}

func TestConfigInit_StdoutWithForce(t *testing.T) {
	h := newHarness(t)

	if _, _, err := h.run("config", "init", "--stdout", "--force"); err == nil {
		t.Error("config init --stdout --force succeeded, want an error")
	}
}

func TestConfigInit_XDGConfigHome(t *testing.T) {
	h := newHarness(t)
	h.env["XDG_CONFIG_HOME"] = filepath.Join(h.home, "xdg")

	if _, _, err := h.run("config", "init"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(h.home, "xdg", config.AppName, config.FileNames[0])); err != nil {
		t.Error(err)
	}
}

func TestConfigShow(t *testing.T) {
	h := newHarness(t)
	h.writeConfig("profiles:\n  server:\n    away:\n      adapter_mac: \"00:00:5E:00:53:13\"\n  travel:\n    ssh: false\n")

	stdout, stderr, err := h.run("config", "show")
	if err != nil {
		t.Fatal(err)
	}

	if want := "From " + h.configFile() + ", merged with the defaults.\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}

	assertGolden(t, "config-show", stdout)

	if h.runner.Calls() != nil {
		t.Errorf("config show ran %+v", h.runner.Calls())
	}
}

func TestConfigShow_Base(t *testing.T) {
	values := func(sleep int) mac.Values { return mac.Values{"sleep": sleep} }

	tests := map[string]struct {
		base mac.Settings
		want string
	}{
		"the same on both": {
			mac.Settings{Power: map[mac.Source]mac.Values{mac.Power: values(1), mac.Battery: values(1)}},
			"idle_sleep: base # sleeps after 1 minute\n    lid_closed: base # sleeps\n",
		},
		"different": {
			mac.Settings{Power: map[mac.Source]mac.Values{mac.Power: values(0), mac.Battery: values(15)}},
			"idle_sleep: base # never sleeps on power, sleeps after 15 minutes on battery\n    lid_closed: base # sleeps\n",
		},
		"without a battery, awake when closed": {
			mac.Settings{Power: map[mac.Source]mac.Values{mac.Power: values(10)}, DisableSleep: true},
			"idle_sleep: base # sleeps after 10 minutes\n    lid_closed: base # stays awake\n",
		},
		"without the setting": {
			mac.Settings{},
			"idle_sleep: base\n    lid_closed: base # sleeps\n",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.installed("laptop")

			if err := h.store().SaveBase(state.Base{Settings: tt.base, SavedAt: h.now}); err != nil {
				t.Fatal(err)
			}

			stdout, _, err := h.run("config", "show")
			if err != nil {
				t.Fatal(err)
			}

			if !strings.Contains(stdout, tt.want) {
				t.Errorf("config show =\n%s\nwant\n%s", stdout, tt.want)
			}
		})
	}
}

func TestConfigShow_JSON(t *testing.T) {
	h := newHarness(t)

	stdout, stderr, err := h.run("config", "show", "--json")
	if err != nil {
		t.Fatal(err)
	}

	if stderr != "No config file: the defaults.\n" {
		t.Errorf("stderr = %q", stderr)
	}

	var got config.Config
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("%v\n%s", err, stdout)
	}

	if got.FallbackProfile != "laptop" || got.Profiles["server"].PowerCut.MaxMinutes != 240 {
		t.Errorf("config show --json = %+v", got)
	}
}

func TestConfigShow_Invalid(t *testing.T) {
	h := newHarness(t)
	h.writeConfig("profiles:\n  server:\n    idel_sleep: never\n")

	if _, _, err := h.run("config", "show"); !errors.Is(err, config.ErrInvalid) || !strings.Contains(err.Error(), "line 3") {
		t.Errorf("config show = %v, want ErrInvalid with the line", err)
	}
}

func TestConfigPath(t *testing.T) {
	h := newHarness(t)

	stdout, stderr, err := h.run("config", "path")
	if err != nil || stdout != h.configFile()+"\n" || !strings.Contains(stderr, "doesn't exist yet") {
		t.Errorf("config path = %q, %q, %v", stdout, stderr, err)
	}

	h.writeConfig("{}\n")

	stdout, stderr, err = h.run("config", "path")
	if err != nil || stdout != h.configFile()+"\n" || stderr != "" {
		t.Errorf("config path = %q, %q, %v", stdout, stderr, err)
	}
}
