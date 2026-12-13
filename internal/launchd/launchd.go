// Package launchd is the watcher's launchd agent: its plist, and where it goes.
package launchd

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"path/filepath"
	"strings"
)

// Label is the agent's label, and its plist's name.
const Label = "nl.specs.agentic-mode.watch"

// PlistPath is the agent's plist in the user's LaunchAgents.
func PlistPath(home string) string {
	return filepath.Join(home, "Library", "LaunchAgents", Label+".plist")
}

// LogPath is where the agent's output goes.
func LogPath(home string) string {
	return filepath.Join(home, "Library", "Logs", "specs-agentic-mode", "watch.log")
}

// Target is the agent in the user's GUI domain, for launchctl.
func Target(uid int) string { return fmt.Sprintf("gui/%d/%s", uid, Label) }

// Domain is the user's GUI domain, for launchctl bootstrap.
func Domain(uid int) string { return fmt.Sprintf("gui/%d", uid) }

// Plist is the agent: it runs `exe watch` at login and keeps it running.
func Plist(exe, log string) []byte {
	return fmt.Appendf(nil, `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
		<string>watch</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>ProcessType</key>
	<string>Background</string>
	<key>StandardOutPath</key>
	<string>%s</string>
	<key>StandardErrorPath</key>
	<string>%s</string>
</dict>
</plist>
`, Label, escape(exe), escape(log), escape(log))
}

// Executable is the path the agent runs sam by. A Homebrew cask's binary lives
// in a versioned Caskroom directory that an upgrade removes; the link in the
// prefix's bin stays.
func Executable(path string) string {
	prefix, _, ok := strings.Cut(path, "/Caskroom/")
	if !ok {
		return path
	}

	return filepath.Join(prefix, "bin", filepath.Base(path))
}

func escape(s string) string {
	var b bytes.Buffer

	xml.EscapeText(&b, []byte(s)) //nolint:errcheck,gosec // a bytes.Buffer doesn't fail

	return b.String()
}
