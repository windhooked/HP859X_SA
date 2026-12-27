package analog

import (
	"math"
	"testing"
)

func approx(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

// TestSpectrum_NoiseAndCal: noise floor is low; the 300 MHz CAL produces a clear
// peak when on.
func TestSpectrum_NoiseAndCal(t *testing.T) {
	s := SpectrumModel{CalSignalOn: true, RBWHz: 1e6}
	off := s.LevelDBm(100e6) // away from the CAL tone → noise floor
	on := s.LevelDBm(300e6)  // at the CAL tone
	if !(off < -70) {
		t.Fatalf("noise floor too high: %g dBm", off)
	}
	if !(on > off+40) {
		t.Fatalf("CAL peak (%g) not above noise (%g)", on, off)
	}
	if !approx(on, -20, 1) {
		t.Fatalf("CAL peak = %g dBm, want about -20", on)
	}
	// CAL off → no peak.
	s.CalSignalOn = false
	if p := s.LevelDBm(300e6); p > -70 {
		t.Fatalf("CAL peak present with cal off: %g", p)
	}
}

// TestDetector_MU: MU scaling matches dBm = (MU-8000)*0.01 + refLevel.
func TestDetector_MU(t *testing.T) {
	d := Detector{RefLevelDBm: 0} // ref level 0 dBm
	if got := d.MU(0); got != 8000 {
		t.Fatalf("0 dBm at ref 0 → MU %d, want 8000 (top)", got)
	}
	if got := d.MU(-20); got != 6000 { // -20 dB = 2 div below top
		t.Fatalf("-20 dBm → MU %d, want 6000", got)
	}
	if got := d.MU(-90); got != 0 { // below bottom → clamp
		t.Fatalf("-90 dBm → MU %d, want 0 (clamped bottom)", got)
	}
}

func TestDetector_Linear(t *testing.T) {
	d := Detector{RefLevelDBm: -10, Linear: true}
	for dBm, want := range map[float64]float64{-10: 1, -16.0206: 0.5, -30: 0.1, -8: 1.2589} {
		if got := d.Height(dBm); !approx(got, want, 1e-4) {
			t.Errorf("%g dBm shows at %.4f of the screen, want %.4f", dBm, got, want)
		}
	}
}

// The reading and the log amplifier's error at that reading add up to the level.
func TestLogError(t *testing.T) {
	d := Detector{LogErrorDB: make([]float64, 129)}
	for i := range d.LogErrorDB {
		d.LogErrorDB[i] = 2 * math.Sin(float64(i)/8)
	}
	for level := -75.0; level <= -5; level += 0.7 {
		reading := d.Height(level)*80 - 80
		if got := reading + d.logError(reading+80); math.Abs(got-level) > 0.001 {
			t.Errorf("%.1f dBm reads %.3f, corrected %.3f", level, reading, got)
		}
	}
	d.Linear = true
	if got := d.Height(-20); math.Abs(got-0.1) > 1e-9 {
		t.Errorf("the log error changed the linear scale: %g", got)
	}
}

func TestStrongest(t *testing.T) {
	s := SpectrumModel{CalSignalOn: true, RBWHz: 100e3, Signals: []Signal{{300.1e6, -30}}}
	for _, c := range []struct {
		tuned, want float64
		ok          bool
	}{
		{300.02e6, 300e6, true},
		{300.1e6, 300.1e6, true},
		{-300.02e6, -300e6, true}, // the image below 0 Hz
		{350e6, 0, false},
	} {
		if hz, ok := s.Strongest(c.tuned); hz != c.want || ok != c.ok {
			t.Errorf("tuned to %g Hz: %g, %v; want %g, %v", c.tuned, hz, ok, c.want, c.ok)
		}
	}
}
