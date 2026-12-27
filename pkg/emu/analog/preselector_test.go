package analog

import (
	"math"
	"testing"
)

func TestPreselector(t *testing.T) {
	// What the firmware sets for 10 GHz with a span of 60 MHz.
	p := Preselector{Coarse: 1206, Fine: 2253, SpanDAC: 2462, SpanRange: 1, Constants: DefaultPreselectorConstants()}
	if got := p.CenterHz(); !approx(got, 10e9, 30e3) {
		t.Errorf("centre %.0f Hz, want 10 GHz", got)
	}
	for rng, want := range map[int]float64{1: 60e6, 2: 600e6, 3: 6e9, 0: 60e9} {
		p.SpanRange = rng
		if got := p.SpanHz(); !approx(got, want, want/1000) {
			t.Errorf("range %d: span %.0f Hz, want %.0f", rng, got, want)
		}
	}
	for offset, want := range map[float64]float64{0: 0, 20e6: 3, -20e6: 3, 1e9: preselectorMaxLossDB} {
		if got := p.LossDB(offset); !approx(got, want, 0.02) {
			t.Errorf("%.0f Hz off: loss %.2f dB, want %.0f", offset, got, want)
		}
	}
}

// The filter has to sweep as fast as the first LO.
func TestPreselectorTracksSweep(t *testing.T) {
	f := FrequencyModel{CoarseDAC: 2015, FineDAC: 2265, FMDAC: 2426, FMHigh: true, FineToFM: true,
		SpanDAC: 2525, SpanRange: 4, HighBand: true, Constants: DefaultTuneConstants()}
	f.Preselector = Preselector{Coarse: 0xAD1, Fine: 0x87A, SpanRange: 2, Constants: DefaultPreselectorConstants()}
	c := &f.Preselector.Constants
	c.OffsetHz += f.TunedHz() - f.Preselector.CenterHz()
	f.Preselector.SpanDAC = int(math.Round(f.SpanHz() / c.SpanHzPerCount / 10))
	edge := f.TunedHz() + f.SpanHz()/2
	if loss := f.PreselectorLossDB(edge); loss > 0.01 {
		t.Errorf("loss at the end of the sweep %.2f dB", loss)
	}
	f.Preselector.SpanDAC = 0
	if loss := f.PreselectorLossDB(edge); loss < 10 {
		t.Errorf("loss at the end with the filter standing still %.2f dB", loss)
	}
	f.HighBand = false
	if loss := f.PreselectorLossDB(edge); loss != 0 {
		t.Errorf("loss in the low band %.2f dB", loss)
	}
}

func TestCombGenerator(t *testing.T) {
	s := SpectrumModel{RBWHz: 1e6, CombOn: true}
	last := 0.0
	for _, hz := range []float64{100e6, 1.5e9, 6e9, 22e9} {
		level := s.LevelDBm(hz)
		if level > last || level < -35 {
			t.Errorf("line at %.0f Hz: %.1f dBm", hz, level)
		}
		last = level
		if between := s.LevelDBm(hz + 50e6); between > -80 {
			t.Errorf("%.1f dBm between the lines above %.0f Hz", between, hz)
		}
	}
	s.CombOn = false
	if level := s.LevelDBm(1.5e9); level > -80 {
		t.Errorf("switched off: %.1f dBm", level)
	}
}
