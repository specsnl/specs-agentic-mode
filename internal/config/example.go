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

// adapterLine is the line in example.yml that Annotated fills in.
const adapterLine = `      adapter_mac: ""` + "\n"

const minimalHeader = `# The keys left out keep their defaults: ` + "`sam config show`" + ` prints them,
# and ` + "`sam config init --full`" + ` writes them all with what they do.
`

// Annotated returns the annotated config with adapterMAC as server's
// away.adapter_mac, and notes as comments above it.
func Annotated(adapterMAC string, notes []string) []byte {
	return []byte(strings.Replace(example, adapterLine, adapter(adapterMAC, notes), 1))
}

// Minimal returns the smallest config: only server's away.adapter_mac, with
// notes as comments above it.
func Minimal(adapterMAC string, notes []string) []byte {
	return []byte(minimalHeader + "profiles:\n  server:\n    away:\n" + adapter(adapterMAC, notes))
}

func adapter(mac string, notes []string) string {
	var b strings.Builder

	for _, note := range notes {
		fmt.Fprintf(&b, "      # %s\n", note)
	}

	fmt.Fprintf(&b, "      adapter_mac: %q\n", mac)

	return b.String()
}

// Marshal returns the config as YAML, without the keys a profile leaves out.
func (c Config) Marshal() ([]byte, error) {
	var buf bytes.Buffer

	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)

	if err := enc.Encode(c); err != nil {
		return nil, fmt.Errorf("encode the config: %w", err)
	}

	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("encode the config: %w", err)
	}

	return buf.Bytes(), nil
}
