package mactest_test

import (
	"reflect"
	"testing"

	"github.com/specsnl/specs-agentic-mode/internal/infra/infratest"
	"github.com/specsnl/specs-agentic-mode/internal/mac"
	"github.com/specsnl/specs-agentic-mode/internal/mac/mactest"
)

// What the fake prints, the real parsers read back.
func TestMac_RoundTrip(t *testing.T) {
	m := mactest.New()
	m.Set(func(st *mac.State) {
		st.Settings.SSH = true
		st.Settings.DisableSleep = true
		st.Supply.Source = mac.Battery
		st.Lid.Closed = true
	})

	got, err := mac.Reader{Runner: &infratest.Runner{Handle: m.Handle}}.Read(t.Context())
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	if want := m.State(); !reflect.DeepEqual(got, want) {
		t.Errorf("Read = %+v, want %+v", got, want)
	}
}

func TestMac_Desktop(t *testing.T) {
	m := mactest.New()
	m.Set(func(st *mac.State) {
		delete(st.Settings.Power, mac.Battery)
		st.Supply.BatteryPercent = nil
		st.Lid = mac.Lid{}
	})

	got, err := mac.Reader{Runner: &infratest.Runner{Handle: m.Handle}}.Read(t.Context())
	if err != nil || !reflect.DeepEqual(got, m.State()) {
		t.Errorf("Read = %+v, %v; want %+v", got, err, m.State())
	}
}
