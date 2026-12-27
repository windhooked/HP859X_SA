package device

import (
	"math"

	"github.com/windhooked/HP859X_SA/pkg/emu/analog"
	"github.com/windhooked/HP859X_SA/pkg/emu/bus"
)

// Analog control registers. The firmware commits them at ROM 0x7AC8 (tuning and
// attenuator), 0x80A0 (gain) and 0x1F6AC (span).
const (
	regFM        = 0x700
	regFine      = 0x702
	regCoarse    = 0x704
	regYTFSpan   = 0x706
	regSpan      = 0x708
	regYTFCoarse = 0x70C
	regYTFFine   = 0x70E
	regBandwidth = 0x710 // bits 8-15 LC filter DAC, bits 0-7 crystal filter DAC
	regIFGain    = 0x712
	regAtten     = 0x714 // bits 0-11 mixer bias DAC, 12-14 input attenuator, bit 15 comb generator
	regSweep     = 0x716
	regCalAtten  = 0x718 // bits 8-12 calibration attenuator
)

const (
	combOff     = 0x8000 // in regAtten
	mixerBias   = 0x0FFF // in regAtten
	ifLinear    = 0x8000 // linear detector instead of the log amplifier
	ifLCFilters = 0x4000 // LC bandwidth filters instead of crystal
	sweepLowRF  = 0x8000 // 0-2.9 GHz path
	rampOn      = 0x0080 // clear to take the ramp back to its start
	rampRange   = 0x0240 // speed ranges, see rampSeconds
	fineToFM    = 0x8000 // in 0xFFF718
	a7FMHigh    = 0x20   // A7 register 6
)

// stepGainDB is the gain switched by bits 8-13 of 0xFFF712 (table at ROM 0x7734).
var stepGainDB = [6]float64{10, 20, 20, 10, 10, 20}

// GainDACLow is the third converter gain DAC setting (bits 0-7 of 0xFFF712) that
// the firmware uses for 10 dB less than the nominal gain.
const (
	GainDACLow   = 0x70
	gainDACLowDB = 10
)

// highMixLossDB is the extra mixer loss from the third LO harmonic up, which the
// firmware makes good with a step of gain.
const highMixLossDB = 10

// feedthroughDBm is the level of the first LO that leaks through the mixer and
// shows as a signal at 0 Hz. It is an estimate; CAL FREQ needs it to be stronger
// than CAL OUT with 10 dB of attenuation (ROM 0x4602A).
const feedthroughDBm = -20

// The reference level is 0 dBm with 10 dB of input attenuation, no step gain and
// the calibration attenuator at 10 dB.
const (
	nominalAttenDB    = 10
	nominalCalAttenDB = 10
)

// FilterPoint is one calibrated setting of a bandwidth DAC.
type FilterPoint struct {
	DAC int
	Hz  float64
}

// BandwidthTable holds the settings of the two filter types, widest first or
// narrowest first.
type BandwidthTable struct{ LC, Crystal []FilterPoint }

// DefaultBandwidths are the DAC values the firmware assumes before calibration.
func DefaultBandwidths() BandwidthTable {
	return BandwidthTable{
		LC:      []FilterPoint{{42, 100e3}, {96, 300e3}, {165, 1e6}, {218, 3e6}, {240, 5e6}},
		Crystal: []FilterPoint{{34, 30e3}, {91, 10e3}, {158, 3e3}, {214, 1e3}},
	}
}

// bandwidth interpolates the filter width for a DAC setting.
func bandwidth(points []FilterPoint, dac int) float64 {
	i := 1
	for i < len(points)-1 && dac > points[i].DAC {
		i++
	}
	a, b := points[i-1], points[i]
	t := float64(dac-a.DAC) / float64(b.DAC-a.DAC)
	return a.Hz * math.Pow(b.Hz/a.Hz, t)
}

func (m *HP8593AMMIO) reg(offset uint32) int { return int(beRead(m.b[:], offset, bus.Word)) }

// updateReceiver sets up the sweep model from the analog control registers.
func (m *HP8593AMMIO) updateReceiver() {
	s, gain := m.Sweep, m.reg(regIFGain)
	s.Tune = m.tuning()
	s.TuneActive = m.reg(regCoarse) != 0

	if gain&ifLCFilters != 0 {
		s.Spectrum.RBWHz = bandwidth(m.unit.Bandwidths.LC, m.reg(regBandwidth)>>8)
	} else {
		s.Spectrum.RBWHz = bandwidth(m.unit.Bandwidths.Crystal, m.reg(regBandwidth)&0xFF)
	}

	s.Spectrum.CombOn = m.combCable && m.reg(regAtten)&combOff == 0
	s.LossDB = m.RFAttenDB()
	if s.Tune.Harmonic() >= 3 {
		s.LossDB += highMixLossDB
	}
	s.MixerLossDB = m.mixerLossDB()
	// The leak is behind the attenuator, so attenuation makes it look stronger.
	s.Spectrum.Internal = []analog.Signal{{Hz: 0, DBm: feedthroughDBm + s.LossDB}}
	ref := s.LossDB - nominalAttenDB
	for i, dB := range stepGainDB {
		if gain>>(8+i)&1 != 0 {
			ref -= dB
		}
	}
	ref -= m.NBW.GainDB()
	nominal := m.unit.GainDAC[m.band()]
	ref -= gainDACLowDB * float64(gain&0xFF-nominal) / float64(nominal-GainDACLow)
	ref += float64(m.reg(regCalAtten)>>8&0x1F) - nominalCalAttenDB
	ref += m.gainErrorDB()
	s.Detector = analog.Detector{RefLevelDBm: ref, Linear: gain&ifLinear != 0}
	s.Detector.Offset, s.Detector.ShiftDB = m.NBW.detector()
	if _, ok := m.NBW.RBW(); !ok {
		s.Detector.LogErrorDB = m.unit.LogDB
	}

	s.Flatness = nil
	if band := m.band(); band < len(m.unit.Flatness) {
		s.Flatness = &m.unit.Flatness[band]
	}
	s.PeakOffset = m.unit.PeakOffset
}

// ConnectComb moves the cable at the input from CAL OUT, where it is at first, to
// the comb generator's COMB OUT, or back. CAL YTF needs it there; CAL FREQ and CAL
// AMP need CAL OUT, and CAL FREQ checks that the comb is not connected.
func (m *HP8593AMMIO) ConnectComb(on bool) {
	m.combCable = on
	m.Sweep.Spectrum.CalSignalOn = !on
	m.updateReceiver()
}

// CombConnected reports whether the cable is on COMB OUT; see ConnectComb.
func (m *HP8593AMMIO) CombConnected() bool { return m.combCable }

// tuning reads the first LO's settings.
func (m *HP8593AMMIO) tuning() analog.FrequencyModel {
	return analog.FrequencyModel{
		CoarseDAC: m.reg(regCoarse) & 0xFFF,
		FineDAC:   m.reg(regFine) & 0xFFF,
		FMDAC:     m.reg(regFM) & 0xFFF,
		SpanDAC:   m.reg(regSpan) & 0xFFF,
		SpanRange: m.reg(regSweep) & 0xF,
		FineToFM:  m.reg(regCalAtten)&fineToFM != 0,
		FMHigh:    m.a7bus.regs[6]&a7FMHigh != 0,
		HighBand:  m.reg(regSweep)&sweepLowRF == 0,
		Preselector: analog.Preselector{
			Coarse:    m.reg(regYTFCoarse) & 0xFFF,
			Fine:      m.reg(regYTFFine) & 0xFFF,
			SpanDAC:   m.reg(regYTFSpan) & 0xFFF,
			SpanRange: m.reg(regSweep) >> 4 & 3,
			Constants: m.unit.Preselector,
		},
		Constants: m.unit.Tuning,
	}
}

// lastIFHz is the frequency of the last IF.
const lastIFHz = 21.4e6

// rampHz returns how far the ramp has moved the tuned input frequency from the
// centre of the sweep. The firmware clears the span DAC to tune, and stops the
// ramp at the marker, with a speed of 0, to count the signal there (ROM 0x40C2,
// 0x23520).
func (m *HP8593AMMIO) rampHz() float64 {
	s, sweep := m.Sweep, m.reg(regSweep)
	start, stop := s.window()
	if start == stop {
		return 0
	}
	point, _ := s.segment()
	if sweep&rampOn != 0 && s.PosFunc != nil {
		if next, ok := s.PosFunc(); ok {
			point = max(point, next-1)
		}
	}
	return s.freqAt(point) - (start+stop)/2
}

// loHz returns the first LO's frequency now.
func (m *HP8593AMMIO) loHz() float64 {
	t := m.tuning()
	return t.YTOHz() + m.rampHz()/t.Harmonic()
}

// ifHz returns the frequency of the strongest signal in the last IF. Tuning above
// a signal raises it. With no signal the noise averages to the middle.
func (m *HP8593AMMIO) ifHz() float64 {
	t := m.tuning()
	tuned := t.TunedHz() + m.rampHz()
	spectrum := m.Sweep.Spectrum
	spectrum.RBWHz = m.Sweep.rbw()
	if hz, ok := spectrum.Strongest(tuned); ok {
		return lastIFHz + tuned - hz
	}
	return lastIFHz
}

// RFAttenDB returns the input attenuation. The control lines are active low.
func (m *HP8593AMMIO) RFAttenDB() float64 { return float64(7-(m.reg(regAtten)>>12&7)) * 10 }
