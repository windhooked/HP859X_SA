package sdr

import (
	"math"
	"math/cmplx"
	"math/rand/v2"
	"testing"
)

const (
	testRate = 2_400_000
	toneHz   = 1000
)

// carrier modulates one signal: sound is the tone at that time.
type carrier struct {
	mode      Mode
	hz, level float64
}

// samples makes d seconds of the carriers with a little noise.
func samples(rate int, d float64, list ...carrier) []byte {
	noise := rand.New(rand.NewPCG(1, 2))
	out := make([]byte, 0, int(2*d*float64(rate)))
	for i := range int(d * float64(rate)) {
		t := float64(i) / float64(rate)
		x := complex(noise.NormFloat64(), noise.NormFloat64()) * 0.004
		w := 2 * math.Pi * toneHz * t
		for _, c := range list {
			v := cmplx.Rect(1, 2*math.Pi*c.hz*t)
			switch c.mode {
			case AM:
				v *= complex(0.5+0.4*math.Sin(w), 0)
			case NFM:
				v *= cmplx.Rect(1, 3e3/toneHz*math.Sin(w))
			case WFM:
				v *= cmplx.Rect(1, 50e3/toneHz*math.Sin(w))
			case USB:
				v *= cmplx.Rect(1, w)
			case LSB:
				v *= cmplx.Rect(1, -w)
			}
			x += v * complex(c.level, 0)
		}
		for _, p := range []float64{real(x), imag(x)} {
			out = append(out, byte(min(max(math.Round(p*127.5+127.5), 0), 255)))
		}
	}
	return out
}

// hear returns the sound without its beginning, in parts of a 15th of a second.
func hear(t *testing.T, rate int, c Channel, iq []byte) ([]int16, Block) {
	t.Helper()
	r, err := New(rate, c)
	if err != nil {
		t.Fatal(err)
	}
	var sound []int16
	var last Block
	for size := 2 * rate / 15; len(iq) >= size; iq = iq[size:] {
		last = r.Process(iq[:size])
		sound = append(sound, last.Audio...)
	}
	return sound[len(sound)/2:], last
}

// tone returns how loud the sound is at hz, and everything else, as parts of full scale.
func tone(sound []int16, hz float64) (level, rest float64) {
	n := len(sound) / 480 * 480 // whole periods of every multiple of 100 Hz
	var sum complex128
	power := 0.0
	for i, s := range sound[:n] {
		v := float64(s) / math.MaxInt16
		sum += complex(v, 0) * cmplx.Rect(1, -2*math.Pi*hz*float64(i)/AudioRate)
		power += v * v
	}
	level = 2 * cmplx.Abs(sum) / float64(n)
	return level, math.Sqrt(max(2*power/float64(n)-level*level, 0))
}

func channel(m Mode, offset float64) Channel {
	return Channel{Mode: m, OffsetHz: offset, BandwidthHz: Bandwidths[m].Usual, SquelchDB: -200}
}

func TestSound(t *testing.T) {
	for _, m := range []Mode{AM, NFM, WFM, USB, LSB} {
		for _, rate := range Rates {
			offset := 0.1 * float64(rate)
			if m == WFM && rate == wideRate {
				offset = 0
			}
			iq := samples(rate, 0.6, carrier{m, offset, 0.3})
			sound, last := hear(t, rate, channel(m, offset), iq)
			level, rest := tone(sound, toneHz)
			if level < 0.2 || level > 0.6 || rest > level/15 {
				t.Errorf("%s at %d: tone %.3f, everything else %.4f", m, rate, level, rest)
			}
			if want := map[bool]float64{true: -14.7, false: -10.5}[m == AM]; math.Abs(last.LevelDB-want) > 0.6 {
				t.Errorf("%s at %d: level %.1f dB, want %.1f", m, rate, last.LevelDB, want)
			}
		}
	}
}

func TestNeighbours(t *testing.T) {
	// A strong station next to the channel stays out of it.
	iq := samples(testRate, 0.4, carrier{AM, 320e3, 0.7})
	if _, b := hear(t, testRate, channel(AM, 300e3), iq); b.LevelDB > -55 {
		t.Errorf("a station 20 kHz away comes through at %.1f dB", b.LevelDB)
	}
	// The other sideband is silent.
	iq = samples(testRate, 0.4, carrier{USB, 300e3, 0.5})
	if _, b := hear(t, testRate, channel(LSB, 300e3), iq); b.LevelDB > -55 {
		t.Errorf("the other sideband comes through at %.1f dB", b.LevelDB)
	}
}

func TestSquelch(t *testing.T) {
	c := channel(NFM, 0)
	c.SquelchDB = -30
	for level, open := range map[float64]bool{0.3: true, 0.003: false} {
		sound, last := hear(t, testRate, c, samples(testRate, 0.4, carrier{NFM, 0, level}))
		loud, rest := tone(sound, toneHz)
		if last.Open != open || (loud+rest > 0) != open {
			t.Errorf("a signal of %g: open %v, sound %g, want open %v", level, last.Open, loud, open)
		}
	}
}

func TestSpectrum(t *testing.T) {
	const hz = 600e3
	iq := samples(testRate, 0.1, carrier{"", hz, 0.1})
	strongest := func(iq []byte) (float64, float64) {
		_, b := hear(t, testRate, channel(AM, 0), iq)
		at := 0
		for i, v := range b.Spectrum {
			if v > b.Spectrum[at] {
				at = i
			}
		}
		return (float64(at) - Bins/2) * testRate / Bins, LowestDB + StepDB*float64(b.Spectrum[at])
	}
	if f, dB := strongest(iq); math.Abs(f-hz) > testRate/Bins || math.Abs(dB+20) > 1 {
		t.Errorf("a signal of -20 dB at %g shows as %.1f dB at %g", hz, dB, f)
	}
	Mirror(iq)
	if f, dB := strongest(iq); math.Abs(f+hz) > testRate/Bins || math.Abs(dB+20) > 1 {
		t.Errorf("mirrored it shows as %.1f dB at %g", dB, f)
	}
}

func TestClipped(t *testing.T) {
	if _, b := hear(t, testRate, channel(AM, 0), samples(testRate, 0.1, carrier{"", 1e3, 2})); b.Clipped < 0.5 {
		t.Errorf("%.2f of the samples are out of range", b.Clipped)
	}
}

func TestCheck(t *testing.T) {
	for _, c := range []Channel{{}, {Mode: "PM", BandwidthHz: 1e4}, {Mode: AM}, {Mode: AM, BandwidthHz: math.NaN()}, {Mode: USB, BandwidthHz: 1e5}} {
		if c.Check() == nil {
			t.Errorf("%+v is accepted", c)
		}
	}
	if _, err := New(44_100, channel(AM, 0)); err == nil {
		t.Error("an impossible sample rate is accepted")
	}
}

// One second of samples; it must take far less than a second.
func BenchmarkSecond(b *testing.B) {
	iq := samples(testRate, 1, carrier{WFM, 200e3, 0.3})
	for _, m := range []Mode{WFM, NFM, USB} {
		b.Run(string(m), func(b *testing.B) {
			r, _ := New(testRate, channel(m, 200e3))
			for b.Loop() {
				for part := iq; len(part) > 0; part = part[2*testRate/15:] {
					r.Process(part[:2*testRate/15])
				}
			}
		})
	}
}
