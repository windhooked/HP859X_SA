package radio

import (
	"math"
	"math/cmplx"

	"github.com/windhooked/HP859X_SA/pkg/sdr"
)

// Digital makes a transmission carry data, which is random.
type Digital struct {
	sdr.Digital
	DeviationHz float64 // of the outer symbols of FSK
}

const (
	pulseReach = 10  // symbols on each side
	pulseSteps = 512 // for each symbol
	// knotsPerSymbol is how often a digital signal is computed; it is interpolated
	// in between.
	knotsPerSymbol = 32
)

// pulse returns the table of a symbol's shape, from its middle.
func (r *Receiver) pulse(d Digital) []float64 {
	if !d.Modulation.Linear() {
		return nil
	}
	p := r.pulses[d.RollOff]
	if p == nil {
		p = make([]float64, pulseReach*pulseSteps+1)
		for i := range p {
			p[i] = sdr.RootRaisedCosine(float64(i)/pulseSteps, d.RollOff)
		}
		r.pulses[d.RollOff] = p
	}
	return p
}

// symbol returns a random number below n that belongs to symbol k of the signal.
func (x *received) symbol(k int64, n int) int {
	h := uint64(k)*0x9E3779B97F4A7C15 + math.Float64bits(x.Hz)
	h = (h ^ h>>30) * 0xBF58476D1CE4E5B9
	h = (h ^ h>>27) * 0x94D049BB133111EB
	return int((h ^ h>>31) >> 32 * uint64(n) >> 32)
}

// data is modulation for a digital signal.
func (x *received) data(t float64) (v complex128, deviation float64) {
	at := t * x.Digital.SymbolRate
	k := int64(math.Floor(at))
	if x.levels != nil {
		level := x.levels[x.symbol(k, len(x.levels))]
		if x.Digital.Modulation == sdr.OOK {
			return complex((level+1)/2, 0), 0
		}
		return 1, level * x.Digital.DeviationHz
	}
	first := k - pulseReach + 1
	if x.first != first || x.near == nil {
		x.first, x.near = first, x.near[:0]
		for i := first; i <= k+pulseReach; i++ {
			s := x.points[x.symbol(i, len(x.points))]
			if x.Digital.Modulation == sdr.Pi4PSK {
				s *= cmplx.Rect(1, math.Pi/4*float64(i%8))
			}
			x.near = append(x.near, s)
		}
	}
	for i, s := range x.near {
		p := x.pulse[int(math.Abs(at-float64(first+int64(i)))*pulseSteps+0.5)]
		v += complex(real(s)*p, imag(s)*p)
	}
	return v, 0
}
