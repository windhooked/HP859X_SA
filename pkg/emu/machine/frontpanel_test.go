package machine_test

import (
	"math"
	"strconv"
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/bus"
	"github.com/windhooked/HP859X_SA/pkg/emu/device"
	"github.com/windhooked/HP859X_SA/pkg/emu/machine"
)

// TestForceOperatingTickRunsAndExits verifies the basic ForceOperatingTick
// contract: PC starts at OperatingTickEntry, the function executes, and
// control eventually leaves the entry block (we don't pin where; the
// function uses the stack-rts dispatch trick to jump to whatever handler
// is in bf0a, so "PC moved" is the right invariant).
func TestForceOperatingTickRunsAndExits(t *testing.T) {
	m := newMachine(t)
	m.CPU.Reset()
	m.BootToOperating(30_000_000)

	endPC := m.ForceOperatingTick(500_000)
	if endPC == machine.OperatingTickEntry {
		t.Errorf("ForceOperatingTick: PC still at entry %#06x after 500K cycles — function did not execute",
			endPC)
	}
}

// TestFrontPanel operates the instrument with its keys and knob, and reads the
// result over HP-IB.
func TestFrontPanel(t *testing.T) {
	b := newBench(t, nil)
	press := func(keys ...device.PanelKey) {
		b.HPIBLocal(50_000_000)
		for _, k := range keys {
			b.PressKey(k)
			b.RunHPIB(20_000_000, nil)
		}
	}
	number := func(query string, want float64) float64 {
		t.Helper()
		got, err := strconv.ParseFloat(b.query(query), 64)
		if err != nil || (!math.IsNaN(want) && math.Abs(got-want) > 1e-6*math.Abs(want)) {
			t.Errorf("%s gives %g (%v), want %g", query, got, err, want)
		}
		return got
	}

	if held := b.Bus.Read(0xFFBB5E, bus.Word); held != 0 {
		t.Errorf("the firmware sees a key held down after the boot (%#04x)", held)
	}

	b.send("CF 300MZ;SP 10MZ;")
	press(device.KeyFrequency, device.Key1, device.Key2, device.Key5, device.KeyPoint, device.Key5, device.KeyMHz)
	number("CF?;", 125.5e6)
	press(device.KeySpan, device.Key4, device.Key0, device.Key0, device.KeyKHz)
	number("SP?;", 400e3)
	press(device.KeyAmplitude, device.KeyBackspace, device.Key3, device.Key0, device.KeyGHz)
	number("RL?;", -30)
	press(device.KeyFrequency, device.KeySoft2, device.Key7, device.Key0, device.KeyMHz) // START FREQ
	number("FA?;", 70e6)

	b.send("CF 300MZ;SP 10MZ;")
	press(device.KeyFrequency)
	b.TurnKnob(10)
	b.RunHPIB(20_000_000, nil)
	up := number("CF?;", math.NaN())
	press(device.KeyFrequency)
	b.TurnKnob(-20)
	b.RunHPIB(20_000_000, nil)
	down := number("CF?;", math.NaN())
	if up <= 300e6 || down >= 300e6 {
		t.Errorf("knob: center %g Hz after 10 steps up, %g Hz after 20 down from there", up, down)
	}
	press(device.KeyFrequency, device.KeyStepUp)
	if got := number("CF?;", math.NaN()); got <= down {
		t.Errorf("step up: center %g Hz, was %g Hz", got, down)
	}
}
