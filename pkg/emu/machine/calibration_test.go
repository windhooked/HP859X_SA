package machine_test

import (
	"math"
	"strconv"
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/analog"
	"github.com/windhooked/HP859X_SA/pkg/emu/bus"
	"github.com/windhooked/HP859X_SA/pkg/emu/device"
	"github.com/windhooked/HP859X_SA/pkg/emu/machine"
)

func (b bench) number(cmd string) float64 {
	b.t.Helper()
	v, err := strconv.ParseFloat(b.query(cmd), 64)
	if err != nil {
		b.t.Fatalf("%s: %v", cmd, err)
	}
	return v
}

func highest(trace []float64) int {
	at := 0
	for i, v := range trace {
		if v > trace[at] {
			at = i
		}
	}
	return at
}

// The marker counter stops the sweep at the marker to count the signal there. It
// reads the signal's frequency, not the marker's, and leaves the trace as it was.
func TestMarkerCounter(t *testing.T) {
	b := newBench(t, func(m *machine.Machine) {
		m.MMIO.Sweep.Spectrum.Signals = []analog.Signal{{Hz: 1.2345678e9, DBm: -25}, {Hz: 5.0123e9, DBm: -15}}
	})
	b.send("IP;SNGLS;MKFC ON;")
	for _, c := range []struct {
		setup  string
		marker string
		want   float64 // hertz
		tol    float64
		peak   int // trace point of the signal
	}{
		{"CF 300MZ;SP 1MZ;", "300MZ", 300e6, 200, 200},
		{"CF 302MZ;SP 10MZ;", "300.03MZ", 300e6, 1000, 120},
		{"CF 1.2345678GZ;SP 200KZ;", "1.2345678GZ", 1.2345678e9, 50, 200},
		{"CF 5.0123GZ;SP 10MZ;", "5.0123GZ", 5.0123e9, 1000, 200},
	} {
		trace := b.sweep(c.setup + "TS;MKN " + c.marker + ";")
		if got := b.number("MKF?;"); math.Abs(got-c.want) > c.tol {
			t.Errorf("%s: counted %.0f Hz, want %.0f", c.setup, got, c.want)
		}
		if got := highest(trace); got < c.peak-1 || got > c.peak+1 {
			t.Errorf("%s: signal at point %d, want %d", c.setup, got, c.peak)
		}
	}
}

// CAL FREQ finds the constants of an instrument that is not what the firmware
// assumes, from the signals at 0 Hz and at multiples of 300 MHz.
func TestCalFreq(t *testing.T) {
	b := newBench(t, nil)
	unit := device.DefaultUnit()
	c := &unit.Tuning
	c.OffsetHz += 3e6
	c.CountsPerHz *= 1.004
	c.MainSpanPerHz *= 1.02
	c.FMGain = [2]float64{c.FMGain[0] * 0.96, c.FMGain[1] * 1.05}
	c.FMSpanPerHz = [2]float64{c.FMSpanPerHz[0] * 1.03, c.FMSpanPerHz[1] * 0.97}
	b.MMIO.SetUnit(unit)

	b.HPIBWrite("CAL FREQ;", 200_000_000)
	if _, ok := b.HPIBQuery("ERR?;", 3_000_000_000); !ok {
		t.Fatal("CAL FREQ does not end")
	}
	long := func(a uint32) uint32 { return b.Bus.Read(a, bus.Long) }
	float := func(a uint32) float64 {
		v := long(a)
		return math.Ldexp(float64(int32(v)>>8)/(1<<23), int(int8(v)))
	}
	for _, v := range []struct {
		name           string
		got, want, tol float64
	}{
		{"LO offset", float64(long(0xFF9F5C)), c.OffsetHz, 1e-3},
		{"LO slope", float(0xFF9F44), c.CountsPerHz, 1e-4},
		{"main coil span", float(0xFF9F40), c.MainSpanPerHz, 5e-3},
		{"FM coil gain, high range", float(0xFF9F48), c.FMGain[1], 5e-3},
		{"FM coil gain, low range", float(0xFF9F4C), c.FMGain[0], 5e-3},
		{"FM coil span, high range", float(0xFF9F3C), c.FMSpanPerHz[1], 5e-3},
		{"FM coil span, low range", float(0xFF9F50), c.FMSpanPerHz[0], 5e-3},
	} {
		if math.Abs(v.got/v.want-1) > v.tol {
			t.Errorf("%s = %g, want %g", v.name, v.got, v.want)
		}
	}

	// The narrowest spans need the last of these: it is 0 before calibration.
	trace := b.sweep("IP;SNGLS;CF 300MZ;SP 20KZ;RB 1KZ;")
	if at := highest(trace); at < 199 || at > 201 || trace[400] > -70 {
		t.Errorf("20 kHz span: signal at point %d, %.1f dBm at the end", at, trace[400])
	}
}
