// Package radio simulates an RTL-SDR receiver next to the emulated analyzer, and
// the transmitters that both of them receive.
package radio

import (
	"math"
	"math/cmplx"
	"math/rand/v2"
	"slices"
	"sync"

	"github.com/windhooked/HP859X_SA/pkg/emu/analog"
	"github.com/windhooked/HP859X_SA/pkg/emu/device"
	"github.com/windhooked/HP859X_SA/pkg/rtltcp"
	"github.com/windhooked/HP859X_SA/pkg/sdr"
)

// Transmission is a signal on the air. Through the analyzer's IF output its frequency
// tells it apart from the others.
type Transmission struct {
	Name string
	analog.Signal
	Mode    sdr.Mode  // empty for a carrier alone, or data
	Notes   []float64 // the tune it plays, in Hz
	Digital *Digital  // the data it carries, if any
	Burst   *Burst    // or the messages it sends
}

const (
	ifHz = 21.4e6
	// Tuned this close to the IF, the receiver is connected to AUX IF OUTPUT.
	// Elsewhere it has an antenna. A real one needs its cable moved.
	ifReachHz = 3e6
	padDB     = 20 // the attenuator between AUX IF OUTPUT and the receiver

	// The receiver, estimated: without gain, fullScaleDBm fills its range.
	fullScaleDBm   = -5
	receiverDBmHz  = -168 // its own noise
	automaticDB    = -12  // level that automatic gain aims at
	lowestToneDBm  = -160
	narrowDevHz    = 2.5e3
	wideDevHz      = 60e3
	noteSeconds    = 0.25
	modulationRate = sdr.AudioRate
)

// Receiver is the simulated receiver; rtltcp.Listen serves it.
type Receiver struct {
	noise []complex64

	mu    sync.Mutex
	ifOut device.IFOutput
	onAir []Transmission

	// Used by Samples only.
	t      float64
	phases map[string]complex128
	pulses map[float64][]float64 // by roll-off
	hum    complex128            // filtered noise
	sum    []complex128
}

// New returns a receiver that receives nothing yet.
func New() *Receiver {
	r := &Receiver{noise: make([]complex64, 1<<18), phases: map[string]complex128{}, pulses: map[float64][]float64{}}
	random := rand.New(rand.NewPCG(8593, 0))
	for i := range r.noise {
		r.noise[i] = complex64(complex(random.NormFloat64(), random.NormFloat64()) * complex(math.Sqrt2/2, 0))
	}
	return r
}

// Update tells the receiver what comes out of the analyzer and what is on the air.
func (r *Receiver) Update(ifOut device.IFOutput, onAir []Transmission) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ifOut, r.onAir = ifOut, onAir
}

// received is one signal at the receiver's input.
type received struct {
	Transmission
	offsetHz, dBm float64
	mirrored      bool

	// Of digital signals, for speed.
	pulse, levels []float64
	points        []complex128
	near          []complex128 // the symbols around the last time, from number first
	first         int64
}

// input returns what reaches the receiver, with the noise density and its bandwidth.
func (r *Receiver) input(hz float64) (list []received, noiseDBmHz, noiseHz float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if math.Abs(hz-ifHz) > ifReachHz {
		for _, x := range r.onAir {
			list = append(list, received{Transmission: x, offsetHz: x.Hz - hz, dBm: x.DBm})
		}
		return list, receiverDBmHz, 0
	}
	for _, tone := range r.ifOut.Tones {
		x := received{offsetHz: tone.Hz - hz, dBm: tone.DBm - padDB, mirrored: tone.InputHz > 0}
		if i := slices.IndexFunc(r.onAir, func(t Transmission) bool { return t.Hz == tone.InputHz }); i >= 0 {
			x.Transmission = r.onAir[i]
		}
		list = append(list, x)
	}
	return list, r.ifOut.NoiseDBm - 10*math.Log10(max(r.ifOut.BandwidthHz, 1)) - padDB, r.ifOut.BandwidthHz
}

// Samples implements rtltcp.Source.
func (r *Receiver) Samples(iq []byte, set rtltcp.Settings) {
	rate := float64(set.RateHz)
	list, noiseDBmHz, noiseHz := r.input(float64(set.FrequencyHz))
	list = slices.DeleteFunc(list, func(x received) bool {
		return math.Abs(x.offsetHz) > rate/2 || x.dBm < lowestToneDBm
	})
	noiseDBm := noiseDBmHz + 10*math.Log10(rate)
	gain := set.GainDB
	if !set.ManualGain {
		strongest := noiseDBm
		for _, x := range list {
			strongest = max(strongest, x.dBm)
		}
		gain = min(max(automaticDB+fullScaleDBm-strongest, 0), rtltcp.MaxGainDB)
	}
	amplitude := func(dBm float64) float64 { return math.Pow(10, (dBm+gain-fullScaleDBm)/20) }

	r.sum = slices.Grow(r.sum[:0], len(iq)/2)[:len(iq)/2]
	r.makeNoise(amplitude(noiseDBm), noiseHz/rate)
	for _, x := range list {
		r.add(x, amplitude(x.dBm), rate)
	}
	r.t += float64(len(r.sum)) / rate
	for i, v := range r.sum {
		iq[2*i], iq[2*i+1] = toByte(real(v)), toByte(imag(v))
	}
}

func toByte(v float64) byte { return byte(min(max(v*127.5+128, 0), 255)) }

// makeNoise replaces sum with noise, filtered to width, a part of the sample rate,
// unless that is 0.
func (r *Receiver) makeNoise(level, width float64) {
	step := complex(1, 0)
	if width > 0 {
		step = complex(1-math.Exp(-math.Pi*width), 0)
	}
	at := rand.IntN(len(r.noise))
	for i := range r.sum {
		r.hum += (complex128(r.noise[(at+i)%len(r.noise)])*complex(level, 0) - r.hum) * step
		r.sum[i] = r.hum
	}
}

// add adds a signal to sum.
func (r *Receiver) add(x received, level, rate float64) {
	if x.Burst != nil {
		r.addBurst(x, level, rate)
		return
	}
	phase, ok := r.phases[x.Name]
	if !ok {
		phase = 1
	}
	knot := max(int(rate)/modulationRate, 1)
	if x.Digital != nil {
		x.pulse = r.pulse(*x.Digital)
		x.levels, x.points = x.Digital.Modulation.Levels(), x.Digital.Modulation.Points()
		knot = min(knot, max(int(rate/x.Digital.SymbolRate)/knotsPerSymbol, 1))
	}
	from, _ := x.modulation(r.t)
	for start := 0; start < len(r.sum); start += knot {
		part := r.sum[start:min(start+knot, len(r.sum))]
		to, deviation := x.modulation(r.t + float64(start+knot)/rate)
		step := cmplx.Rect(1, 2*math.Pi*(x.offsetHz+deviation)/rate)
		v, change := from*complex(level, 0), (to-from)*complex(level/float64(knot), 0)
		for i := range part {
			part[i] += phase * v
			phase *= step
			v += change
		}
		from = to
	}
	r.phases[x.Name] = phase / complex(cmplx.Abs(phase), 0)
}

// modulation returns the signal at time t next to its carrier, and how far its
// frequency is moved.
func (x *received) modulation(t float64) (v complex128, deviation float64) {
	sound := x.sound(t)
	v = 1
	switch x.Mode {
	case "":
		if x.Digital != nil {
			v, deviation = x.data(t)
		}
	case sdr.AM:
		v = complex(1+0.7*real(sound), 0)
	case sdr.NFM:
		deviation = narrowDevHz * real(sound)
	case sdr.WFM:
		deviation = wideDevHz * real(sound)
	case sdr.USB:
		v = sound
	case sdr.LSB:
		v = cmplx.Conj(sound)
	}
	if x.mirrored {
		return cmplx.Conj(v), -deviation
	}
	return v, deviation
}

// sound returns the tune at time t. The real part is the sound; both parts together
// have positive frequencies only.
func (x *received) sound(t float64) complex128 {
	if len(x.Notes) == 0 {
		return 0
	}
	n, u := math.Modf(t / noteSeconds)
	u *= noteSeconds
	w := 2 * math.Pi * x.Notes[int(n)%len(x.Notes)] * u
	loud := min(u/0.01, (noteSeconds-u)/0.05, 1)
	return cmplx.Rect(0.75*loud, w) + cmplx.Rect(0.25*loud, 2*w)
}
