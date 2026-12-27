package sdr

import (
	"math"
	"math/bits"
	"math/cmplx"
)

const (
	// Bins is the number of points in a spectrum.
	Bins = 4096
	// maxTransforms limits the work for one spectrum.
	maxTransforms = 8
	// Spectra hold a level in each byte: LowestDB is 0 and each step StepDB.
	LowestDB = -127.5
	StepDB   = 0.5
)

// analyser calculates spectra.
type analyser struct {
	window [Bins]float32
	turn   [Bins / 2]complex64
	order  [Bins]uint16
	work   [Bins]complex64
	power  [Bins]float64
}

func newAnalyser() *analyser {
	a := &analyser{}
	sum := 0.0
	var w [Bins]float64
	for i := range w { // Blackman-Harris
		x := 2 * math.Pi * float64(i) / Bins
		w[i] = 0.35875 - 0.48829*math.Cos(x) + 0.14128*math.Cos(2*x) - 0.01168*math.Cos(3*x)
		sum += w[i]
	}
	for i := range w {
		a.window[i] = float32(w[i] / sum) // a full-scale tone comes out as 1
		a.order[i] = bits.Reverse16(uint16(i)) >> (16 - bits.Len(Bins-1))
	}
	for i := range a.turn {
		a.turn[i] = complex64(cmplx.Rect(1, -2*math.Pi*float64(i)/Bins))
	}
	return a
}

// levels returns the average spectrum of x, from the lowest frequency to the
// highest. It needs at least Bins samples.
func (a *analyser) levels(x []complex64) []byte {
	clear(a.power[:])
	count := min(len(x)/Bins, maxTransforms)
	if count == 0 {
		return nil
	}
	for n := range count {
		part := x[n*(len(x)/count):]
		for i, from := range a.order {
			w := a.window[from]
			a.work[i] = complex(real(part[from])*w, imag(part[from])*w)
		}
		a.transform()
		for i, v := range a.work {
			a.power[i] += float64(real(v)*real(v) + imag(v)*imag(v))
		}
	}
	out := make([]byte, Bins)
	for i := range out {
		dB := toDB(a.power[(i+Bins/2)%Bins] / float64(count))
		out[i] = byte(math.Round(min(max((dB-LowestDB)/StepDB, 0), 255)))
	}
	return out
}

// transform is a fast Fourier transform of work, which is in bit-reversed order.
func (a *analyser) transform() {
	for size := 2; size <= Bins; size *= 2 {
		half, stride := size/2, Bins/size
		for start := 0; start < Bins; start += size {
			lo := a.work[start : start+half]
			hi := a.work[start+half : start+size]
			for i := range lo {
				t := a.turn[i*stride]
				h := hi[i]
				v := complex(real(h)*real(t)-imag(h)*imag(t), real(h)*imag(t)+imag(h)*real(t))
				lo[i], hi[i] = lo[i]+v, lo[i]-v
			}
		}
	}
}

// toDB converts a power to decibels; none at all becomes -200.
func toDB(power float64) float64 { return 10 * math.Log10(max(power, 1e-20)) }
