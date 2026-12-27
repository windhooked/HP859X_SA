// Package analog is the semi-physical analog-subsystem model for the virtual
// HP 8593A: it turns the firmware's DAC settings into a tuned frequency, a
// frequency-domain input spectrum (thermal noise floor + the internal 300 MHz
// CAL signal + any injected signals), a detected video level, and the
// readbacks the firmware polls (the A25 counterlock count, lock/settle status).
//
// It models input→output BEHAVIOUR as the firmware observes it through the
// control/readback registers — NOT the actual RF circuits. Built from the
// 08590-90316 service guide, the 08590-90235 programmer's guide, the CLIP, and
// the project firmware RE (see docs/ANALOG_MODEL_PLAN.md).
//
// Units & scales (ground truth):
//   - Trace measurement units (MU): 0..8000, 8000 = reference level (top),
//     1000 MU/div = 10 dB/div, 1 MU = 0.01 dB.
//     dBm = (MU-8000)*0.01 + refLevelDBm.
//   - Low band (0-2.9 GHz): input f = first LO - 3.9214 GHz. Above it:
//     f = N * first LO - 321.4 MHz.
//   - A7 tuning DACs: 12-bit (0..4095). REF_LVL_CAL: 8-bit (0..255), default 200.
package analog

import (
	"iter"
	"math"
)

// Constants from the service guide (8593E, band 0).
const (
	noiseFloorDBm = -90.0 // displayed thermal noise floor (band 0, ~RBW-dependent)
)

// calSignals are what the CAL OUT connector supplies: 300 MHz at -20 dBm and its
// harmonics. CAL FREQ tunes to those at 1500 and 2700 MHz and looks for the one at
// 600 MHz (ROM 0x463DC, 0x464FA, 0x46576).
var calSignals = calHarmonics()

// calHarmonics returns a square wave's odd harmonics. A square wave that is not
// quite even adds the others; their level is an estimate.
func calHarmonics() []Signal {
	const (
		hz, dBm = 300e6, -20
		evenDB  = 20
		highest = 9
	)
	var signals []Signal
	for n := 1.0; n <= highest; n++ {
		level := dBm - 20*math.Log10(n)
		if math.Mod(n, 2) == 0 {
			level -= evenDB
		}
		signals = append(signals, Signal{n * hz, level})
	}
	return signals
}

// The comb generator, which COMB ON switches on, supplies lines 100 MHz apart. Their
// level is an estimate: flat, then falling by 6 dB for each doubling of frequency.
// CAL YTF wants lines at 1 to 2 GHz that rise 15 dB above the noise with 40 dB of
// attenuation (ROM 0x43814), and at 6 GHz not far above -20 dBm.
const (
	combHz       = 100e6
	combLines    = 265
	combDBm      = -5
	combCornerHz = 1e9
)

// combLine returns the comb line nearest to f.
func combLine(f float64) Signal {
	n := min(max(math.Round(math.Abs(f)/combHz), 1), combLines)
	x := n * combHz / combCornerHz
	return Signal{math.Copysign(n*combHz, f), combDBm - 10*math.Log10(1+x*x)}
}

// SpectrumModel is the frequency-domain "input": the thermal noise floor plus
// the internal 300 MHz CAL signal plus any injected signals. LevelDBm(f)
// returns the input power (dBm) the analyzer would see at frequency f.
type SpectrumModel struct {
	// Injected test signals (Hz → dBm), in addition to noise + CAL.
	Signals []Signal
	// Internal are signals that the instrument makes itself.
	Internal []Signal
	// CalSignalOn routes the internal 300 MHz CAL OUT to the input (as during
	// CAL AMPTD / a boxed analyzer with the cal cable connected).
	CalSignalOn bool
	// CombOn puts the comb generator's lines on the input.
	CombOn bool
	// RBWHz is the resolution bandwidth — sets the noise floor (narrower → lower)
	// and the displayed peak width.
	RBWHz float64
	// Shape is the resolution filter's response in dB, or nil for the usual one.
	Shape func(offsetHz, rbw float64) float64
}

// Tones returns the frequencies of the signals near f. All but those of the comb
// generator count as near; of these it is the nearest.
func (s *SpectrumModel) Tones(f float64) []float64 {
	var hz []float64
	for sig := range s.Near(f) {
		hz = append(hz, sig.Hz)
	}
	return hz
}

// Near yields the signals near f, see Tones, and each one's image below 0 Hz: tuned there,
// the first LO is below the IF and the mixer's sum product takes its place.
func (s *SpectrumModel) Near(f float64) iter.Seq[Signal] {
	lists := [][]Signal{s.Internal, s.Signals}
	if s.CalSignalOn {
		lists = append(lists, calSignals)
	}
	return func(yield func(Signal) bool) {
		if s.CombOn && !yield(combLine(f)) {
			return
		}
		for _, list := range lists {
			for _, sig := range list {
				if !yield(sig) || sig.Hz > 0 && !yield(Signal{-sig.Hz, sig.DBm}) {
					return
				}
			}
		}
	}
}

// Signal is an injected CW tone.
type Signal struct {
	Hz  float64
	DBm float64
}

// LevelDBm returns the input level at frequency f: a power-sum of the noise
// floor and every signal shaped by the RBW response (a simple Gaussian-ish
// resolution filter centred on each tone).
func (s *SpectrumModel) LevelDBm(f float64) float64 {
	rbw := s.RBWHz
	if rbw <= 0 {
		rbw = 1e6
	}
	// noise floor lowers ~10 dB per decade of RBW reduction from 1 MHz.
	response := s.Shape
	if response == nil {
		response = FilterDB
	}
	powmW := dbmToMW(noiseFloorDBm + 10*math.Log10(rbw/1e6))
	for sig := range s.Near(f) {
		if atten := response(f-sig.Hz, rbw); atten >= -120 {
			powmW += dbmToMW(sig.DBm + atten)
		}
	}
	return mwToDBm(powmW)
}

// FilterDB is the resolution filter's response off its centre: -3 dB at half the
// bandwidth, then a Gaussian skirt.
func FilterDB(offsetHz, rbw float64) float64 {
	df := offsetHz / (rbw / 2)
	return -3 * df * df
}

// Strongest returns the frequency of the signal that the resolution filter passes
// at the highest level when tuned to f. ok is false if all are below the noise.
func (s *SpectrumModel) Strongest(f float64) (hz float64, ok bool) {
	best := noiseFloorDBm + 10*math.Log10(s.RBWHz/1e6)
	for sig := range s.Near(f) {
		if level := sig.DBm + FilterDB(f-sig.Hz, s.RBWHz); level > best {
			best, hz, ok = level, sig.Hz, true
		}
	}
	return hz, ok
}

// logRangeDB is the height of the screen on the 10 dB per division scale.
const logRangeDB = 80

// Detector converts the level at the detector to a height on the screen.
type Detector struct {
	RefLevelDBm float64 // level that reaches the top of the screen
	Linear      bool    // height follows voltage; otherwise decibels

	Offset  float64 // voltage added ahead of the log amplifier, 1 being the top of the screen
	ShiftDB float64 // how far the log amplifier's reading is moved up

	// LogErrorDB is how far the log amplifier reads low, for each logErrorStepDB
	// up the screen from the bottom. Nil means it is exact.
	LogErrorDB []float64
}

const logErrorStepDB = 0.64

// logError returns the log amplifier's error where it reads dB above the bottom
// of the screen. The entries apply to the middle of each step.
func (d *Detector) logError(dB float64) float64 {
	last := len(d.LogErrorDB) - 1
	if last < 0 {
		return 0
	}
	x := min(max(dB/logErrorStepDB-0.5, 0), float64(last))
	i := int(x)
	if i == last {
		return d.LogErrorDB[last]
	}
	return d.LogErrorDB[i] + (x-float64(i))*(d.LogErrorDB[i+1]-d.LogErrorDB[i])
}

// logReading returns what the log amplifier reads for a level, both in dB above
// the bottom of the screen: the reading plus its error is the level.
func (d *Detector) logReading(level float64) float64 {
	reading := level
	if len(d.LogErrorDB) > 0 {
		for range 20 { // converges, as the error changes slower than the level
			reading = level - d.logError(reading)
		}
	}
	return reading
}

// Height returns how high a level shows: 0 is the bottom of the screen and 1 the
// reference level, above which it goes on.
func (d *Detector) Height(levelDBm float64) float64 {
	volts := math.Pow(10, (levelDBm-d.RefLevelDBm)/20) + d.Offset
	if d.Linear {
		return max(volts, 0)
	}
	above := 20*math.Log10(max(volts, 1e-9)) + d.ShiftDB
	return max(d.logReading(above+logRangeDB)/logRangeDB, 0)
}

// MU returns the height in the firmware's measurement units, 0 to 8000.
func (d *Detector) MU(levelDBm float64) int {
	return int(math.Round(min(d.Height(levelDBm), 1) * 8000))
}

// dbmToMW / mwToDBm power conversions.
func dbmToMW(dbm float64) float64 { return math.Pow(10, dbm/10) }
func mwToDBm(mw float64) float64 {
	if mw <= 0 {
		return -200
	}
	return 10 * math.Log10(mw)
}

func clampDAC(v int) int {
	if v < 0 {
		return 0
	}
	if v > dacMax {
		return dacMax
	}
	return v
}
