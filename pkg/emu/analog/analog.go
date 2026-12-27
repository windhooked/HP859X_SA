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

import "math"

// Constants from the service guide (8593E, band 0).
const (
	calSignalHz   = 300e6 // internal CAL OUT
	calSignalDBm  = -20.0 // CAL OUT level
	noiseFloorDBm = -90.0 // displayed thermal noise floor (band 0, ~RBW-dependent)
)

// SpectrumModel is the frequency-domain "input": the thermal noise floor plus
// the internal 300 MHz CAL signal plus any injected signals. LevelDBm(f)
// returns the input power (dBm) the analyzer would see at frequency f.
type SpectrumModel struct {
	// Injected test signals (Hz → dBm), in addition to noise + CAL.
	Signals []Signal
	// CalSignalOn routes the internal 300 MHz CAL OUT to the input (as during
	// CAL AMPTD / a boxed analyzer with the cal cable connected).
	CalSignalOn bool
	// RBWHz is the resolution bandwidth — sets the noise floor (narrower → lower)
	// and the displayed peak width.
	RBWHz float64
}

// Tones returns the frequencies of every signal present.
func (s *SpectrumModel) Tones() []float64 {
	var f []float64
	if s.CalSignalOn {
		f = append(f, calSignalHz)
	}
	for _, sig := range s.Signals {
		f = append(f, sig.Hz)
	}
	return f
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
	noise := noiseFloorDBm + 10*math.Log10(rbw/1e6)
	powmW := dbmToMW(noise)
	add := func(sigHz, sigDBm float64) {
		// resolution-filter shape: -3 dB at ±RBW/2, rolls off beyond.
		df := (f - sigHz) / (rbw / 2)
		atten := -3.0 * df * df // dB; ≈Gaussian skirt near the peak
		if atten < -120 {
			return
		}
		powmW += dbmToMW(sigDBm + atten)
	}
	if s.CalSignalOn {
		add(calSignalHz, calSignalDBm)
	}
	for _, sig := range s.Signals {
		add(sig.Hz, sig.DBm)
	}
	return mwToDBm(powmW)
}

// logRangeDB is the height of the screen on the 10 dB per division scale.
const logRangeDB = 80

// Detector converts the level at the detector to a height on the screen.
type Detector struct {
	RefLevelDBm float64 // level that reaches the top of the screen
	Linear      bool    // height follows voltage; otherwise decibels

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
// reference level. A level above the reference is clipped.
func (d *Detector) Height(levelDBm float64) float64 {
	above := levelDBm - d.RefLevelDBm
	var h float64
	if d.Linear {
		h = math.Pow(10, above/20)
	} else {
		h = d.logReading(above+logRangeDB) / logRangeDB
	}
	return min(max(h, 0), 1)
}

// MU returns the height in the firmware's measurement units, 0 to 8000.
func (d *Detector) MU(levelDBm float64) int { return int(math.Round(d.Height(levelDBm) * 8000)) }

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
