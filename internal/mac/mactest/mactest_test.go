package mactest_test

import (
	"reflect"
	"testing"
	"time"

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

func TestMac_Ports(t *testing.T) {
	m := mactest.New()
	m.Ports = []mac.Adapter{
		{Name: "Wi-Fi", Device: "en0", MAC: "00:00:5e:00:53:01", Active: true},
		{Name: "USB 10/100/1000 LAN", Device: "en7", MAC: "00:00:5e:00:53:07", Active: true},
	}

	got, err := mac.Reader{Runner: &infratest.Runner{Handle: m.Handle}}.ReadCabled(t.Context())
	if err != nil || !reflect.DeepEqual(got, m.Ports[1:]) {
		t.Errorf("ReadCabled = %+v, %v; want %+v", got, err, m.Ports[1:])
	}
}

func TestMac_Idle(t *testing.T) {
	m := mactest.New()
	m.Idle = 5 * time.Minute

	got, err := mac.Reader{Runner: &infratest.Runner{Handle: m.Handle}}.ReadIdle(t.Context())
	if err != nil || got != m.Idle {
		t.Errorf("ReadIdle = %v, %v; want %v", got, err, m.Idle)
	}
}

func TestMac_Screen(t *testing.T) {
	for _, attached := range []bool{true, false} {
		m := mactest.New()
		m.Screen = attached

		got, err := mac.Reader{Runner: &infratest.Runner{Handle: m.Handle}}.ReadExternalScreen(t.Context())
		if err != nil || got != attached {
			t.Errorf("ReadExternalScreen = %v, %v; want %v", got, err, attached)
		}
	}
}

func TestMac_BootSession(t *testing.T) {
	m := mactest.New()

	got, err := mac.Reader{Runner: &infratest.Runner{Handle: m.Handle}}.ReadBootSession(t.Context())
	if err != nil || got != m.BootSession {
		t.Errorf("ReadBootSession = %q, %v; want %q", got, err, m.BootSession)
	}
}

func TestMac_Gateways(t *testing.T) {
	m := mactest.New()
	m.Gateways = []mac.Gateway{{IP: "192.0.2.1", Device: "en0", MAC: "00:00:5e:00:53:01"}}

	gateways, err := mac.Reader{Runner: &infratest.Runner{Handle: m.Handle}}.ReadGateways(t.Context())
	if err != nil || !reflect.DeepEqual(gateways, m.Gateways) {
		t.Errorf("ReadGateways = %+v, %v; want %+v", gateways, err, m.Gateways)
	}
}
