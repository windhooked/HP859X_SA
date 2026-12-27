package radio

import (
	"math"
	"math/cmplx"
)

// Burst makes a transmission send short messages, and nothing in between.
type Burst struct {
	// Chips returns message n as pieces of the same length: 1 is on and 0 is off, or,
	// with a deviation, 1 is above the frequency and 0 below.
	Chips       func(n int64) []byte
	ChipRate    float64
	DeviationHz float64
	Every       float64 // seconds from one message to the next
}

// addBurst adds a transmission that sends bursts to sum.
func (r *Receiver) addBurst(x received, level, rate float64) {
	b := *x.Burst
	phase := complex(level, 0)
	still := cmplx.Rect(1, 2*math.Pi*x.offsetHz/rate)
	if x.mirrored {
		b.DeviationHz = -b.DeviationHz
	}
	each := b.ChipRate / rate
	now, chips := int64(-1), []byte(nil)
	for i := range r.sum {
		t := r.t + float64(i)/rate
		n := int64(t / b.Every)
		if n != now {
			now, chips = n, b.Chips(n)
		}
		// The receiver sees the average of the chips during a sample.
		from := (t - float64(n)*b.Every) * b.ChipRate
		if from >= float64(len(chips)) {
			continue
		}
		on, sent := 0.0, 0.0
		for k := int(from); k < len(chips) && float64(k) < from+each; k++ {
			part := (min(from+each, float64(k+1)) - max(from, float64(k))) / each
			sent += part
			on += part * float64(chips[k])
		}
		if b.DeviationHz == 0 {
			phase *= still
			r.sum[i] += phase * complex(on, 0)
			continue
		}
		phase *= cmplx.Rect(1, 2*math.Pi*(x.offsetHz+b.DeviationHz*(2*on-sent))/rate)
		r.sum[i] += phase * complex(sent, 0)
	}
}
