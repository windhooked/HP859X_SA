package device

import (
	"math"
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/bus"
)

// setReceiver writes the settings the firmware uses for 300 MHz, 10 MHz span,
// 100 kHz bandwidth and a 0 dBm reference level, then any changes.
func setReceiver(changes map[uint32]uint32) *HP8593AMMIO {
	m := NewHP8593AMMIO()
	m.Write(a7SelectOffset, bus.Word, 0x4624)
	m.Write(a7DataOffset, bus.Word, 0x4624)
	regs := map[uint32]uint32{
		regFM: 0x083D, regFine: 0x0803, regCoarse: 0x04D4, regSpan: 0x07D0,
		regYTFCoarse: 0x01A9, regYTFFine: 0x0876, regBandwidth: 0x2AFF, regIFGain: 0x4082,
		regAtten: 0xE000, regSweep: 0x8083, regCalAtten: 0xEA00, 0x740: 0xF681,
	}
	for r, v := range changes {
		regs[r] = v
	}
	for r, v := range regs {
		m.Write(r, bus.Word, v)
	}
	return m
}

func TestReceiverSettings(t *testing.T) {
	for name, c := range map[string]struct {
		changes  map[uint32]uint32
		ref, rbw float64
		linear   bool
	}{
		"0 dBm":                {nil, 0, 100e3, false},
		"-10 dBm":              {map[uint32]uint32{regIFGain: 0x4182}, -10, 100e3, false},
		"-50 dBm":              {map[uint32]uint32{regIFGain: 0x4782}, -50, 100e3, false},
		"-53 dBm":              {map[uint32]uint32{regIFGain: 0x4782, regCalAtten: 0xE700}, -53, 100e3, false},
		"+5 dBm, 20 dB":        {map[uint32]uint32{regAtten: 0xD000, regCalAtten: 0xE500}, 5, 100e3, false},
		"-10 dBm, 0 dB":        {map[uint32]uint32{regAtten: 0xF000}, -10, 100e3, false},
		"linear":               {map[uint32]uint32{regIFGain: 0xC082}, 0, 100e3, true},
		"linear -80 dBm":       {map[uint32]uint32{regIFGain: 0xEF82}, -80, 100e3, true},
		"3 MHz":                {map[uint32]uint32{regBandwidth: 0xDAFF}, 0, 3e6, false},
		"1 kHz crystal filter": {map[uint32]uint32{regBandwidth: 0x00D6, regIFGain: 0x0082}, 0, 1e3, false},
	} {
		s := setReceiver(c.changes).Sweep
		if math.Abs(s.Detector.RefLevelDBm-c.ref) > 1e-9 || s.Detector.Linear != c.linear {
			t.Errorf("%s: reference %g dBm, linear %v", name, s.Detector.RefLevelDBm, s.Detector.Linear)
		}
		if math.Abs(s.Spectrum.RBWHz/c.rbw-1) > 1e-9 {
			t.Errorf("%s: bandwidth %g Hz, want %g", name, s.Spectrum.RBWHz, c.rbw)
		}
	}
}

func TestSweepWindowFollowsSpan(t *testing.T) {
	s := setReceiver(nil).Sweep
	if start, stop := s.Window(); math.Abs(start-295e6) > 20e3 || math.Abs(stop-305e6) > 20e3 {
		t.Errorf("10 MHz span sweeps %.0f to %.0f Hz", start, stop)
	}
	if p := peakPoint(s); p != s.Points/2 {
		t.Errorf("300 MHz shows at point %d, want the centre", p)
	}

	s = setReceiver(map[uint32]uint32{regSpan: 0, regSweep: 0x8080}).Sweep
	for p := 0; p < s.Points; p++ {
		if l := s.LevelAt(p); math.Abs(l+20) > 0.1 {
			t.Fatalf("zero span: point %d reads %.2f dBm, want -20 throughout", p, l)
		}
	}
}

// A multi-band sweep fills part of the trace at a time.
func TestSweepSegment(t *testing.T) {
	s := NewSweepEngine()
	s.StartHz, s.StopHz = 290e6, 310e6
	s.Segment = func() (int, int) { return 271, 130 }
	if a, b := s.freqAt(271), s.freqAt(400); a != 290e6 || b != 310e6 {
		t.Errorf("segment covers %.0f to %.0f Hz", a, b)
	}
}
