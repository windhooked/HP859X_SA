package device

import (
	"math"
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/bus"
)

func TestMonitorLine(t *testing.T) {
	m := NewHP8593AMMIO()
	m.Sweep.Points = 401
	for _, c := range []struct {
		name        string
		seconds     float64
		ramp, sweep uint32 // 0xFFF70A, 0xFFF716
		span        uint32
		first, last float64
	}{
		// DAC settings that the firmware uses for these sweep times.
		{"ramp, 60 ms", 0.06, 0x361, 0xA2C0, 0, 0, 1},
		{"ramp, 300 ms", 0.3, 0xD70, 0xA280, 0, 0, 1},
		{"ramp, 6 s", 6, 0xD7E, 0xA080, 0, 0, 1},
		{"ramp at half speed", 0.06, 0x1B0, 0xA2C0, 0, 0, 0.5},
		{"main coil span", 0.06, 0x361, 0x9ACC, 0x800, 0.75, 0.25},
		{"main coil span in an FM coil sweep", 0.06, 0x361, 0x9AC3, 0x800, 0.5, 0.5},
		{"FM coil span", 0.06, 0x361, 0x92C3, 0x800, 0.75, 0.25},
	} {
		m.Sweep.SweepTime = func() float64 { return c.seconds }
		m.Write(regRamp, bus.Word, c.ramp)
		m.Write(regSweep, bus.Word, c.sweep)
		m.Write(regSpan, bus.Word, c.span)
		if got := m.monitorHeight(0); math.Abs(got-c.first) > 0.002 {
			t.Errorf("%s: starts at %.3f, want %.3f", c.name, got, c.first)
		}
		if got := m.monitorHeight(400); math.Abs(got-c.last) > 0.002 {
			t.Errorf("%s: ends at %.3f, want %.3f", c.name, got, c.last)
		}
	}
}
