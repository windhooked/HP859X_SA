package sdr

import (
	"errors"
	"math"
	"math/cmplx"
	"runtime"
	"slices"
	"sync"
)

// IdentifySeconds is how long a signal Identify should get.
const IdentifySeconds = 0.5

var (
	errNoSignal = errors.New("there is no signal at this frequency")
	errUnknown  = errors.New("no digital modulation recognised: it may be another kind, too weak, or not sending all the time")
)

// rollOffs are what is tried; others in use are close to one of them.
var rollOffs = []float64{0.2, 0.25, 0.35, 0.5}

// Identify finds out what digital signal is near tuned, in samples at rate. It also
// returns the middle of the signal.
func Identify(x []complex64, rate int, tuned float64) (Digital, float64, error) {
	const sure = 0.33 // stricter than locked, as many settings are tried
	hz, width, ok := occupied(x, rate, tuned)
	if !ok {
		return Digital{}, 0, errNoSignal
	}
	width = max(width, MinSymbolRate)

	// Leave only the signal, with some room.
	pass := 0.65 * width
	low := rate / largestDivisor(rate, float64(rate)/min(1.1*levelSamples*width, float64(rate)))
	y := slices.Clone(x)
	new(oscillator).shift(y, -hz, rate)
	for _, s := range append(decimator(rate, low, pass), channelFilter(low, pass)...) {
		y = s.run(y)
	}
	y = y[min(low/50, len(y)):] // the filters have to fill first

	var list []Digital
	for _, symbols := range symbolRates(y, float64(low), width) {
		for _, m := range Modulations {
			d := Digital{Modulation: m, SymbolRate: symbols, WidthHz: tidyUp(1.3 * width)}
			if !m.Linear() {
				list = append(list, d)
				continue
			}
			for _, d.RollOff = range rollOffs {
				// The width of a signal follows from these.
				if w := d.Width(); w > 0.7*width && w < 1.6*width {
					list = append(list, d)
				}
			}
		}
	}
	list = slices.DeleteFunc(list, func(d Digital) bool { return d.Check(low) != nil })
	first, best := bestFit(y, low, list, 3)
	if best.fit >= sure {
		return Digital{}, 0, errUnknown
	}
	if first.Modulation.Linear() {
		// More data tells the roll-offs apart.
		list = list[:0]
		for _, first.RollOff = range rollOffs {
			list = append(list, first)
		}
		first, best = bestFit(y, low, list, 12)
	}
	found := first
	found.SymbolRate = tidy(best.SymbolRate)
	if found.Modulation.Linear() {
		found.WidthHz = tidyUp(found.Width())
		hz += best.OffsetHz
	}
	return found, hz, nil
}

// bestFit measures x with each of the settings, over some stretches, and returns the
// one that fits best with its average.
func bestFit(x []complex64, rate int, list []Digital, stretches int) (Digital, Measurement) {
	results := make([]Measurement, len(list))
	next := make(chan int)
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(list)) {
		wg.Go(func() {
			for i := range next {
				results[i] = average(x, rate, list[i], stretches)
			}
		})
	}
	for i := range list {
		next <- i
	}
	close(next)
	wg.Wait()
	at, best := Digital{}, Measurement{fit: math.Inf(1)}
	for i, r := range results {
		if r.fit < best.fit {
			at, best = list[i], r
		}
	}
	return at, best
}

// average measures up to so many stretches of x and returns the averages. Most must fit,
// but not all, as a single stretch can go wrong.
func average(x []complex64, rate int, d Digital, stretches int) Measurement {
	const regular = 0.8 // data does not repeat itself, as a plain tone does
	m := NewMeter(rate, d, 0)
	var fit, hz, symbols, good, all float64
	for len(x) > 0 && all < float64(stretches) {
		part := slices.Clone(x[:min(4096, len(x))])
		x = x[len(part):]
		r := m.Add(part)
		if r == nil {
			continue
		}
		all++
		if r.fit < locked && r.repeats < regular {
			fit, hz, symbols, good = fit+r.fit*r.fit, hz+r.OffsetHz, symbols+r.SymbolRate, good+1
		} else {
			fit += locked * locked
		}
	}
	if good <= all/2 {
		return Measurement{fit: math.Inf(1)}
	}
	return Measurement{fit: math.Sqrt(fit / all), OffsetHz: hz / good, SymbolRate: symbols / good}
}

func channelFilter(rate int, pass float64) []*fir {
	if stop := 1.3 * pass; stop < float64(rate)/2 {
		return []*fir{newFIR(lowPass(float64(rate), pass, stop), 1)}
	}
	return nil
}

// occupied returns the middle and width of the signal nearest to hz.
func occupied(x []complex64, rate int, hz float64) (middle, width float64, ok bool) {
	const (
		smooth   = 2  // points on each side
		standOut = 8  // dB above the noise
		down     = 25 // dB below the top, where a strong signal ends
	)
	a, power := newAnalyser(), make([]float64, Bins)
	parts := len(x) / (Bins * maxTransforms)
	if parts == 0 {
		return 0, 0, false
	}
	for p := range parts {
		a.levels(x[p*Bins*maxTransforms : (p+1)*Bins*maxTransforms])
		for i := range power {
			power[i] += a.power[(i+Bins/2)%Bins]
		}
	}
	level := make([]float64, Bins)
	for i := range level {
		from, to := max(i-smooth, 0), min(i+smooth, Bins-1)
		sum := 0.0
		for _, p := range power[from : to+1] {
			sum += p
		}
		level[i] = toDB(sum / float64(to-from+1))
	}
	floor := slices.Sorted(slices.Values(level))[Bins/4]
	at := min(max(int(math.Round((hz/float64(rate)+0.5)*Bins)), 0), Bins-1)
	reach := Bins / 40 // how far from hz the signal may begin
	start := -1
	for d := 0; d <= reach && start < 0; d++ {
		for _, i := range []int{at - d, at + d} {
			if i >= 0 && i < Bins && level[i] > floor+standOut {
				start = i
				break
			}
		}
	}
	if start < 0 {
		return 0, 0, false
	}
	// First everything above the noise, with small gaps, then the part near its top.
	grow := func(from int, limit float64) (int, int) {
		ends := [2]int{from, from}
		for side, way := range []int{-1, 1} {
			gap := 0
			for i := from; i >= 0 && i < Bins && gap <= 3+(ends[1]-ends[0])/8; i += way {
				if gap++; level[i] > limit {
					ends[side], gap = i, 0
				}
			}
		}
		return ends[0], ends[1]
	}
	lo, hi := grow(start, floor+standOut)
	top := lo
	for i := lo; i <= hi; i++ {
		if level[i] > level[top] {
			top = i
		}
	}
	lo, hi = grow(top, max(floor+standOut, level[top]-down))
	each := float64(rate) / Bins
	return (float64(lo+hi)/2 - Bins/2) * each, max(float64(hi-lo+1-2*smooth), 2) * each, true
}

// symbolRates returns what the symbol rate could be.
func symbolRates(x []complex64, rate, width float64) []float64 {
	size := 1 << 12
	for size < len(x) && size < 1<<18 {
		size *= 2
	}
	n := len(x)
	level, turn := make([]float64, n), make([]float64, n)
	for i, v := range x {
		level[i] = cmplx.Abs(complex128(v))
		if i > 0 {
			turn[i] = cmplx.Phase(complex128(v) * cmplx.Conj(complex128(x[i-1])))
		}
	}
	// Averages over a time in which the narrowest signal cannot change much.
	short := max(int(rate/width/2), 1)
	smooth := func(v []float64) []float64 {
		out, sum := make([]float64, n), 0.0
		for i := range v {
			sum += v[i]
			if i >= short {
				sum -= v[i-short]
			}
			out[i] = sum
		}
		return out
	}
	changes := func(v []float64) []float64 { // large where symbols change
		out := make([]float64, n)
		for i := short; i < n; i++ {
			out[i] = math.Abs(v[i] - v[i-short])
		}
		return out
	}
	powers := make([]float64, n)
	for i, v := range level {
		powers[i] = v * v
	}
	var rates []float64
	for _, c := range []struct {
		signal   []float64
		from, to float64 // in widths
	}{
		{powers, 0.6, 0.95}, // linear modulations
		{changes(smooth(turn)), 0.04, 1},
		{changes(smooth(level)), 0.04, 1},
	} {
		from, to := max(c.from*width, MinSymbolRate/2), c.to*width
		for _, r := range lines(c.signal, size, from/rate, to/rate) {
			rates = append(rates, r*rate)
		}
	}
	return rates
}

// lines returns the frequencies in x between two that stand out: the strongest one
// and, as it can be a multiple, others that are almost as strong and lower.
func lines(x []float64, size int, from, to float64) []float64 {
	const (
		standOut = 6
		most     = 3
	)
	mean := 0.0
	for _, v := range x {
		mean += v
	}
	mean /= float64(len(x))
	z := make([]complex128, len(x))
	for i, v := range x {
		z[i] = complex(v-mean, 0)
	}
	var found []float64
	at, above := strongest(z, size, from, to)
	first := above
	for range most {
		if above < standOut || above < first/3 {
			break
		}
		found = append(found, at)
		if to = 0.7 * at; to <= from {
			break
		}
		at, above = strongest(z, size, from, to)
	}
	return found
}

// tidy rounds a symbol rate that is very close to a round number to it.
func tidy(v float64) float64 {
	for _, step := range []float64{1000, 100, 50, 25} {
		if r := math.Round(v/step) * step; math.Abs(r/v-1) < 1e-4 {
			return r
		}
	}
	return math.Round(v*100) / 100
}

// tidyUp rounds a width up to two digits.
func tidyUp(v float64) float64 {
	step := math.Pow(10, math.Floor(math.Log10(v))-1)
	return math.Ceil(v/step) * step
}
