package config

import (
	"bytes"
	_ "embed"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed example.yml
var example string

// adapterLine and gatewayLine are the lines in example.yml that Annotated
// fills in.
const (
	adapterLine = `      adapter_mac: ""` + "\n"
	gatewayLine = `    #     gateway_mac: "00:00:5e:00:53:01"` + "\n"
)

const minimalHeader = `# The keys left out keep their defaults: ` + "`sam config show`" + ` prints them,
# and ` + "`sam config init --full`" + ` writes them all with what they do.
`

// Annotated returns the annotated config with adapterMAC as server's
// away.adapter_mac, and notes as comments above it. A gatewayMAC, the router
// of the network the Mac is on, goes into laptop's commented-out network.
func Annotated(adapterMAC string, notes []string, gatewayMAC string) []byte {
	out := strings.Replace(example, adapterLine, adapter(adapterMAC, notes), 1)

	if gatewayMAC != "" {
		out = strings.Replace(out, gatewayLine,
			fmt.Sprintf("    #     gateway_mac: %q # the network the Mac is on now\n", gatewayMAC), 1)
	}

	return []byte(out)
}

// Minimal returns the smallest config: only server's away.adapter_mac, with
// notes as comments above it. A gatewayMAC, the router of the network the Mac
// is on, adds a commented-out network for laptop.
func Minimal(adapterMAC string, notes []string, gatewayMAC string) []byte {
	out := minimalHeader + "profiles:\n  server:\n    away:\n" + adapter(adapterMAC, notes)

	if gatewayMAC != "" {
		out += fmt.Sprintf(`  # The network the Mac is on now: uncomment to switch from laptop to hybrid
  # whenever the Mac joins it.
  # laptop:
  #   network:
  #     - gateway_mac: %q
  #       switch_to: hybrid
`, gatewayMAC)
	}

	return []byte(out)
}

func adapter(mac string, notes []string) string {
	var b strings.Builder

	for _, note := range notes {
		fmt.Fprintf(&b, "      # %s\n", note)
	}

	fmt.Fprintf(&b, "      adapter_mac: %q\n", mac)

	return b.String()
}

// BaseNotes says what base means on this Mac, per setting; empty is unknown.
type BaseNotes struct {
	IdleSleep string
	LidClosed string
}

// Marshal returns the config as YAML, without the keys a profile leaves out.
// The notes go behind the settings that are base, as comments, so the output
// still is a valid config.
func (c Config) Marshal(notes BaseNotes) ([]byte, error) {
	var doc yaml.Node
	if err := doc.Encode(c); err != nil {
		return nil, fmt.Errorf("encode the config: %w", err)
	}

	if profiles := mapValue(&doc, "profiles"); profiles != nil {
		for i := 1; i < len(profiles.Content); i += 2 {
			noteBase(mapValue(profiles.Content[i], "idle_sleep"), string(IdleSleepBase), notes.IdleSleep)
			noteBase(mapValue(profiles.Content[i], "lid_closed"), string(LidClosedBase), notes.LidClosed)
		}
	}

	var buf bytes.Buffer

	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)

	if err := enc.Encode(&doc); err != nil {
		return nil, fmt.Errorf("encode the config: %w", err)
	}

	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("encode the config: %w", err)
	}

	return buf.Bytes(), nil
}

// mapValue returns the value of key in a mapping; nil without one.
func mapValue(mapping *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}

	return nil
}

func noteBase(value *yaml.Node, base, note string) {
	if value != nil && value.Value == base && note != "" {
		value.LineComment = "# " + note
	}
}
