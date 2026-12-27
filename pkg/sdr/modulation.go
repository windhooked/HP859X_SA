package sdr

import (
	"fmt"
	"math"
	"math/cmplx"
)

// Modulation says how symbols are carried.
type Modulation string

const (
	BPSK   Modulation = "BPSK"
	QPSK   Modulation = "QPSK"
	Pi4PSK Modulation = "PI4" // pi/4-DQPSK: QPSK, turned 45 degrees more with each symbol
	PSK8   Modulation = "8PSK"
	QAM16  Modulation = "16QAM"
	QAM64  Modulation = "64QAM"
	FSK2   Modulation = "2FSK"
	FSK4   Modulation = "4FSK"
	OOK    Modulation = "OOK" // on-off keying
)

// Modulations lists them all.
var Modulations = []Modulation{BPSK, QPSK, Pi4PSK, PSK8, QAM16, QAM64, FSK2, FSK4, OOK}

// Linear reports whether the symbols are points in a plane. Those of the others are
// frequencies or levels.
func (m Modulation) Linear() bool { return m.Points() != nil }

// Points returns the places of the symbols; their average power is 1.
func (m Modulation) Points() []complex128 {
	switch m {
	case BPSK:
		return ring(2, 0)
	case QPSK, Pi4PSK:
		return ring(4, math.Pi/4)
	case PSK8:
		return ring(8, 0)
	case QAM16:
		return grid(4)
	case QAM64:
		return grid(8)
	}
	return nil
}

func ring(n int, first float64) []complex128 {
	var p []complex128
	for i := range n {
		p = append(p, cmplx.Rect(1, first+2*math.Pi*float64(i)/float64(n)))
	}
	return p
}

func grid(side int) []complex128 {
	var p []complex128
	power := 0.0
	for i := range side {
		for q := range side {
			v := complex(float64(2*i-side+1), float64(2*q-side+1))
			power += real(v)*real(v) + imag(v)*imag(v)
			p = append(p, v)
		}
	}
	scale := complex(1/math.Sqrt(power/float64(len(p))), 0)
	for i := range p {
		p[i] *= scale
	}
	return p
}

// Levels returns the places of the symbols of FSK and OOK, the outer ones at -1 and 1.
func (m Modulation) Levels() []float64 {
	switch m {
	case FSK2, OOK:
		return []float64{-1, 1}
	case FSK4:
		return []float64{-1, -1. / 3, 1. / 3, 1}
	}
	return nil
}

// reach is how far a symbol can move before it is taken for another.
func (m Modulation) reach() float64 {
	switch m {
	case BPSK, FSK2, OOK:
		return 1
	case QPSK, Pi4PSK:
		return math.Sqrt2 / 2
	case PSK8:
		return math.Sin(math.Pi / 8)
	case QAM16:
		return 1 / math.Sqrt(10)
	case QAM64:
		return 1 / math.Sqrt(42)
	}
	return 1. / 3
}

// Digital describes a digital signal.
type Digital struct {
	Modulation Modulation
	SymbolRate float64 // per second
	RollOff    float64 // of the root raised cosine filter, linear modulations only
	WidthHz    float64 // of the channel, the others only
}

// Limits of what can be measured.
const (
	MinSymbolRate = 300
	MinRollOff    = 0.1
	MaxRollOff    = 1
	// samplesPerSymbol are needed at least: in a linear modulation, and in others.
	linearSamples = 2.5
	levelSamples  = 8
)

// Check returns an error if the signal cannot be measured at a sample rate.
func (d Digital) Check(rate int) error {
	most := float64(rate) / linearSamples
	switch {
	case d.Modulation.Linear():
		if !(d.RollOff >= MinRollOff && d.RollOff <= MaxRollOff) {
			return fmt.Errorf("the roll-off must be from %g to %g", MinRollOff, float64(MaxRollOff))
		}
	case d.Modulation.Levels() != nil:
		most = float64(rate) / levelSamples
		if !(d.WidthHz >= d.SymbolRate && d.WidthHz <= 0.9*float64(rate)) {
			return fmt.Errorf("the channel width must be from the symbol rate to %g kHz", 0.9*float64(rate)/1e3)
		}
	default:
		return fmt.Errorf("unknown modulation %q", d.Modulation)
	}
	if !(d.SymbolRate >= MinSymbolRate && d.SymbolRate <= most) {
		return fmt.Errorf("the symbol rate must be from %d to %.0f per second at this width of the band", MinSymbolRate, most)
	}
	return nil
}

// Width returns how wide the channel is.
func (d Digital) Width() float64 {
	if d.Modulation.Linear() {
		return d.SymbolRate * (1 + d.RollOff)
	}
	return d.WidthHz
}

// RootRaisedCosine is the usual pulse of linear modulations, t symbols from its
// middle. Filtered with itself it is 0 at every other symbol. Its energy is 1.
func RootRaisedCosine(t, rollOff float64) float64 {
	a := rollOff
	x := 4 * a * t
	switch {
	case math.Abs(t) < 1e-9:
		return 1 + a*(4/math.Pi-1)
	case math.Abs(math.Abs(x)-1) < 1e-6:
		sin, cos := math.Sincos(math.Pi / (4 * a))
		return a / math.Sqrt2 * ((1+2/math.Pi)*sin + (1-2/math.Pi)*cos)
	}
	return (math.Sin(math.Pi*t*(1-a)) + x*math.Cos(math.Pi*t*(1+a))) / (math.Pi * t * (1 - x*x))
}
