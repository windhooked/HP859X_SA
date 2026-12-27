package machine_test

import (
	"math"
	"strings"
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/analog"
	"github.com/windhooked/HP859X_SA/pkg/emu/machine"
)

// peakAt returns the highest trace point and its number.
func peakAt(trace []float64) (point int, level float64) {
	for i, v := range trace {
		if v > trace[point] {
			point = i
		}
	}
	return point, trace[point]
}

func (b bench) flat(what string, trace []float64, want, tol float64) {
	b.t.Helper()
	for i, v := range trace {
		if math.Abs(v-want) > tol {
			b.t.Errorf("%s: point %d reads %.2f dBm, want %.2f throughout", what, i, v, want)
			return
		}
	}
}

func TestZeroSpan(t *testing.T) {
	b := newBench(t, nil)
	b.flat("on the calibrator", b.sweep("CF 300MZ;SP 0HZ;"), -20, 0.1)
	b.flat("1 kHz bandwidth", b.sweep("RB 1KZ;"), -20, 0.1)
	b.flat("linear", b.sweep("LN;AUNITS DBM;"), -20, 0.1)
	if _, level := peakAt(b.sweep("LG 10DB;CF 310MZ;")); level > -70 {
		t.Errorf("10 MHz off the calibrator reads %.2f dBm", level)
	}
}

// TestLinearScale checks levels on the linear scale at several reference levels,
// which use different gain settings.
func TestLinearScale(t *testing.T) {
	b := newBench(t, nil)
	b.send("CF 300MZ;SP 10MZ;LN;AUNITS DBM;")
	for _, ref := range []string{"0", "10", "-10", "-15", "-17"} {
		_, level := peakAt(b.sweep("RL " + ref + "DM;"))
		b.near("calibrator at reference "+ref, level, -20, 0.1)
	}
	// -20 dBm is 22.36 mV in 50 ohms.
	if _, volts := peakAt(b.sweep("RL 0DM;AUNITS V;")); math.Abs(volts-0.02236) > 0.0002 {
		t.Errorf("calibrator reads %g V, want 0.02236", volts)
	}
}

// TestTuning checks where signals show, from the narrowest calibrated span to
// several bands.
func TestTuning(t *testing.T) {
	b := newBench(t, func(m *machine.Machine) {
		for _, hz := range []float64{1e9, 4e9, 8e9, 14e9, 20e9} {
			m.MMIO.Sweep.Spectrum.Signals = append(m.MMIO.Sweep.Spectrum.Signals, analog.Signal{Hz: hz, DBm: -20})
		}
	})
	for _, c := range []struct {
		cmd   string
		point int
	}{
		{"CF 1GZ;SP 100MZ;", 200},
		{"SP 1MZ;", 200}, // not retuned: the firmware corrects the LO from its counter
		{"SP 100KZ;", 200},
		{"CF 4GZ;SP 10MZ;", 200},
		{"CF 8GZ;", 200},
		{"CF 14GZ;", 200},
		{"CF 20GZ;", 200},
		{"FA 3GZ;FB 5GZ;", 200},
	} {
		if at, level := peakAt(b.sweep(c.cmd)); at < c.point-1 || at > c.point+1 || math.Abs(level+20) > 0.2 {
			t.Errorf("%s peak %.2f dBm at point %d, want -20 at %d", c.cmd, level, at, c.point)
		}
	}
}

// unitCalDump is made-up calibration data with usable bandwidth settings.
func unitCalDump() string {
	v := syntheticCalDump()
	copy(v[80:], []string{"50", "100", "160", "220", "240"}) // 100 kHz to 5 MHz
	return strings.Join(v, ",")
}

// TestCalibratedUnit checks that loaded calibration data and the emulated
// hardware agree about frequency.
func TestCalibratedUnit(t *testing.T) {
	b := newBench(t, nil)
	if err := b.LoadCalDump(unitCalDump()); err != nil {
		t.Fatal(err)
	}
	b.query("ID?;")
	for _, cmd := range []string{"CF 300MZ;SP 100MZ;", "SP 10MZ;", "SP 1MZ;", "SP 50KZ;"} {
		if at, _ := peakAt(b.sweep(cmd)); at < 199 || at > 201 {
			t.Errorf("%s calibrator at point %d, want 200", cmd, at)
		}
	}
}
