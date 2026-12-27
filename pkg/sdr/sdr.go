// Package sdr turns the samples of a radio receiver into spectra and sound.
//
// Levels are in dB relative to full scale: a signal that just fills the receiver's
// range has 0 dB.
package sdr

import (
	"fmt"
	"math"
	"slices"
)

// Mode says how the sound is carried.
type Mode string

const (
	AM  Mode = "AM"
	NFM Mode = "NFM" // narrow FM: two-way radios
	WFM Mode = "WFM" // wide FM: broadcast stations, one channel of sound
	USB Mode = "USB" // single sideband, above the frequency that is tuned to
	LSB Mode = "LSB" // the same, below it
)

// Range is what a mode's bandwidth can be, in Hz.
type Range struct{ Min, Max, Usual float64 }

// Bandwidths lists the modes.
var Bandwidths = map[Mode]Range{
	AM:  {2e3, 20e3, 8e3},
	NFM: {5e3, 30e3, 12.5e3},
	WFM: {100e3, 220e3, 180e3},
	USB: {300, 6e3, 2.7e3},
	LSB: {300, 6e3, 2.7e3},
}

const (
	// AudioRate is the sample rate of the sound.
	AudioRate = 48_000
	// wideRate is the sample rate for wide FM.
	wideRate = 5 * AudioRate
	// sidebandLowHz is where the sound of a sideband begins.
	sidebandLowHz = 200
)

// Rates are the sample rates that a receiver can have.
var Rates = []int{2_400_000, 960_000, 240_000}

// Channel is what to listen to.
type Channel struct {
	Mode        Mode
	OffsetHz    float64 // from the middle of the received band
	BandwidthHz float64
	SquelchDB   float64 // silent below this level
}

// Check returns an error if the channel is not possible.
func (c Channel) Check() error {
	r, ok := Bandwidths[c.Mode]
	if !ok {
		return fmt.Errorf("unknown mode %q", c.Mode)
	}
	if !(c.BandwidthHz >= r.Min && c.BandwidthHz <= r.Max) {
		return fmt.Errorf("the bandwidth for %s must be from %g to %g Hz", c.Mode, r.Min, r.Max)
	}
	return nil
}

// middle returns where the channel's middle is, above the frequency tuned to.
func (c Channel) middle() float64 {
	switch c.Mode {
	case USB:
		return sidebandLowHz + c.BandwidthHz/2
	case LSB:
		return -sidebandLowHz - c.BandwidthHz/2
	}
	return 0
}

// Block is the result of some samples.
type Block struct {
	Spectrum []byte  // see Bins
	Audio    []int16 // at AudioRate; valid until the next block
	LevelDB  float64 // in the channel
	Open     bool    // the level is above the squelch
	Clipped  float64 // the part of the samples that were out of range
}

// Receiver processes a stream of samples.
type Receiver struct {
	rate    int
	channel Channel
	analyse *analyser
	samples []complex64

	tune   oscillator
	stages []*fir
	detect *detector
}

// New returns a receiver for samples at one of the Rates.
func New(rate int, c Channel) (*Receiver, error) {
	if !slices.Contains(Rates, rate) {
		return nil, fmt.Errorf("no such sample rate: %d", rate)
	}
	r := &Receiver{rate: rate, analyse: newAnalyser()}
	return r, r.Set(c)
}

// Set changes the channel.
func (r *Receiver) Set(c Channel) error {
	if err := c.Check(); err != nil {
		return err
	}
	if c.Mode != r.channel.Mode || c.BandwidthHz != r.channel.BandwidthHz {
		rate := AudioRate
		if c.Mode == WFM {
			rate = wideRate
		}
		pass := c.BandwidthHz / 2
		edge := max(min(c.BandwidthHz/10, 20e3), 200)
		r.stages = append(decimator(r.rate, rate, pass),
			newFIR(lowPass(float64(rate), pass-edge/2, pass+edge/2), 1))
		r.detect = newDetector(c, rate)
	}
	r.channel = c
	return nil
}

// toSample converts the receiver's bytes, which are 127.5 for zero.
var toSample = func() (t [256]float32) {
	for i := range t {
		t[i] = (float32(i) - 127.5) / 127.5
	}
	return t
}()

// Process takes pairs of bytes, I and Q.
func (r *Receiver) Process(iq []byte) Block {
	var b Block
	r.samples = r.samples[:0]
	clipped := 0
	for i := 0; i+1 < len(iq); i += 2 {
		p, q := iq[i], iq[i+1]
		if p == 0 || p == 255 || q == 0 || q == 255 {
			clipped++
		}
		r.samples = append(r.samples, complex(toSample[p], toSample[q]))
	}
	if len(r.samples) == 0 {
		return b
	}
	b.Clipped = float64(clipped) / float64(len(r.samples))
	b.Spectrum = r.analyse.levels(r.samples)

	x := r.samples
	r.tune.shift(x, -r.channel.OffsetHz-r.channel.middle(), r.rate)
	for _, stage := range r.stages {
		x = stage.run(x)
	}
	power := 0.0
	for _, v := range x {
		power += float64(real(v)*real(v) + imag(v)*imag(v))
	}
	b.LevelDB = toDB(power / float64(max(len(x), 1)))
	b.Audio, b.Open = r.detect.run(x, r.channel.SquelchDB)
	return b
}

// Samples converts what a receiver sends.
func Samples(iq []byte) []complex64 {
	x := make([]complex64, len(iq)/2)
	for i := range x {
		x[i] = complex(toSample[iq[2*i]], toSample[iq[2*i+1]])
	}
	return x
}

// Mirror swaps the frequencies above and below the middle, in place.
func Mirror(iq []byte) {
	for i := 1; i < len(iq); i += 2 {
		iq[i] = 255 - iq[i]
	}
}

// toPCM converts sound, in which 1 is full scale.
func toPCM(v float32) int16 {
	return int16(math.Round(float64(min(max(v, -1), 1)) * math.MaxInt16))
}
