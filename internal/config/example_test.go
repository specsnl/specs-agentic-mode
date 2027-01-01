package config_test

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/config"
)

const adapterMAC = "00:00:5e:00:53:13"

// withAdapter is the defaults with adapterMAC as server's away.adapter_mac.
func withAdapter(mac string) config.Config {
	cfg := config.Default()
	cfg.Profiles["server"].Away.AdapterMAC = mac

	return cfg
}

func TestAnnotated_IsTheDefaults(t *testing.T) {
	if got := parse(t, string(config.Annotated("", nil, ""))); !reflect.DeepEqual(got, config.Default()) {
		t.Errorf("example.yml differs from Default():\n got %+v\nwant %+v", got, config.Default())
	}
}

func TestAnnotated_FillsInTheAdapter(t *testing.T) {
	data := config.Annotated(adapterMAC, []string{"USB LAN (en13)"}, "")

	if !strings.Contains(string(data), "      # USB LAN (en13)\n      adapter_mac: \""+adapterMAC+"\"\n") {
		t.Errorf("the adapter isn't filled in:\n%s", data)
	}

	if got := parse(t, string(data)); !reflect.DeepEqual(got, withAdapter(adapterMAC)) {
		t.Errorf("Annotated = %+v, want the defaults with the adapter", got)
	}
}

// A setting added to the config without a line in example.yml fails here.
func TestAnnotated_HasEveryKey(t *testing.T) {
	example := string(config.Annotated("", nil, ""))

	for _, key := range yamlKeys(reflect.TypeFor[config.Config]()) {
		if !regexp.MustCompile(`(?m)^\s*(#\s*)?` + key + `:`).MatchString(example) {
			t.Errorf("example.yml has no %s", key)
		}
	}
}

func yamlKeys(t reflect.Type) []string {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Map || t.Kind() == reflect.Slice {
		t = t.Elem()
	}

	if t.Kind() != reflect.Struct {
		return nil
	}

	var keys []string

	for field := range t.Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("yaml"), ",")
		if name == "" || name == "-" {
			continue
		}

		keys = append(keys, name)
		keys = append(keys, yamlKeys(field.Type)...)
	}

	return keys
}

func TestMinimal(t *testing.T) {
	data := config.Minimal(adapterMAC, []string{"a note"}, "")

	if !strings.Contains(string(data), "      # a note\n") {
		t.Errorf("the note is missing:\n%s", data)
	}

	if got := parse(t, string(data)); !reflect.DeepEqual(got, withAdapter(adapterMAC)) {
		t.Errorf("Minimal = %+v, want the defaults with the adapter", got)
	}

	if got := parse(t, string(config.Minimal("", nil, ""))); !reflect.DeepEqual(got, config.Default()) {
		t.Errorf("Minimal without an adapter = %+v, want the defaults", got)
	}
}

// What config show prints reads back as the same config.
func TestConfig_Marshal(t *testing.T) {
	cfg := withAdapter(adapterMAC)

	data, err := cfg.Marshal(config.BaseNotes{})
	if err != nil {
		t.Fatal(err)
	}

	if got := parse(t, string(data)); !reflect.DeepEqual(got, cfg) {
		t.Errorf("Marshal doesn't round-trip:\n%s", data)
	}

	if !strings.Contains(string(data), "  laptop:\n    description: The power settings this Mac had before sam\n    idle_sleep: base\n    lid_closed: base\n") {
		t.Errorf("laptop isn't only what it sets:\n%s", data)
	}
}

func TestConfig_Marshal_BaseNotes(t *testing.T) {
	cfg := withAdapter(adapterMAC)

	data, err := cfg.Marshal(config.BaseNotes{IdleSleep: "sleeps after 1 minute", LidClosed: "sleeps"})
	if err != nil {
		t.Fatal(err)
	}

	if got := parse(t, string(data)); !reflect.DeepEqual(got, cfg) {
		t.Errorf("Marshal with notes doesn't round-trip:\n%s", data)
	}

	if !strings.Contains(string(data), "    idle_sleep: base # sleeps after 1 minute\n    lid_closed: base # sleeps\n") {
		t.Errorf("laptop has no notes:\n%s", data)
	}

	if got := strings.Count(string(data), "#"); got != 2 {
		t.Errorf("%d notes, want only laptop's 2:\n%s", got, data)
	}
}

// The docs show example.yml as it is.
func TestAnnotated_InTheDocs(t *testing.T) {
	docs, err := os.ReadFile("../../docs/content/docs/configuration.md")
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(docs), "```yaml\n"+string(config.Annotated("", nil, ""))+"```\n") {
		t.Error("docs/content/docs/configuration.md doesn't show internal/config/example.yml as it is")
	}
}

// The router of the network the Mac is on goes into a commented-out network,
// and changes nothing else.
func TestExample_Gateway(t *testing.T) {
	const gateway = "00:00:5e:00:53:42"

	for name, data := range map[string][]byte{
		"Annotated": config.Annotated("", nil, gateway),
		"Minimal":   config.Minimal("", nil, gateway),
	} {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(string(data), "#     - gateway_mac: \""+gateway+"\"") && !strings.Contains(string(data), "#     gateway_mac: \""+gateway+"\"") {
				t.Errorf("no commented-out network with the router:\n%s", data)
			}

			if got := parse(t, string(data)); !reflect.DeepEqual(got, config.Default()) {
				t.Errorf("%s with a router = %+v, want the defaults", name, got)
			}
		})
	}
}
