package analog

import "math"

// PreselectorConstants are the properties of one instrument's preselector, a
// YIG-tuned filter (YTF), that CAL YTF measures.
type PreselectorConstants struct {
	HzPerCount     float64 // per fine tuning count; a coarse count is 256 of them
	OffsetHz       float64 // frequency with both tuning DACs at 0
	SpanHzPerCount float64 // sweep per span DAC count, in the narrowest range
}

// DefaultPreselectorConstants match what the firmware assumes before calibration
// (ROM 0x43230), with its peaking adjustment (PRESEL DAC) in the middle.
func DefaultPreselectorConstants() PreselectorConstants {
	return PreselectorConstants{
		HzPerCount:     24.9971878e3,
		OffsetHz:       2.22614956e9,
		SpanHzPerCount: 24.3664716e3,
	}
}

// Preselector is the filter that lets one of the mixer's responses through. It has
// to follow the frequency the first LO tunes to.
type Preselector struct {
	Coarse, Fine int // 0xFFF70C and 0xFFF70E
	SpanDAC      int // 0xFFF706
	SpanRange    int // bits 4-5 of 0xFFF716: 1, 2, 3 and 0, each ten times wider

	Constants PreselectorConstants
}

// CenterHz returns the filter's frequency at the centre of the sweep.
func (p *Preselector) CenterHz() float64 {
	return float64(p.Coarse*256+p.Fine)*p.Constants.HzPerCount + p.Constants.OffsetHz
}

// SpanHz returns how far the filter sweeps.
func (p *Preselector) SpanHz() float64 {
	return float64(p.SpanDAC) * p.Constants.SpanHzPerCount * math.Pow10((p.SpanRange+3)&3)
}

// The filter has three resonators. Its width is typical of the type, an estimate.
const (
	preselectorBandwidthHz = 40e6
	preselectorPoles       = 3
	preselectorMaxLossDB   = 70
)

// preselectorHalfHz is half the 3 dB width of one resonator.
var preselectorHalfHz = preselectorBandwidthHz / 2 / math.Sqrt(math.Pow(2, 1.0/preselectorPoles)-1)

// LossDB returns the filter's loss for a signal offsetHz away from its frequency.
func (p *Preselector) LossDB(offsetHz float64) float64 {
	x := offsetHz / preselectorHalfHz
	return min(preselectorPoles*10*math.Log10(1+x*x), preselectorMaxLossDB)
}

// PreselectorLossDB returns the preselector's loss when the sweep is at the input
// frequency hz.
func (f *FrequencyModel) PreselectorLossDB(hz float64) float64 {
	if !f.HighBand {
		return 0
	}
	at := f.Preselector.CenterHz()
	offset := hz - f.TunedHz()
	if span := f.SpanHz(); span > 0 {
		at += offset * f.Preselector.SpanHz() / span
	}
	return f.Preselector.LossDB(hz - at)
}
