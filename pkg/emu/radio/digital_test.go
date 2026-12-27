package radio

import (
	"math"
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/analog"
	"github.com/windhooked/HP859X_SA/pkg/emu/device"
	"github.com/windhooked/HP859X_SA/pkg/rtltcp"
	"github.com/windhooked/HP859X_SA/pkg/sdr"
)

// Every digital transmission measures as what it is, from an antenna and, mirrored,
// from the analyzer's IF output.
func TestDigital(t *testing.T) {
	const hz, at, rate = 145e6, 145.05e6, 960_000
	for _, m := range sdr.Modulations {
		d := Digital{Digital: sdr.Digital{Modulation: m, SymbolRate: 20e3, RollOff: 0.3, WidthHz: 60e3}}
		if m == sdr.FSK2 || m == sdr.FSK4 {
			d.DeviationHz = 15e3
		}
		for _, viaIF := range []bool{false, true} {
			r := New()
			r.Update(
				device.IFOutput{BandwidthHz: 3e6, NoiseDBm: -70, Tones: []device.IFTone{{InputHz: at, Hz: ifHz + hz - at, DBm: -20}}},
				[]Transmission{{Name: "test", Signal: analog.Signal{Hz: at, DBm: -50}, Digital: &d}})
			set := rtltcp.Settings{FrequencyHz: hz, RateHz: rate}
			if viaIF {
				set.FrequencyHz = ifHz
			}
			meter := sdr.NewMeter(rate, d.Digital, at-hz)
			var got *sdr.Measurement
			for iq := make([]byte, 2*rate/15); got == nil; {
				r.Samples(iq, set)
				if viaIF {
					sdr.Mirror(iq)
				}
				got = meter.Add(sdr.Samples(iq))
			}
			most := 3.0
			if !m.Linear() {
				most = 8 // the filter rounds the symbols
			}
			if !got.Locked || got.ErrorPct > most || math.Abs(got.SymbolRate/20e3-1) > 1e-4 || math.Abs(got.OffsetHz) > 500 {
				t.Errorf("%s, IF output %v: locked %v, error %.1f%%, %.1f/s, %.0f Hz off", m, viaIF, got.Locked, got.ErrorPct, got.SymbolRate, got.OffsetHz)
			}
			if d.DeviationHz > 0 && math.Abs(got.DeviationHz/d.DeviationHz-1) > 0.1 {
				t.Errorf("%s: deviation %.0f", m, got.DeviationHz)
			}
		}
	}
}

func BenchmarkQAM64(b *testing.B) {
	r := New()
	r.Update(device.IFOutput{}, []Transmission{{Name: "test", Signal: analog.Signal{Hz: 100e6, DBm: -50},
		Digital: &Digital{Digital: sdr.Digital{Modulation: sdr.QAM64, SymbolRate: 200e3, RollOff: 0.2}}}})
	iq := make([]byte, 2*2_400_000/15)
	for b.Loop() {
		r.Samples(iq, rtltcp.Settings{FrequencyHz: 100e6, RateHz: 2_400_000})
	}
}
