package sdr

// Shifter moves the frequencies in a stream of bytes, as Mirror takes them.
type Shifter struct {
	tune    oscillator
	samples []complex64
}

// Shift moves all signals up by hz, in place. The next call goes on where this one
// ends, also with another hz.
func (s *Shifter) Shift(iq []byte, hz float64, rate int) {
	s.samples = s.samples[:0]
	for i := 0; i+1 < len(iq); i += 2 {
		s.samples = append(s.samples, complex(toSample[iq[i]], toSample[iq[i+1]]))
	}
	s.tune.shift(s.samples, hz, rate)
	for i, x := range s.samples {
		iq[2*i], iq[2*i+1] = toByte(real(x)), toByte(imag(x))
	}
}

func toByte(v float32) byte { return byte(min(max(v*127.5+128, 0), 255)) }

// Clipped returns the part of the samples that were out of the receiver's range.
func Clipped(iq []byte) float64 {
	n := 0
	for i := 0; i+1 < len(iq); i += 2 {
		if p, q := iq[i], iq[i+1]; p == 0 || p == 255 || q == 0 || q == 255 {
			n++
		}
	}
	return float64(n) / float64(max(len(iq)/2, 1))
}
