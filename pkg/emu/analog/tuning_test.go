package analog

import "testing"

// The DAC settings here are ones the firmware chose for the given frequencies.
func TestFrequencyModel(t *testing.T) {
	low := FrequencyModel{CoarseDAC: 1236, FineDAC: 2051, FMDAC: 2109, FMHigh: true, FineToFM: true}
	high := FrequencyModel{CoarseDAC: 2015, FineDAC: 2265, FMDAC: 2426, FMHigh: true,
		HighBand: true, Preselector: Preselector{Coarse: 0xAD1, Fine: 0x87A, Constants: DefaultPreselectorConstants()}}
	for name, c := range map[string]struct {
		f            FrequencyModel
		span, rng    int
		hz, spanHz   float64
		hzTol, toler float64
	}{
		"zero span":             {low, 0, 0x0, 300e6, 0, 20e3, 0},
		"100 kHz, FM coil":      {low, 2000, 0x1, 300e6, 100e3, 20e3, 1},
		"10 MHz, FM coil":       {low, 2000, 0x3, 300e6, 10e6, 20e3, 1},
		"20 MHz, main coil":     {low, 2020, 0x4, 300e6, 20e6, 20e3, 1},
		"100 MHz, main coil":    {low, 1010, 0x8, 300e6, 100e6, 20e3, 1},
		"500 MHz, main coil":    {low, 505, 0xC, 300e6, 500e6, 20e3, 10},
		"10 MHz on harmonic 4":  {high, 500, 0x3, 20e9, 10e6, 5e6, 1},
		"100 MHz on harmonic 4": {high, 2525, 0x4, 20e9, 100e6, 5e6, 1},
	} {
		f := c.f
		f.SpanDAC, f.SpanRange, f.Constants = c.span, c.rng, DefaultTuneConstants()
		if got := f.TunedHz(); !approx(got, c.hz, c.hzTol) {
			t.Errorf("%s: tuned to %.0f Hz, want %.0f", name, got, c.hz)
		}
		if got := f.SpanHz(); !approx(got, c.spanHz, c.toler) {
			t.Errorf("%s: span %.0f Hz, want %.0f", name, got, c.spanHz)
		}
	}
}
