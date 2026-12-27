package analog

import "math"

const (
	dacMax = 4095   // 12-bit tuning DACs
	dacMid = 0x0800 // zero for the fine and FM DACs

	loRefHz   = 3.0e9    // the LO offset is measured down from here
	lowIFHz   = 3.9214e9 // first IF, 0-2.9 GHz
	highIFHz  = 321.4e6  // first IF above that
	harmonics = 4        // highest LO harmonic mixed

	// Preselector tuning, 0xFFF70C (coarse) and 0xFFF70E (fine).
	ytfFineHz   = 24.9971878e3 // per fine count; a coarse count is 256 of them
	ytfOffsetHz = 2.22614956e9
)

// TuneConstants are the properties of one instrument's first LO that its
// calibration measures. They convert DAC settings to frequency.
type TuneConstants struct {
	OffsetHz      float64 // LO frequency at coarse DAC 0, below 3 GHz
	CountsPerHz   float64 // tuning number (coarse<<16) per hertz of LO
	MainSpanPerHz float64 // span DAC counts per hertz, widest main coil range

	// FM coil, in its low and high drive range (see FrequencyModel.FMHigh).
	FMGain      [2]float64 // fine DAC counts per 1/256 of a coarse count
	FMSpanPerHz [2]float64 // span DAC counts per hertz, widest range
}

// DefaultTuneConstants are the values the firmware assumes before calibration.
func DefaultTuneConstants() TuneConstants {
	return TuneConstants{
		OffsetHz:      140e6,
		CountsPerHz:   0.0595,
		MainSpanPerHz: 1.01e-6,
		FMGain:        [2]float64{4.5, 1.6},
		FMSpanPerHz:   [2]float64{2e-4 * 4.5 / 1.6, 2e-4},
	}
}

// FrequencyModel is the first LO: what frequency range the analyzer sweeps for
// a given set of DAC and switch settings.
type FrequencyModel struct {
	CoarseDAC int // 0xFFF704 bits 0-11
	FineDAC   int // 0xFFF702
	FMDAC     int // 0xFFF700
	SpanDAC   int // 0xFFF708

	// SpanRange is bits 0-3 of 0xFFF716. Bits 2-3 set the main coil's sweep
	// range and bits 0-1 the FM coil's, each step being a factor of ten. The FM
	// coil sweeps when the main coil's bits are zero.
	SpanRange int
	// FineToFM is bit 15 of 0xFFF718: the fine DAC drives the FM coil, not the
	// main coil.
	FineToFM bool
	// FMHigh is bit 5 of A7 register 6, the FM coil's high drive range. The low
	// one is for zero span and the narrowest sweeps.
	FMHigh bool
	// HighBand is true above 2.9 GHz, where the preselector picks the harmonic.
	HighBand bool
	// PreselectorHz is the preselector's frequency; see PreselectorHz.
	PreselectorHz float64

	Constants TuneConstants
}

// PreselectorHz converts the preselector's DAC settings to a frequency.
func PreselectorHz(coarse, fine int) float64 {
	return float64(coarse*256+fine)*ytfFineHz + ytfOffsetHz
}

func (f *FrequencyModel) fmRange() int {
	if f.FMHigh {
		return 1
	}
	return 0
}

// YTOHz returns the first LO frequency at the centre of the sweep.
func (f *FrequencyModel) YTOHz() float64 {
	gain := f.Constants.FMGain[f.fmRange()]
	fine := 256.0
	if f.FineToFM {
		fine /= gain
	}
	n := float64(clampDAC(f.CoarseDAC))*65536 +
		float64(clampDAC(f.FineDAC)-dacMid)*fine +
		float64(clampDAC(f.FMDAC)-dacMid)/gain
	return loRefHz - f.Constants.OffsetHz + n/f.Constants.CountsPerHz
}

// loSpanHz returns how far the LO sweeps.
func (f *FrequencyModel) loSpanHz() float64 {
	n := float64(clampDAC(f.SpanDAC))
	if f.SpanRange&0xC != 0 {
		return n / f.Constants.MainSpanPerHz * math.Pow10(f.SpanRange>>2&3-3)
	}
	return n / f.Constants.FMSpanPerHz[f.fmRange()] * math.Pow10(f.SpanRange&3-3)
}

// Harmonic returns the LO harmonic that mixes with the preselected input.
func (f *FrequencyModel) Harmonic() float64 {
	if !f.HighBand {
		return 1
	}
	best, miss := 1.0, math.Inf(1)
	for n := 1.0; n <= harmonics; n++ {
		if d := math.Abs(n*f.YTOHz() - highIFHz - f.PreselectorHz); d < miss {
			best, miss = n, d
		}
	}
	return best
}

// TunedHz returns the input frequency at the centre of the sweep.
func (f *FrequencyModel) TunedHz() float64 {
	if f.HighBand {
		return f.Harmonic()*f.YTOHz() - highIFHz
	}
	return f.YTOHz() - lowIFHz
}

// SpanHz returns the width of the sweep: 0 in zero span.
func (f *FrequencyModel) SpanHz() float64 { return f.Harmonic() * f.loSpanHz() }
