package sdr

import (
	"math"
	"math/cmplx"
	"testing"
)

func TestShift(t *testing.T) {
	const rate, hz, by = 240_000, 30_000, -12_345.6
	iq := make([]byte, 2*rate/10)
	for i := range len(iq) / 2 {
		sin, cos := math.Sincos(2 * math.Pi * math.Mod(hz*float64(i)/rate, 1))
		iq[2*i], iq[2*i+1] = byte(127.5+90*cos+0.5), byte(127.5+90*sin+0.5)
	}
	var s Shifter
	const half = 2 * 7001
	s.Shift(iq[:half], by, rate)
	s.Shift(iq[half:], by, rate)
	// All of the power is at the new frequency, without a jump between the calls.
	var sum complex128
	x := Samples(iq)
	for i, v := range x {
		sum += complex128(v) * cmplx.Rect(1, -2*math.Pi*(hz+by)*float64(i)/rate)
	}
	if got := cmplx.Abs(sum) / float64(len(x)); math.Abs(got-90/127.5) > 0.005 {
		t.Errorf("level %g", got)
	}
	if got := Clipped([]byte{0, 9, 9, 255, 9, 9, 128, 127}); got != 0.5 {
		t.Errorf("clipped: %g", got)
	}
}
