package sdr

import "math"

// stopbandDB is how far the filters push down what they should not pass. The
// receiver's 8 bits do not deserve more.
const stopbandDB = 70

// lowPass returns the taps of a low-pass filter that passes up to pass and stops
// from stop, for the sample rate. Its gain is 1. The number of taps is odd.
func lowPass(rate, pass, stop float64) []float32 {
	n := int((stopbandDB-8)/(2.285*2*math.Pi*(stop-pass)/rate)) | 1
	cut := (pass + stop) / rate // twice the middle, in cycles per sample
	beta := 0.1102 * (stopbandDB - 8.7)
	taps := make([]float64, n)
	sum, middle := 0.0, float64(n-1)/2
	for i := range taps {
		x := float64(i) - middle
		v := cut
		if x != 0 {
			v = math.Sin(math.Pi*cut*x) / (math.Pi * x)
		}
		if middle > 0 {
			v *= bessel0(beta * math.Sqrt(1-x*x/(middle*middle)))
		}
		taps[i] = v
		sum += v
	}
	out := make([]float32, n)
	for i, v := range taps {
		out[i] = float32(v / sum)
	}
	return out
}

// bessel0 is the modified Bessel function that shapes a Kaiser window.
func bessel0(x float64) float64 {
	sum, term := 1.0, 1.0
	for k := 1.0; term > 1e-12*sum; k++ {
		term *= (x / 2 / k) * (x / 2 / k)
		sum += term
	}
	return sum
}

// fir filters a stream and keeps one of every factor samples.
type fir struct {
	taps   []float32 // symmetric, an odd number
	factor int
	buf    []complex64 // input not used up yet
	out    []complex64
}

func newFIR(taps []float32, factor int) *fir {
	return &fir{taps: taps, factor: factor, buf: make([]complex64, len(taps)-1)}
}

// run filters the next part of the stream. The result is valid until the next call.
func (f *fir) run(in []complex64) []complex64 {
	f.buf = append(f.buf, in...)
	f.out = f.out[:0]
	n, half := len(f.taps), len(f.taps)/2
	taps, at := f.taps[:half], 0
	for ; at+n <= len(f.buf); at += f.factor {
		x := f.buf[at : at+n]
		var re, im float32
		for i, t := range taps {
			a, b := x[i], x[len(x)-1-i]
			re += t * (real(a) + real(b))
			im += t * (imag(a) + imag(b))
		}
		t := f.taps[half]
		f.out = append(f.out, complex(re+t*real(x[half]), im+t*imag(x[half])))
	}
	at = min(at, len(f.buf))
	f.buf = f.buf[:copy(f.buf, f.buf[at:])]
	return f.out
}

// decimator lowers the sample rate in steps, which takes far fewer taps than one
// step would. It keeps what is within pass of the middle.
func decimator(rate, to int, pass float64) []*fir {
	var stages []*fir
	for rate > to {
		factor := rate / to
		for _, f := range []int{5, 4, 3, 2} {
			if factor%f == 0 {
				factor = f
				break
			}
		}
		next := rate / factor
		// What lies above next-pass would land on the part to keep.
		stages = append(stages, newFIR(lowPass(float64(rate), pass, float64(next)-pass), factor))
		rate = next
	}
	return stages
}

// oscillator shifts frequencies.
type oscillator struct{ phase complex128 }

// shift moves x by hz.
func (o *oscillator) shift(x []complex64, hz float64, rate int) {
	if o.phase == 0 {
		o.phase = 1
	}
	if hz == 0 {
		p := complex64(o.phase)
		for i := range x {
			x[i] *= p
		}
		return
	}
	sin, cos := math.Sincos(2 * math.Pi * hz / float64(rate))
	step, p := complex(cos, sin), o.phase
	for i := range x {
		x[i] *= complex64(p)
		p *= step
	}
	// Rounding changes the length a little.
	o.phase = p / complex(math.Hypot(real(p), imag(p)), 0)
}
