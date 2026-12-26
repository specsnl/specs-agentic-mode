package state_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/specsnl/specs-agentic-mode/internal/config"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/state"
)

func TestOpen(t *testing.T) {
	s, err := state.Open(func(key string) string {
		return map[string]string{"HOME": "/Users/me"}[key]
	})
	if err != nil || s.Dir != "/Users/me/.local/state/specs-agentic-mode" {
		t.Errorf("Open = %+v, %v", s, err)
	}
}

func TestBase(t *testing.T) {
	s := state.Store{Dir: filepath.Join(t.TempDir(), "state")}

	if _, err := s.LoadBase(); !errors.Is(err, state.ErrNotInstalled) {
		t.Errorf("LoadBase before install = %v, want ErrNotInstalled", err)
	}

	want := state.Base{
		Settings: mac.Settings{Power: map[mac.Source]mac.Values{mac.Power: {"sleep": 1}}, SSH: true},
		SavedAt:  time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}
	if err := s.SaveBase(want); err != nil {
		t.Fatalf("SaveBase: %v", err)
	}

	got, err := s.LoadBase()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("LoadBase = %+v, %v; want %+v", got, err, want)
	}

	info, err := os.Stat(s.Dir)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("the state directory is %v, %v; want 0700", info.Mode(), err)
	}
}

func TestPowerCut(t *testing.T) {
	s := state.Store{Dir: filepath.Join(t.TempDir(), "state")}

	if c, err := s.LoadPowerCut(); c != nil || err != nil {
		t.Errorf("LoadPowerCut without one = %+v, %v", c, err)
	}

	if err := s.SavePowerCut(nil); err != nil {
		t.Errorf("SavePowerCut(nil) without one = %v", err)
	}

	want := &state.PowerCut{
		Profile: "server", Since: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Slept: true, BootSession: "first",
	}
	if err := s.SavePowerCut(want); err != nil {
		t.Fatalf("SavePowerCut: %v", err)
	}

	if got, err := s.LoadPowerCut(); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("LoadPowerCut = %+v, %v; want %+v", got, err, want)
	}

	if err := s.SavePowerCut(nil); err != nil {
		t.Fatalf("SavePowerCut(nil): %v", err)
	}

	if _, err := os.Stat(s.Path(state.PowerCutFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the power cut is still there: %v", err)
	}

	if err := os.WriteFile(s.Path(state.PowerCutFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}

	if c, err := s.LoadPowerCut(); err == nil {
		t.Errorf("LoadPowerCut of a broken file = %+v, want an error", c)
	}
}

func TestActive(t *testing.T) {
	s := state.Store{Dir: t.TempDir()}

	if _, ok, err := s.LoadActive(); ok || err != nil {
		t.Errorf("LoadActive before use = %v, %v", ok, err)
	}

	p := config.Default().Profiles["server"]
	want := state.Active{Profile: "server", Hash: p.Hash(), Applied: p.Settings(), Since: time.Unix(0, 0).UTC()}

	if err := s.SaveActive(want); err != nil {
		t.Fatalf("SaveActive: %v", err)
	}

	got, ok, err := s.LoadActive()
	if !ok || err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("LoadActive = %+v, %v, %v; want %+v", got, ok, err, want)
	}

	if got.Applied.Hash() != want.Hash {
		t.Error("the applied settings don't hash the same after a round trip")
	}
}

func TestDropSwitchBack(t *testing.T) {
	s := state.Store{Dir: t.TempDir()}
	back := state.SwitchBack{To: "server", Reason: state.ReasonAway}

	if err := s.DropSwitchBack(back); err != nil {
		t.Errorf("DropSwitchBack before use = %v", err)
	}

	p := config.Default().Profiles["laptop"]
	saved := state.Active{
		Profile: "laptop", Hash: p.Hash(), Applied: p.Settings(), Since: time.Unix(0, 0).UTC(), SwitchBack: &back,
	}

	if err := s.SaveActive(saved); err != nil {
		t.Fatal(err)
	}

	if err := s.DropSwitchBack(state.SwitchBack{To: "server", Reason: state.ReasonLowBattery}); err != nil {
		t.Fatal(err)
	}

	if got, _, err := s.LoadActive(); err != nil || !reflect.DeepEqual(got, saved) {
		t.Errorf("after dropping another one, active = %+v, %v; want it unchanged", got, err)
	}

	if err := s.DropSwitchBack(back); err != nil {
		t.Fatal(err)
	}

	saved.SwitchBack = nil

	if got, _, err := s.LoadActive(); err != nil || !reflect.DeepEqual(got, saved) {
		t.Errorf("active = %+v, %v; want only the switch back gone: %+v", got, err, saved)
	}
}

func TestCorrupt(t *testing.T) {
	s := state.Store{Dir: t.TempDir()}
	if err := os.WriteFile(s.Path(state.BaseFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := s.LoadBase(); err == nil || errors.Is(err, state.ErrNotInstalled) {
		t.Errorf("LoadBase of a corrupt file = %v, want a read error", err)
	}
}

func TestRemove(t *testing.T) {
	s := state.Store{Dir: filepath.Join(t.TempDir(), "state")}
	if err := s.SaveBase(state.Base{}); err != nil {
		t.Fatal(err)
	}

	if err := s.Remove(); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(s.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the state directory is still there: %v", err)
	}
}
