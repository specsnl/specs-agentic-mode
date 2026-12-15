package claude

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/specsnl/specs-agentic-mode/internal/state"
)

// enabledPlugins is the settings key sam edits.
const enabledPlugins = "enabledPlugins"

// ErrSettings is a settings file sam can't edit safely.
var ErrSettings = errors.New("the Claude Code settings aren't valid JSON")

// ReadSettings returns the enabledPlugins entries in the settings file at
// path that are on or off; none when there is no file.
func ReadSettings(path string) (Plugins, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Plugins{}, nil
	}

	if err != nil {
		return nil, fmt.Errorf("read the Claude Code settings: %w", err)
	}

	doc, err := parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	live := Plugins{}

	for _, e := range doc.entries {
		var v bool
		if json.Unmarshal(e.value, &v) == nil {
			live[e.id] = v
		}
	}

	return live, nil
}

// Apply makes the changes to the settings file at path, in place: the rest of
// the file, its order and indentation, stays as it is. A symlink is followed,
// so a file a dotfiles tool links stays linked, and the file keeps its mode.
func Apply(path string, changes Changes) error {
	if len(changes) == 0 {
		return nil
	}

	target, err := filepath.EvalSymlinks(path)
	if errors.Is(err, fs.ErrNotExist) {
		target = path
	} else if err != nil {
		return fmt.Errorf("write the Claude Code settings: %w", err)
	}

	mode := fs.FileMode(0o600)

	data, err := os.ReadFile(target)

	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return fmt.Errorf("read the Claude Code settings: %w", err)
	default:
		if info, err := os.Stat(target); err == nil {
			mode = info.Mode().Perm()
		}
	}

	edited, err := edit(data, changes)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}

	return state.WriteFileMode(target, edited, mode)
}

type pluginEntry struct {
	id    string
	value json.RawMessage
}

// document is a settings file, with where enabledPlugins sits in it.
type document struct {
	data []byte

	// indent is one level of the file's indentation.
	indent string

	// open is the offset just after the top-level {, and lastEnd the end of
	// the last top-level value; 0 without one.
	open, lastEnd int

	// start and end are enabledPlugins' value; both 0 without one.
	start, end int

	entries []pluginEntry
}

// parse reads the top level of a settings file, and enabledPlugins in full.
func parse(data []byte) (*document, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		data = []byte("{}\n")
	}

	doc := &document{data: data, indent: "  "}
	dec := json.NewDecoder(bytes.NewReader(data))

	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("%w: not an object", ErrSettings)
	}

	doc.open = int(dec.InputOffset())

	for first := true; dec.More(); first = false {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrSettings, err)
		}

		key, _ := tok.(string)
		keyEnd := int(dec.InputOffset())

		if first {
			doc.indent = lineIndent(data, keyEnd)
			if doc.indent == "" {
				doc.indent = "  "
			}
		}

		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrSettings, err)
		}

		doc.lastEnd = int(dec.InputOffset())

		if key == enabledPlugins {
			doc.end = doc.lastEnd
			doc.start = doc.end - len(raw)

			if doc.entries, err = parseEntries(raw); err != nil {
				return nil, err
			}
		}
	}

	if _, err := dec.Token(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSettings, err)
	}

	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: something after the object", ErrSettings)
	}

	return doc, nil
}

// parseEntries reads enabledPlugins, in the file's order.
func parseEntries(raw json.RawMessage) ([]pluginEntry, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))

	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("%w: %s isn't an object", ErrSettings, enabledPlugins)
	}

	var entries []pluginEntry

	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrSettings, err)
		}

		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrSettings, err)
		}

		id, _ := tok.(string)
		entries = append(entries, pluginEntry{id: id, value: value})
	}

	return entries, nil
}

// lineIndent is the whitespace that starts the line holding offset.
func lineIndent(data []byte, offset int) string {
	start := bytes.LastIndexByte(data[:offset], '\n') + 1

	end := start
	for end < len(data) && (data[end] == ' ' || data[end] == '\t') {
		end++
	}

	return string(data[start:end])
}

// edit returns the settings file data with the changes to enabledPlugins:
// changed entries keep their place, new ones go at the end, and nothing else
// in the file moves.
func edit(data []byte, changes Changes) ([]byte, error) {
	doc, err := parse(data)
	if err != nil {
		return nil, err
	}

	var entries []pluginEntry

	for _, e := range doc.entries {
		v, change := changes[e.id]

		switch {
		case !change:
			entries = append(entries, e)
		case v != nil:
			entries = append(entries, pluginEntry{id: e.id, value: literal(*v)})
		}
	}

	have := map[string]bool{}
	for _, e := range doc.entries {
		have[e.id] = true
	}

	for _, id := range slices.Sorted(maps.Keys(changes)) {
		if v := changes[id]; v != nil && !have[id] {
			entries = append(entries, pluginEntry{id: id, value: literal(*v)})
		}
	}

	object := render(entries, doc.indent)

	var out []byte

	switch {
	case doc.end > 0:
		out = slices.Concat(doc.data[:doc.start], object, doc.data[doc.end:])
	case len(entries) == 0:
		return doc.data, nil
	case doc.lastEnd > 0:
		member := fmt.Appendf(nil, ",\n%s%q: %s", doc.indent, enabledPlugins, object)
		out = slices.Concat(doc.data[:doc.lastEnd], member, doc.data[doc.lastEnd:])
	default:
		member := fmt.Appendf(nil, "\n%s%q: %s\n", doc.indent, enabledPlugins, object)
		rest := bytes.TrimLeft(doc.data[doc.open:], " \t\r\n")
		out = slices.Concat(doc.data[:doc.open], member, rest)
	}

	if !bytes.HasSuffix(out, []byte("\n")) {
		out = append(out, '\n')
	}

	return out, nil
}

func literal(b bool) json.RawMessage {
	if b {
		return json.RawMessage("true")
	}

	return json.RawMessage("false")
}

// render writes enabledPlugins as a top-level value: its entries one level
// deeper than the key, its } at the key's level.
func render(entries []pluginEntry, indent string) []byte {
	if len(entries) == 0 {
		return []byte("{}")
	}

	var b bytes.Buffer

	b.WriteString("{\n")

	for i, e := range entries {
		id, _ := json.Marshal(e.id)
		fmt.Fprintf(&b, "%s%s%s: %s", indent, indent, id, e.value)

		if i < len(entries)-1 {
			b.WriteByte(',')
		}

		b.WriteByte('\n')
	}

	b.WriteString(indent + "}")

	return b.Bytes()
}
