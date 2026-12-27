package device

import "github.com/windhooked/HP859X_SA/pkg/emu/analog"

// Unit holds what differs between instruments: the constants and errors that
// calibration measures and the firmware then allows for.
type Unit struct {
	Tuning      analog.TuneConstants
	Preselector analog.PreselectorConstants
	Bandwidths  BandwidthTable
	NarrowBand  NarrowBandTrims

	// GainDAC is the third converter gain DAC setting that gives the nominal
	// gain, for each band.
	GainDAC [Bands]int

	// MixerBias is the bias DAC setting that gives the high band mixer its lowest
	// loss in each band. Band 0 has a mixer of its own, without bias.
	MixerBias [Bands]int

	// Gain describes how far the gain falls short of nominal.
	Gain GainErrors
	// Flatness is the loss ahead of the IF in each band. It may be shorter than
	// Bands.
	Flatness []FlatnessTable
	// LogDB is the log amplifier's error; see analog.Detector. The firmware does
	// not apply it to the narrow bandwidth card.
	LogDB []float64
	// PeakOffset is how much too high the peak detector reads, as a share of the
	// screen height.
	PeakOffset float64
}

// Bands is the number of frequency bands: 0-2.9 GHz, then one for each LO harmonic.
const Bands = 5

// GainErrors holds the loss of gain, in dB, that comes with each setting. The
// firmware adds up the ones in use at ROM 0x7F18.
type GainErrors struct {
	Attenuator [8]float64      // input attenuator, 10 dB steps
	StepGain   [10]float64     // positions in stepGainCodes
	CalAtten   [5]float64      // calibration attenuator sections of 1, 2, 4, 8 and 16 dB
	Band       [Bands]float64  // frequency band
	LC         map[int]float64 // LC bandwidth filters, by DAC setting; the nearest applies
	Crystal    map[int]float64 // crystal bandwidth filters, likewise
	NarrowBand float64         // narrow bandwidth card, in place of Band and the filters
}

// stepGainCodes are the step gain settings the firmware uses (ROM 0x7734).
var stepGainCodes = [10]int{0x00, 0x01, 0x02, 0x03, 0x06, 0x07, 0x0F, 0x1F, 0x2F, 0x3F}

// FlatnessTable is the loss at evenly spaced frequencies.
type FlatnessTable struct {
	StartHz, StepHz float64
	LossDB          []float64
}

// At returns the loss at a frequency, in dB. Beyond the table it is that of the
// nearest end.
func (t *FlatnessTable) At(hz float64) float64 {
	last := len(t.LossDB) - 1
	if last < 0 {
		return 0
	}
	x := min(max((hz-t.StartHz)/t.StepHz, 0), float64(last))
	i := min(int(x), max(last-1, 0))
	if i == last {
		return t.LossDB[i]
	}
	return t.LossDB[i] + (x-float64(i))*(t.LossDB[i+1]-t.LossDB[i])
}

// DefaultMixerBias is where INITMXRDATA sets the bias of each band (ROM 0x42E32).
var DefaultMixerBias = [Bands]int{0, 1600, 20, 1300, 520}

// mixerBiasRange is how far from the best bias the mixer loses mixerBiasLossDB
// more, an estimate: half of what CAL MXR searches (ROM 0x46A96).
var mixerBiasRange = [Bands]float64{1, 1000, 200, 700, 450}

const (
	mixerBiasLossDB    = 10
	mixerBiasMaxLossDB = 30
)

// DefaultUnit is an instrument that matches the firmware's uncalibrated defaults.
func DefaultUnit() Unit {
	const dac = 0x82
	return Unit{
		Tuning:      analog.DefaultTuneConstants(),
		Preselector: analog.DefaultPreselectorConstants(),
		Bandwidths:  DefaultBandwidths(),
		NarrowBand:  DefaultNarrowBandTrims(),
		GainDAC:     [Bands]int{dac, dac, dac, dac, dac},
		MixerBias:   DefaultMixerBias,
	}
}

// SetUnit makes the analog hardware behave as the given instrument.
func (m *HP8593AMMIO) SetUnit(u Unit) {
	m.unit, m.NBW.trims = u, u.NarrowBand
	m.updateReceiver()
}

// band returns the number of the band in use.
func (m *HP8593AMMIO) band() int {
	if t := &m.Sweep.Tune; t.HighBand {
		return min(int(t.Harmonic()), Bands-1)
	}
	return 0
}

// mixerLossDB returns what the high band mixer loses with its present bias.
func (m *HP8593AMMIO) mixerLossDB() float64 {
	band := m.band()
	if band == 0 {
		return 0
	}
	off := float64(m.reg(regAtten)&mixerBias-m.unit.MixerBias[band]) / mixerBiasRange[band]
	return min(mixerBiasLossDB*off*off, mixerBiasMaxLossDB)
}

// gainErrorDB returns how far the gain falls short with the present settings.
func (m *HP8593AMMIO) gainErrorDB() float64 {
	e, gain := &m.unit.Gain, m.reg(regIFGain)
	sum := e.Attenuator[int(m.RFAttenDB())/10]
	for i, code := range stepGainCodes {
		if gain>>8&0x3F == code {
			sum += e.StepGain[i]
		}
	}
	for i, dB := range e.CalAtten {
		if m.reg(regCalAtten)>>(8+i)&1 != 0 {
			sum += dB
		}
	}
	if _, ok := m.NBW.RBW(); ok {
		return sum + e.NarrowBand
	}
	sum += e.Band[m.band()]
	if gain&ifLCFilters != 0 {
		return sum + nearest(e.LC, m.reg(regBandwidth)>>8)
	}
	return sum + nearest(e.Crystal, m.reg(regBandwidth)&0xFF)
}

// nearest returns the entry whose key is closest to dac, or 0 if there is none.
func nearest(errors map[int]float64, dac int) float64 {
	best := -1
	for key := range errors {
		off, bestOff := max(key-dac, dac-key), max(best-dac, dac-best)
		if best < 0 || off < bestOff || off == bestOff && key < best {
			best = key
		}
	}
	return errors[best]
}
