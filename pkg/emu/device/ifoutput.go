package device

import (
	"math"

	"github.com/windhooked/HP859X_SA/pkg/emu/analog"
)

const (
	// ifOutputDBm is the level at AUX IF OUTPUT, open circuit, of a signal at the
	// reference level, from the service guide.
	ifOutputDBm = -10
	// ifReachHz is how far from the middle of the IF signals are looked for.
	ifReachHz = 10e6
)

// IFOutput is what comes out of AUX IF OUTPUT on the rear panel: the input, moved
// to 21.4 MHz and mirrored, after the resolution bandwidth filter.
type IFOutput struct {
	BandwidthHz float64
	NoiseDBm    float64 // in that bandwidth
	Tones       []IFTone
}

// IFTone is one signal at the output.
type IFTone struct {
	InputHz float64 // where it is at the input
	Hz, DBm float64 // at the output
}

// IFOutput returns what comes out of AUX IF OUTPUT now.
func (m *HP8593AMMIO) IFOutput() IFOutput {
	s := m.Sweep
	t := m.tuning()
	tuned := t.TunedHz() + m.rampHz()
	toOutput := ifOutputDBm - s.Detector.RefLevelDBm
	rbw := s.rbw()
	out := IFOutput{BandwidthHz: rbw, NoiseDBm: s.noiseDBm(0) + toOutput}
	for sig := range s.Spectrum.Near(tuned) {
		offset := sig.Hz - tuned
		if math.Abs(offset) > ifReachHz {
			continue
		}
		out.Tones = append(out.Tones, IFTone{sig.Hz, lastIFHz - offset, sig.DBm + toOutput +
			analog.FilterDB(offset, rbw) - s.MixerLossDB - t.PreselectorLossDB(sig.Hz)})
	}
	return out
}
