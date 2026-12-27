package machine_test

import (
	"math"
	"strconv"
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

// unitCalDump is made-up calibration data with usable bandwidth settings and
// large errors: every correction the firmware makes is at least 0.3 dB.
func unitCalDump() string {
	v := syntheticCalDump()
	set := func(at int, values ...float64) {
		for i, x := range values {
			v[at+i] = strconv.FormatFloat(x, 'f', 2, 64)
		}
	}
	const (
		gainDAC     = 27  // third converter, per band
		calAtten    = 38  // calibration attenuator
		bandGain    = 43  // per band
		filterError = 54  // per bandwidth
		lcFilters   = 80  // 100 kHz to 5 MHz
		stepGain    = 102 // per step gain setting
		atten       = 112 // input attenuator
		logError    = 120
		flatness1   = logError + 129 + 3
		flatness2   = flatness1 + 5 + 3
	)
	set(gainDAC, 190, 185, 180, 175, 170)
	set(calAtten, 0.3, -0.4, 0.5, 0.6, -0.7)
	set(bandGain, 0.8, -0.9, 1, 1, 1)
	for i := range 16 {
		set(filterError+i, 0.3+0.1*float64(i))
	}
	copy(v[lcFilters:], []string{"50", "100", "160", "220", "240"})
	set(stepGain, 0.4, 0.7, 1, 1.3, 1.6, 1.9, 2.2, 2.5, 2.8, 3.1)
	set(atten, -0.5, 0.6, 0.9, 1.2, 1.5, 1.8, 2.1, 2.4)
	for i := range 129 {
		set(logError+i, math.Sin(float64(i)/20))
	}
	set(flatness1, 2, 3, 5, 4, 6)
	set(flatness2, 8, 9, 11, 10, 12, 13)
	return strings.Join(v, ",")
}

// TestCalibratedUnit checks that loaded calibration data and the emulated
// hardware agree about frequency and level: the firmware's corrections cancel
// the hardware's errors.
func TestCalibratedUnit(t *testing.T) {
	b := newBench(t, func(m *machine.Machine) {
		for _, hz := range []float64{1.2e9, 4e9} {
			m.MMIO.Sweep.Spectrum.Signals = append(m.MMIO.Sweep.Spectrum.Signals, analog.Signal{Hz: hz, DBm: -20})
		}
	})
	if err := b.LoadCalDump(unitCalDump()); err != nil {
		t.Fatal(err)
	}
	b.query("ID?;")
	for _, cmd := range []string{
		"CF 300MZ;SP 100MZ;", "SP 10MZ;", "SP 1MZ;", "SP 50KZ;",
		"SP 10MZ;RL -10DM;", "RL -15DM;", "RL 0DM;AT 30DB;", "AT AUTO;RB 3KZ;", "RB 300HZ;SP 50KZ;",
		"RB AUTO;SP 10MZ;LN;AUNITS DBM;", "LG 10DB;CF 1.2GZ;SP 100MZ;", "CF 4GZ;", "RL -10DM;",
	} {
		if at, level := peakAt(b.sweep(cmd)); at < 199 || at > 201 || math.Abs(level+20) > 0.1 {
			t.Errorf("%s reads %.2f dBm at point %d, want -20 at 200", cmd, level, at)
		}
	}
}

// TestIFOutput checks that AUX IF OUTPUT has the input at 21.4 MHz in zero span,
// mirrored, and at a level that follows the reference level.
func TestIFOutput(t *testing.T) {
	const above = 400e3
	b := newBench(t, func(m *machine.Machine) {
		m.MMIO.Sweep.Spectrum.Signals = []analog.Signal{{Hz: 435e6 + above, DBm: -30}, {Hz: 5e9 + above, DBm: -30}}
	})
	for _, c := range []struct {
		cmd       string
		inputHz   float64
		reference float64
	}{
		{"CF 435MZ;SP 0HZ;RB 3MZ;RL 0DM;", 435e6 + above, 0},
		{"RL -20DM;", 435e6 + above, -20},
		{"CF 5GZ;SP 0HZ;", 5e9 + above, -20},
	} {
		b.sweep(c.cmd)
		found := false
		for _, tone := range b.MMIO.IFOutput().Tones {
			if tone.InputHz != c.inputHz {
				continue
			}
			found = true
			if math.Abs(tone.Hz-(21.4e6-above)) > 20e3 {
				t.Errorf("%s: the signal is at %.4f MHz", c.cmd, tone.Hz/1e6)
			}
			b.near(c.cmd+" level", tone.DBm, -10-30-c.reference-0.2, 1.5)
		}
		if !found {
			t.Errorf("%s: the signal is missing", c.cmd)
		}
	}
}
