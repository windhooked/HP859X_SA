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
	regSpan      = 0x708
	regYTFCoarse = 0x70C
	regYTFFine   = 0x70E
	regBandwidth = 0x710 // bits 8-15 LC filter DAC, bits 0-7 crystal filter DAC
	regIFGain    = 0x712
	regAtten     = 0x714 // bits 12-14 input attenuator
	regSweep     = 0x716
	regCalAtten  = 0x718 // bits 8-12 calibration attenuator
)

const (
	ifLinear    = 0x8000 // linear detector instead of the log amplifier
	ifLCFilters = 0x4000 // LC bandwidth filters instead of crystal
	sweepLowRF  = 0x8000 // 0-2.9 GHz path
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

// Unit holds what differs between instruments: the constants that calibration
// measures and the firmware then allows for.
type Unit struct {
	Tuning     analog.TuneConstants
	Bandwidths BandwidthTable
	GainDAC    int // third converter gain DAC setting that gives the nominal gain
}

// DefaultUnit is an instrument that matches the firmware's uncalibrated defaults.
func DefaultUnit() Unit {
	return Unit{Tuning: analog.DefaultTuneConstants(), Bandwidths: DefaultBandwidths(), GainDAC: 0x82}
}

// SetUnit makes the analog hardware behave as the given instrument.
func (m *HP8593AMMIO) SetUnit(u Unit) {
	m.unit = u
	m.updateReceiver()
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

	s.LossDB = m.RFAttenDB()
	if s.Tune.Harmonic() >= 3 {
		s.LossDB += highMixLossDB
	}
	ref := s.LossDB - nominalAttenDB
	for i, dB := range stepGainDB {
		if gain>>(8+i)&1 != 0 {
			ref -= dB
		}
	}
	ref -= m.NBW.GainDB()
	ref -= gainDACLowDB * float64(gain&0xFF-m.unit.GainDAC) / float64(m.unit.GainDAC-GainDACLow)
	ref += float64(m.reg(regCalAtten)>>8&0x1F) - nominalCalAttenDB
	s.Detector = analog.Detector{RefLevelDBm: ref, Linear: gain&ifLinear != 0}
}

// tuning reads the first LO's settings.
func (m *HP8593AMMIO) tuning() analog.FrequencyModel {
	return analog.FrequencyModel{
		CoarseDAC:     m.reg(regCoarse) & 0xFFF,
		FineDAC:       m.reg(regFine) & 0xFFF,
		FMDAC:         m.reg(regFM) & 0xFFF,
		SpanDAC:       m.reg(regSpan) & 0xFFF,
		SpanRange:     m.reg(regSweep) & 0xF,
		FineToFM:      m.reg(regCalAtten)&fineToFM != 0,
		FMHigh:        m.a7bus.regs[6]&a7FMHigh != 0,
		HighBand:      m.reg(regSweep)&sweepLowRF == 0,
		PreselectorHz: analog.PreselectorHz(m.reg(regYTFCoarse)&0xFFF, m.reg(regYTFFine)&0xFFF),
		Constants:     m.unit.Tuning,
	}
}

// RFAttenDB returns the input attenuation. The control lines are active low.
func (m *HP8593AMMIO) RFAttenDB() float64 { return float64(7-(m.reg(regAtten)>>12&7)) * 10 }
