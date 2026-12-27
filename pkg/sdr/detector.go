package sdr

import "math"

const (
	loudness = 0.5 // of full scale, for sound at its usual level

	gatePieces     = 100 // squelch decisions per second
	gateReleaseDB  = 2   // the squelch closes this far below where it opens
	broadcastDevHz = 75e3
	broadcastTau   = 50e-6 // outside America, where it is 75
	pilotHz        = 19e3  // from here up a broadcast station carries no sound
	soundHz        = 15e3
	voiceCornerHz  = 300 // two-way radios raise the frequencies above this
	voiceMiddleHz  = 1000
	carrierTau     = 0.05
	gainTau        = 0.5  // how fast the gain rises after a loud sound
	quietest       = 1e-5 // sound below this is not raised further
)

// detector makes sound out of a filtered channel.
type detector struct {
	mode    Mode
	rate    int
	middle  float64
	fmScale float32
	open    bool
	gain    float32 // 0 when the squelch is closed

	last    complex64 // FM
	carrier float32   // AM: average level
	peak    float32   // sidebands
	deTau   float32   // de-emphasis: the step per sample
	de      float32
	offset  float32 // slow average, for what lies below the sound
	mix     oscillator
	audio   *fir // wide FM: down to AudioRate
	sound   []complex64
	pcm     []int16
}

func newDetector(c Channel, rate int) *detector {
	d := &detector{mode: c.Mode, rate: rate, middle: c.middle()}
	step := func(tau float64) float32 { return float32(1 - math.Exp(-1/(tau*float64(rate)))) }
	perRadian := float64(rate) / (2 * math.Pi)
	switch c.Mode {
	case NFM:
		// The deviation is what the bandwidth leaves next to 3 kHz of sound.
		deviation := max(c.BandwidthHz/2-3e3, 1.5e3)
		atMiddle := math.Hypot(1, voiceMiddleHz/voiceCornerHz)
		d.fmScale = float32(loudness * perRadian / deviation * atMiddle)
		d.deTau = step(1 / (2 * math.Pi * voiceCornerHz))
	case WFM:
		d.fmScale = float32(loudness * perRadian / broadcastDevHz)
		d.deTau = step(broadcastTau)
		d.audio = newFIR(lowPass(float64(rate), soundHz, pilotHz), rate/AudioRate)
	}
	return d
}

// run returns the sound, and whether the squelch was open at the end.
func (d *detector) run(x []complex64, squelchDB float64) ([]int16, bool) {
	d.pcm, d.sound = d.pcm[:0], d.sound[:0]
	piece := d.rate / gatePieces
	for len(x) > 0 {
		part := x[:min(piece, len(x))]
		x = x[len(part):]
		power := 0.0
		for _, v := range part {
			power += float64(real(v)*real(v) + imag(v)*imag(v))
		}
		level := toDB(power / float64(len(part)))
		if d.open {
			level += gateReleaseDB
		}
		d.open = level >= squelchDB
		d.demodulate(part)
	}
	sound := d.sound
	if d.audio != nil {
		sound = d.audio.run(sound)
	}
	for _, v := range sound {
		d.pcm = append(d.pcm, toPCM(real(v)))
	}
	return d.pcm, d.open
}

// demodulate appends the sound of x.
func (d *detector) demodulate(x []complex64) {
	target := float32(0)
	if d.open {
		target = 1
	}
	fade := (target - d.gain) / float32(len(x))
	emit := func(v float32) {
		d.gain += fade
		d.sound = append(d.sound, complex(v*d.gain, 0))
	}
	switch d.mode {
	case AM:
		step := float32(1 / (carrierTau * float64(d.rate)))
		for _, v := range x {
			a := float32(math.Hypot(float64(real(v)), float64(imag(v))))
			if d.carrier == 0 {
				d.carrier = a
			}
			d.carrier += (a - d.carrier) * step
			emit((a - d.carrier) / max(d.carrier, quietest) * loudness)
		}
	case NFM, WFM:
		slow := float32(1 / (carrierTau * float64(d.rate)))
		for _, v := range x {
			turn := v * complex(real(d.last), -imag(d.last))
			d.last = v
			f := float32(math.Atan2(float64(imag(turn)), float64(real(turn)))) * d.fmScale
			// A station that is a little off frequency gives a constant.
			d.offset += (f - d.offset) * slow
			d.de += (f - d.offset - d.de) * d.deTau
			emit(d.de)
		}
	case USB, LSB:
		d.mix.shift(x, d.middle, d.rate)
		decay := float32(math.Exp(-1 / (gainTau * float64(d.rate))))
		for _, v := range x {
			s := real(v)
			d.peak = max(d.peak*decay, max(s, -s), quietest)
			emit(s / d.peak * loudness)
		}
	}
	d.gain = target
}
