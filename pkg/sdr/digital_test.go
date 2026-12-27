package sdr

import (
	"fmt"
	"math"
	"math/cmplx"
	"math/rand/v2"
	"testing"
)

// signal makes samples of a digital signal, hz from the middle, at -10 dB.
type signal struct {
	Digital
	hz        float64
	deviation float64 // FSK
	noiseDB   float64 // in the bandwidth of the symbol rate, against the signal
	wanderHz  float64 // the carrier moves up and down by this, 20 times a second
}

func (g signal) make(rate int, seconds float64) []complex64 {
	random := rand.New(rand.NewPCG(3, 4))
	n := int(seconds * float64(rate))
	each := g.SymbolRate / float64(rate)
	points, levels := g.Modulation.Points(), g.Modulation.Levels()
	symbols := make([]complex128, int(float64(n)*each)+50)
	for i := range symbols {
		if points != nil {
			symbols[i] = points[random.IntN(len(points))]
		} else {
			symbols[i] = complex(levels[random.IntN(len(levels))], 0)
		}
		if g.Modulation == Pi4PSK {
			symbols[i] *= cmplx.Rect(1, math.Pi/4*float64(i))
		}
	}
	const fine = 512
	var pulse [20*fine + 2]float64
	for i := range pulse {
		pulse[i] = RootRaisedCosine(float64(i)/fine, max(g.RollOff, MinRollOff))
	}
	noise := math.Pow(10, g.noiseDB/20) / math.Sqrt(2*each)
	out := make([]complex64, n)
	phase := 0.7
	for i := range out {
		at := float64(i)*each + 22.3
		v := complex(1, 0)
		hz := g.hz + g.wanderHz*math.Sin(2*math.Pi*20*float64(i)/float64(rate))
		switch {
		case points != nil:
			v = 0
			for k := int(at) - 19; k <= int(at)+20; k++ {
				place := math.Abs(at-float64(k)) * fine
				n := int(place)
				v += symbols[k] * complex(pulse[n]+(place-float64(n))*(pulse[n+1]-pulse[n]), 0)
			}
		case g.Modulation == OOK:
			v = (symbols[int(at)] + 1) / 2
		default:
			hz += g.deviation * real(symbols[int(at)])
		}
		phase += 2 * math.Pi * hz / float64(rate)
		v = v*cmplx.Rect(1, phase) + complex(random.NormFloat64()*noise, random.NormFloat64()*noise)
		out[i] = complex64(v * 0.3)
	}
	return out
}

func digital(m Modulation, rate float64) signal {
	return signal{Digital: Digital{m, rate, 0.35, 0}, noiseDB: -40}
}

var testSignals = []signal{
	digital(BPSK, 9600), digital(QPSK, 72e3), digital(Pi4PSK, 18e3), digital(PSK8, 50e3),
	digital(QAM16, 100e3), digital(QAM64, 200e3),
	{Digital: Digital{Modulation: FSK2, SymbolRate: 38400, WidthHz: 100e3}, deviation: 20e3, noiseDB: -30},
	{Digital: Digital{Modulation: FSK4, SymbolRate: 4800, WidthHz: 12.5e3}, deviation: 1944, noiseDB: -30},
	{Digital: Digital{Modulation: OOK, SymbolRate: 2000, WidthHz: 10e3}, noiseDB: -30},
}

func measureAll(rate int, g signal, set Digital, tuned float64) *Measurement {
	m := NewMeter(rate, set, tuned)
	x := g.make(rate, 0.3)
	for part := rate / 15; len(x) >= part; x = x[part:] {
		if r := m.Add(x[:part]); r != nil {
			return r
		}
	}
	return nil
}

func TestPulse(t *testing.T) {
	const step = 1. / 64
	for _, a := range []float64{0.2, 0.25, 0.5, 1} {
		for k := range 4 {
			sum := 0.0
			for u := -30.0; u < 30; u += step {
				sum += RootRaisedCosine(u, a) * RootRaisedCosine(u-float64(k), a) * step
			}
			if want := map[bool]float64{true: 1}[k == 0]; math.Abs(sum-want) > 2e-3 {
				t.Errorf("roll-off %g, %d symbols away: %.4f, want %g", a, k, sum, want)
			}
		}
	}
}

func TestMeasure(t *testing.T) {
	const rate = 2_400_000
	for _, g := range testSignals {
		off := 0.03 * g.SymbolRate
		g.hz = 200e3 + off
		r := measureAll(rate, g, g.Digital, 200e3)
		if r == nil {
			t.Errorf("%s: no measurement", g.Modulation)
			continue
		}
		t.Logf("%-5s error %.2f%% peak %.2f%% offset %.1f rate %.2f deviation %.0f depth %.0f fit %.2f", g.Modulation,
			r.ErrorPct, r.PeakPct, r.OffsetHz, r.SymbolRate, r.DeviationHz, r.DepthDB, r.fit)
		if !r.Locked || math.Abs(r.SymbolRate/g.SymbolRate-1) > 1e-3 {
			t.Errorf("%s: %+v", g.Modulation, *r)
		}
		if g.Modulation != OOK && math.Abs(r.OffsetHz-off) > 0.01*g.SymbolRate {
			t.Errorf("%s: %.1f Hz off, want %.1f", g.Modulation, r.OffsetHz, off)
		}
		if g.Modulation.Linear() && (r.ErrorPct < 0.7 || r.ErrorPct > 1.8) { // noise of -40 dB is 1%
			t.Errorf("%s: error vector %.2f%%", g.Modulation, r.ErrorPct)
		}
		if g.deviation != 0 && math.Abs(r.DeviationHz/g.deviation-1) > 0.05 {
			t.Errorf("%s: deviation %.0f, want %.0f", g.Modulation, r.DeviationHz, g.deviation)
		}
		if g.Modulation == OOK && r.DepthDB < 20 {
			t.Errorf("on-off depth %.1f dB", r.DepthDB)
		}
	}
}

// The error vector follows the noise, also when the carrier wanders and the symbol
// rate is a little different from the setting.
func TestErrorVector(t *testing.T) {
	const rate = 240_000
	for _, m := range []Modulation{BPSK, QPSK, Pi4PSK, PSK8, QAM16} {
		for _, noise := range []float64{-20, -30} {
			g := digital(m, 18e3)
			g.noiseDB, g.wanderHz = noise, 120
			set := g.Digital
			set.SymbolRate *= 1.00005
			r := measureAll(rate, g, set, 0)
			want := 100 * math.Pow(10, noise/20)
			if m == QAM16 && noise == -20 {
				want *= 0.95 // some symbols are taken for others, which looks better
			}
			if r == nil || !r.Locked || math.Abs(r.ErrorPct/want-1) > 0.2 {
				t.Errorf("%s with noise at %g dB: %.2f%%, want %.2f%%", m, noise, r.ErrorPct, want)
			}
		}
	}
}

// Without the signal that is expected there is no lock.
func TestNoLock(t *testing.T) {
	const rate = 240_000
	noise := digital(QPSK, 18e3)
	noise.noiseDB = 30
	for _, g := range []signal{digital(QAM16, 18e3), digital(PSK8, 18e3), digital(QPSK, 13e3), noise} {
		for _, m := range []Modulation{BPSK, QPSK} {
			if r := measureAll(rate, g, Digital{m, 18e3, 0.35, 0}, 0); r == nil || r.Locked {
				t.Errorf("%s at %g taken for %s", g.Modulation, g.SymbolRate, m)
			}
		}
	}
	for _, m := range []Modulation{FSK2, FSK4, OOK} {
		if r := measureAll(rate, noise, Digital{m, 4800, 0, 12.5e3}, 0); r == nil || r.Locked {
			t.Errorf("noise taken for %s: %+v", m, r)
		}
	}
}

func TestDigitalCheck(t *testing.T) {
	for _, d := range []Digital{
		{}, {QPSK, 1e6, 0.35, 0}, {QPSK, 1e4, 0, 0}, {QPSK, math.NaN(), 0.35, 0}, {QPSK, 1, 0.35, 0},
		{FSK2, 1e4, 0, 1e3}, {FSK2, 1e4, 0, 1e7}, {OOK, 4e5, 0, 1e6},
	} {
		if d.Check(2_400_000) == nil {
			t.Errorf("%+v is accepted", d)
		}
	}
	for _, g := range testSignals {
		if err := g.Check(2_400_000); err != nil {
			t.Errorf("%s: %v", g.Modulation, err)
		}
	}
}

func TestIdentify(t *testing.T) {
	for _, rate := range []int{2_400_000, 960_000, 240_000} {
		for i, g := range testSignals {
			if g.Check(rate) != nil {
				continue
			}
			t.Run(fmt.Sprintf("%s at %d", g.Modulation, rate), func(t *testing.T) {
				t.Parallel()
				tuned := 0.04 * float64(rate)
				g.noiseDB = -25
				if g.Modulation == QAM64 {
					g.noiseDB = -32
				}
				g.hz = tuned + 0.1*g.SymbolRate
				if g.Modulation.Linear() {
					g.RollOff = []float64{0.2, 0.25, 0.35, 0.5}[i%4]
				}
				x := g.make(rate, IdentifySeconds)
				// Another signal, stronger, in the same band.
				for i := range x {
					x[i] += complex64(cmplx.Rect(0.4, -2*math.Pi*0.3*float64(i)))
				}
				got, hz, err := Identify(x, rate, tuned)
				t.Logf("%g %g: %+v at %.0f, %v", g.SymbolRate, g.RollOff, got, hz, err)
				if err != nil || got.Modulation != g.Modulation || math.Abs(got.SymbolRate/g.SymbolRate-1) > 1e-4 {
					t.Fatalf("got %+v, %v; want %+v", got, err, g.Digital)
				}
				if g.Modulation.Linear() && math.Abs(got.RollOff-g.RollOff) > 0.06 {
					t.Errorf("roll-off %g, want %g", got.RollOff, g.RollOff)
				}
				if math.Abs(hz-g.hz) > 0.1*g.SymbolRate+float64(rate)/Bins {
					t.Errorf("at %.0f, want %.0f", hz, g.hz)
				}
				if err := got.Check(rate); err != nil {
					t.Error(err)
				}
			})
		}
	}
}

func TestIdentifyNothing(t *testing.T) {
	const rate = 240_000
	quiet := digital(QPSK, 18e3)
	quiet.noiseDB = 40
	voice := make([]complex64, int(IdentifySeconds*rate))
	for i := range voice { // FM with a tone
		voice[i] = complex64(cmplx.Rect(0.3, 5*math.Sin(2*math.Pi*700*float64(i)/rate)))
	}
	for name, x := range map[string][]complex64{"noise": quiet.make(rate, IdentifySeconds), "a tone in FM": voice} {
		if got, _, err := Identify(x, rate, 0); err == nil {
			t.Errorf("%s is taken for %+v", name, got)
		}
	}
}

func BenchmarkMeter(b *testing.B) {
	for _, g := range testSignals {
		b.Run(string(g.Modulation), func(b *testing.B) {
			const rate = 2_400_000
			x := g.make(rate, 0.3)
			m := NewMeter(rate, g.Digital, 0)
			y := make([]complex64, rate/15)
			for b.Loop() {
				m.Restart()
				for at := 0; ; at += len(y) {
					copy(y, x[at:])
					if m.Add(y) != nil {
						break
					}
				}
			}
		})
	}
}
