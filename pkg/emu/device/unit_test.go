package device

import (
	"math"
	"testing"
)

func TestFlatnessTable(t *testing.T) {
	table := FlatnessTable{StartHz: 1e9, StepHz: 1e8, LossDB: []float64{1, 3, 2}}
	for hz, want := range map[float64]float64{0: 1, 1e9: 1, 1.05e9: 2, 1.1e9: 3, 1.15e9: 2.5, 1.2e9: 2, 9e9: 2} {
		if got := table.At(hz); math.Abs(got-want) > 1e-9 {
			t.Errorf("%g Hz: %g dB, want %g", hz, got, want)
		}
	}
	if got := (&FlatnessTable{StepHz: 1, LossDB: []float64{4}}).At(5); got != 4 {
		t.Errorf("one point: %g dB, want 4", got)
	}
	if got := (&FlatnessTable{StepHz: 1}).At(5); got != 0 {
		t.Errorf("empty: %g dB, want 0", got)
	}
}

// Each error of the unit moves the level that reaches the top of the screen.
func TestUnitErrors(t *testing.T) {
	unit := DefaultUnit()
	unit.Gain = GainErrors{
		Attenuator: [8]float64{0.1, 0.2, 0.3},
		StepGain:   [10]float64{0, 1, 2, 3, 4, 5, 6, 7, 8, 9},
		CalAtten:   [5]float64{0.01, 0.02, 0.03, 0.04, 0.05},
		Band:       [Bands]float64{0.5, 0.6, 0.7, 0.8, 0.9},
		LC:         map[int]float64{42: 10},
		Crystal:    map[int]float64{0xD6: 20},
		NarrowBand: 30,
	}
	unit.Flatness = []FlatnessTable{{StepHz: 1, LossDB: []float64{7}}, {StepHz: 1, LossDB: []float64{8}}}
	unit.LogDB = []float64{1}

	// 10 dB of input attenuation and calibration attenuator, 100 kHz filter.
	const usual = 0.2 + 0.02 + 0.04 + 0.5 + 10
	for name, c := range map[string]struct {
		changes  map[uint32]uint32
		ref      float64
		flatness float64
		log      bool
	}{
		"0 dBm":          {nil, usual, 7, true},
		"20 dB step":     {map[uint32]uint32{regIFGain: 0x4282}, usual - 20 + 2, 7, true},
		"no attenuation": {map[uint32]uint32{regAtten: 0xF000}, usual - 10 - 0.1, 7, true},
		"crystal filter": {map[uint32]uint32{regIFGain: 0x0082, regBandwidth: 0x2AD6}, usual + 10, 7, true},
		"high band":      {map[uint32]uint32{regSweep: 0x0083}, usual + 0.1, 8, true},
		"narrow band":    {map[uint32]uint32{0x740: 0x4780}, usual - 0.5 - 10 + 30 + 0.2*(152-0x80), 7, false},
	} {
		m := setReceiver(c.changes)
		m.SetUnit(unit)
		s := m.Sweep
		if math.Abs(s.Detector.RefLevelDBm-c.ref) > 1e-9 {
			t.Errorf("%s: reference %g dBm, want %g", name, s.Detector.RefLevelDBm, c.ref)
		}
		if s.Flatness == nil || s.Flatness.At(0) != c.flatness {
			t.Errorf("%s: flatness table %+v", name, s.Flatness)
		}
		if got := s.Detector.LogErrorDB != nil; got != c.log {
			t.Errorf("%s: log error in use %v", name, got)
		}
	}
}

// The high band mixer needs the bias that suits the unit and the band.
func TestMixerBias(t *testing.T) {
	for _, c := range []struct{ sweep, bias, loss float64 }{
		{0x0083, 1600, 0},
		{0x0083, 1100, 2.5},
		{0x0083, 0, 25.6},
		{0x8083, 0, 0}, // the 0-2.9 GHz path has another mixer
	} {
		s := setReceiver(map[uint32]uint32{regSweep: uint32(c.sweep), regAtten: 0xE000 | uint32(c.bias)}).Sweep
		if math.Abs(s.MixerLossDB-c.loss) > 1e-9 {
			t.Errorf("sweep register %#x, bias %.0f: %g dB, want %g", int(c.sweep), c.bias, s.MixerLossDB, c.loss)
		}
	}
}

func TestPeakOffset(t *testing.T) {
	s := setReceiver(nil).Sweep
	s.NoiseAmpDB = 0
	s.PosFunc = func() (int, bool) { return s.Points / 2, true }
	s.PeakOffset = 0.01
	s.adcInput = 0xC088 // sample
	sample := s.ConvertADC()
	s.adcInput = 0xD088 // peak
	if got := int(s.ConvertADC()) - int(sample); math.Abs(float64(got)-0.01*(adcRef-adcGround)) > 1 {
		t.Errorf("the peak detector reads %d counts higher, want 35", got)
	}
}
