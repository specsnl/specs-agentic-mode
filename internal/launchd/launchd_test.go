package launchd_test

import (
	"encoding/xml"
	"strings"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/launchd"
)

func TestPlist(t *testing.T) {
	plist := string(launchd.Plist("/opt/homebrew/bin/specs-agentic-mode", "/Users/me/Library/Logs/a & b.log"))

	for _, want := range []string{
		"<string>nl.specs.agentic-mode.watch</string>",
		"<string>/opt/homebrew/bin/specs-agentic-mode</string>\n\t\t<string>watch</string>",
		"<key>KeepAlive</key>\n\t<true/>",
		"a &amp; b.log",
	} {
		if !strings.Contains(plist, want) {
			t.Errorf("Plist lacks %q:\n%s", want, plist)
		}
	}

	if err := xml.Unmarshal([]byte(plist), new(struct{})); err != nil {
		t.Errorf("Plist is not XML: %v", err)
	}
}

func TestExecutable(t *testing.T) {
	for path, want := range map[string]string{
		"/opt/homebrew/Caskroom/specs-agentic-mode/0.1.0/specs-agentic-mode": "/opt/homebrew/bin/specs-agentic-mode",
		"/usr/local/Caskroom/specs-agentic-mode/0.1.0/specs-agentic-mode":    "/usr/local/bin/specs-agentic-mode",
		"/Users/me/go/bin/specs-agentic-mode":                                "/Users/me/go/bin/specs-agentic-mode",
	} {
		if got := launchd.Executable(path); got != want {
			t.Errorf("Executable(%s) = %s, want %s", path, got, want)
		}
	}
}

func TestPaths(t *testing.T) {
	if got := launchd.PlistPath("/Users/me"); got != "/Users/me/Library/LaunchAgents/nl.specs.agentic-mode.watch.plist" {
		t.Errorf("PlistPath = %s", got)
	}

	if launchd.Target(501) != "gui/501/nl.specs.agentic-mode.watch" || launchd.Domain(501) != "gui/501" {
		t.Error("the launchctl targets are wrong")
	}
}
