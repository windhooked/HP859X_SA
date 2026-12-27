package sdr

import (
	"math"
	"math/cmplx"
	"slices"
)

const (
	perSymbol  = 8   // points in the eye diagram for each symbol
	pulseReach = 14  // symbols on each side that the matched filter takes in
	mostUsed   = 800 // symbols for one measurement
	fewestUsed = 150
	usedPerS   = 0.14 // seconds that a measurement should take at most
	eyeTraces  = 120
	// locked is how large the error may be, as a part of what makes a symbol
	// another one, for the settings to be right.
	locked = 0.4
	// offTuneMargin is how far off frequency a signal may be, in symbol rates.
	offTuneMargin = 0.15
)

// Measurement describes a stretch of a digital signal.
type Measurement struct {
	Locked bool `json:"locked"` // the settings fit the signal
	// ErrorPct and PeakPct are the error vector magnitude, rms and largest. For FSK
	// and OOK they are relative to the outer levels.
	ErrorPct   float64 `json:"errorPct"`
	PeakPct    float64 `json:"peakPct"`
	OffsetHz   float64 `json:"offsetHz"` // from the frequency tuned to
	SymbolRate float64 `json:"symbolRate"`
	// DeviationHz is that of the outer symbols of FSK, DepthDB on against off in OOK.
	DeviationHz float64 `json:"deviationHz,omitempty"`
	DepthDB     float64 `json:"depthDb,omitempty"`
	Symbols     int     `json:"symbols"`
	// Points are the symbols, I and Q in turn; linear modulations only. Eye holds
	// traces of 2 symbols, 8 points for each and the end; EyeQ those of Q. The ideal
	// levels are the modulation's, in thousandths.
	Points []int16   `json:"points,omitempty"`
	Eye    [][]int16 `json:"eye"`
	EyeQ   [][]int16 `json:"eyeQ,omitempty"`

	fit     float64 // the error against reach
	repeats float64 // how much the symbols repeat themselves, up to 1
}

// Meter measures a digital signal in a stream of samples.
type Meter struct {
	set    Digital
	offset float64
	rate   int
	low    int // the rate that the signal is measured at
	need   int // samples at that rate

	tune   oscillator
	stages []*fir
	settle int // samples to drop after a start
	drop   int
	buf    []complex64
}

// NewMeter returns a meter for the signal at offset in samples at rate; set must have
// passed Check.
func NewMeter(rate int, set Digital, offset float64) *Meter {
	pass := set.Width() / 2
	enough := levelSamples * set.SymbolRate
	if set.Modulation.Linear() {
		pass += offTuneMargin * set.SymbolRate
		enough = linearSamples * set.SymbolRate
	}
	// The filters need some room next to the signal.
	enough = min(max(enough, 2.6*pass), float64(rate))
	m := &Meter{set: set, offset: offset, rate: rate, low: rate / largestDivisor(rate, float64(rate)/enough)}
	m.stages = decimator(rate, m.low, pass)
	if stop := pass + max(0.25*pass, 0.05*float64(m.low)); stop < float64(m.low)/2 {
		m.stages = append(m.stages, newFIR(lowPass(float64(m.low), pass, stop), 1))
	}
	at := rate
	for _, s := range m.stages {
		m.settle += len(s.taps)*m.low/at + 1
		at /= s.factor
	}
	symbols := min(max(set.SymbolRate*usedPerS, fewestUsed), mostUsed)
	m.need = int((symbols + 2*pulseReach + 2) * float64(m.low) / set.SymbolRate)
	m.Restart()
	return m
}

// largestDivisor returns the largest divisor of n up to most that is made of small
// factors, as decimator wants it.
func largestDivisor(n int, most float64) int {
	best := 1
	for d := 1; float64(d) <= most; d++ {
		rest := d
		for _, f := range []int{2, 3, 5} {
			for rest%f == 0 {
				rest /= f
			}
		}
		if rest == 1 && n%d == 0 {
			best = d
		}
	}
	return best
}

// Restart makes the meter forget what it has, for samples that do not follow on.
func (m *Meter) Restart() {
	m.buf, m.drop = m.buf[:0], m.settle
	for _, s := range m.stages {
		s.buf = s.buf[:len(s.taps)-1]
		clear(s.buf)
	}
}

// Add takes samples, which it changes, and returns a measurement when it has enough.
func (m *Meter) Add(x []complex64) *Measurement {
	m.tune.shift(x, -m.offset, m.rate)
	for _, s := range m.stages {
		x = s.run(x)
	}
	n := min(m.drop, len(x))
	m.drop -= n
	m.buf = append(m.buf, x[n:]...)
	if len(m.buf) < m.need {
		return nil
	}
	r := measure(m.buf[:m.need], float64(m.low), m.set)
	m.Restart()
	return &r
}

func measure(x []complex64, rate float64, set Digital) Measurement {
	var r Measurement
	if set.Modulation.Linear() {
		r = measureLinear(x, rate, set)
	} else {
		r = measureLevels(x, rate, set)
	}
	r.Locked = r.fit < locked
	return r
}

// --- timing -------------------------------------------------------------------

// clock is where the symbols are: the first at start, then step apart, in symbols of
// the rate that was set.
type clock struct{ start, step float64 }

// findClock finds the symbols in power, which has perSymbol values for each and is
// highest in their middles. It is a method after Oerder and Meyr.
func findClock(power []float64) clock {
	const part = 32 // symbols
	var phasors []complex128
	for at := 0; at+part*perSymbol <= len(power); at += part * perSymbol {
		var sum complex128
		for k, p := range power[at : at+part*perSymbol] {
			sum += complex(p, 0) * eighth[k%perSymbol]
		}
		phasors = append(phasors, sum)
	}
	// If the symbols come faster or slower than expected, the phase drifts: find the
	// drift that explains the phases best, and rather a small one than a large one.
	var sum complex128
	turn, most := 0.0, -1.0
	steps := 8 * len(phasors)
	for k := -steps; k <= steps; k++ {
		try := math.Pi * float64(k) / float64(steps)
		by, now := cmplx.Rect(1, -try), complex(1, 0)
		var s complex128
		for _, p := range phasors {
			s += p * now
			now *= by
		}
		if a := cmplx.Abs(s) * (1 - 0.3*math.Abs(try)/math.Pi); a > most {
			turn, most, sum = try, a, s
		}
	}
	slope := -turn / (2 * math.Pi) / part // symbols for each symbol
	middle := float64(part) / 2           // of the first part, which sum describes
	late := -cmplx.Phase(sum) / (2 * math.Pi)
	start := late - slope*middle
	return clock{start - math.Floor(start), 1 + slope}
}

var eighth = func() (e [perSymbol]complex128) {
	for k := range e {
		e[k] = cmplx.Rect(1, -2*math.Pi*float64(k)/perSymbol)
	}
	return e
}()

// --- linear modulations -------------------------------------------------------

// matched filters x with the pulse of the signal. The results are for count times
// from start on, step apart, in symbols from x[0].
func matched(x []complex64, rate float64, set Digital, start, step float64, count int) []complex128 {
	const fine = 256
	pulse := make([]float64, pulseReach*fine+2)
	for i := range pulse {
		pulse[i] = RootRaisedCosine(float64(i)/fine, set.RollOff)
	}
	each := set.SymbolRate / rate // symbols for each sample
	out := make([]complex128, count)
	for i := range out {
		at := start + float64(i)*step
		from := max(int(math.Ceil((at-pulseReach)/each)), 0)
		to := min(int((at+pulseReach)/each), len(x)-1)
		var re, im float64
		for n := from; n <= to; n++ {
			place := math.Abs(at-float64(n)*each) * fine
			k := min(int(place), len(pulse)-2)
			h := pulse[k] + (place-float64(k))*(pulse[k+1]-pulse[k])
			re += h * float64(real(x[n]))
			im += h * float64(imag(x[n]))
		}
		out[i] = complex(re*each, im*each)
	}
	return out
}

func measureLinear(x []complex64, rate float64, set Digital) Measurement {
	symbols := int(float64(len(x))*set.SymbolRate/rate) - 2*pulseReach - 1
	// The middle of the spectrum is close to the carrier.
	var turn complex128
	for i := 1; i < len(x); i++ {
		turn += complex128(x[i]) * cmplx.Conj(complex128(x[i-1]))
	}
	hz := 0.0
	x = slices.Clone(x)
	move := func(by float64) {
		new(oscillator).shift(x, -by, int(rate))
		hz += by
	}
	move(cmplx.Phase(turn) * rate / (2 * math.Pi))

	var at clock
	read := func(at clock, late float64) []complex128 {
		return matched(x, rate, set, pulseReach+at.start+late, at.step, symbols-1)
	}
	for range 2 { // once more with the carrier known better
		y := matched(x, rate, set, pulseReach, 1./perSymbol, symbols*perSymbol)
		power := make([]float64, len(y))
		for i, v := range y {
			power[i] = real(v)*real(v) + imag(v)*imag(v)
		}
		at = findClock(power)
		move(leftOver(read(at, 0), set.Modulation) * set.SymbolRate / at.step)
	}
	// Take out the wandering of the carrier ahead of the filter, which it disturbs.
	fix, _ := align(read(at, 0), set.Modulation)
	hz += steady(x, fix, set.SymbolRate/rate, at) * set.SymbolRate / at.step
	at = refine(at, set.Modulation, read)
	eye := matched(x, rate, set, pulseReach+at.start, at.step/perSymbol, (symbols-1)*perSymbol)
	s := make([]complex128, symbols-1)
	for i := range s {
		s[i] = eye[i*perSymbol]
	}
	fix, r := align(s, set.Modulation)
	r.OffsetHz, r.SymbolRate = hz, set.SymbolRate/at.step
	if set.Modulation == Pi4PSK {
		for i := range fix {
			fix[i] *= cmplx.Rect(1, -math.Pi/4*float64(i))
		}
	}
	for i, v := range s {
		v *= fix[i]
		r.Points = append(r.Points, milli(real(v)), milli(imag(v)))
	}
	for i := 1; i+3 < len(s) && len(r.Eye) < eyeTraces; i += 2 {
		var a, b []int16
		for k := range 2*perSymbol + 1 {
			v := eye[i*perSymbol+k] * fix[i+1]
			if set.Modulation == Pi4PSK {
				// Its eye turns with the signal; undo that in between symbols too.
				v *= cmplx.Rect(1, -math.Pi/4*(float64(k)/perSymbol-1))
			}
			a, b = append(a, milli(real(v))), append(b, milli(imag(v)))
		}
		r.Eye, r.EyeQ = append(r.Eye, a), append(r.EyeQ, b)
	}
	return r
}

// steady turns the samples back by the phase that fix found at each symbol, and
// returns how fast that turned on average, in turns for each symbol.
func steady(x []complex64, fix []complex128, each float64, at clock) float64 {
	phase := make([]float64, len(fix))
	for i, f := range fix {
		phase[i] = cmplx.Phase(f)
		if i > 0 {
			phase[i] -= 2 * math.Pi * math.Round((phase[i]-phase[i-1])/(2*math.Pi))
		}
	}
	last := len(phase) - 1
	for n := range x {
		place := min(max((float64(n)*each-pulseReach-at.start)/at.step, 0), float64(last))
		k := min(int(place), last-1)
		x[n] *= complex64(cmplx.Rect(1, phase[k]+(place-float64(k))*(phase[k+1]-phase[k])))
	}
	return (phase[0] - phase[last]) / (2 * math.Pi) / float64(last)
}

// refine improves the clock: with the symbols known, their errors tell in which
// direction the right moments are. read returns the symbols, taken that much late.
func refine(at clock, m Modulation, read func(at clock, late float64) []complex128) clock {
	const apart, enough = 0.1, 0.003 // in symbols
	points := m.Points()
	for range 10 {
		s, before, after := read(at, 0), read(at, -apart), read(at, apart)
		fix, _ := align(s, m)
		// The best line through how late each symbol should be, weighted.
		var n, i1, i2, l0, l1 float64
		for i, f := range fix {
			if m == Pi4PSK {
				f *= cmplx.Rect(1, -math.Pi/4*float64(i))
			}
			p, slope := s[i]*f, (after[i]-before[i])*f/(2*apart)
			miss := nearest(p, points) - p
			w := real(slope)*real(slope) + imag(slope)*imag(slope)
			l := real(slope)*real(miss) + imag(slope)*imag(miss)
			k := float64(i)
			n, i1, i2, l0, l1 = n+w, i1+w*k, i2+w*k*k, l0+l, l1+l*k
		}
		d := n*i2 - i1*i1
		if d <= 0 {
			break
		}
		step, start := (n*l1-i1*l0)/d, (i2*l0-i1*l1)/d
		at.step += step
		at.start += start
		if math.Abs(start)+math.Abs(step)*float64(len(s)) < enough {
			break
		}
	}
	return at
}

func milli(v float64) int16 { return int16(math.Round(min(max(v, -30), 30) * 1000)) }

// symmetry returns the power that brings all points of a modulation together, and
// where they then are.
func (m Modulation) symmetry() (power int, phase float64) {
	power = 4
	switch m {
	case BPSK:
		power = 2
	case PSK8:
		power = 8
	}
	var sum complex128
	for _, p := range m.Points() {
		sum += cmplx.Pow(p, complex(float64(power), 0))
	}
	return power, cmplx.Phase(sum)
}

// raise removes the modulation from symbols; what stays is the carrier, at power
// times its frequency.
func raise(s []complex128, m Modulation) ([]complex128, int, float64) {
	power, phase := m.symmetry()
	z := make([]complex128, len(s))
	for i, v := range s {
		if m == Pi4PSK {
			v *= cmplx.Rect(1, -math.Pi/4*float64(i))
		}
		size, angle := cmplx.Polar(v)
		if m == QAM16 || m == QAM64 {
			size *= size // the outer points tell more about the phase
		}
		z[i] = cmplx.Rect(size*size, angle*float64(power)-phase)
	}
	return z, power, phase
}

// leftOver returns the frequency that is left in symbols, in turns for each.
func leftOver(s []complex128, m Modulation) float64 {
	const size = 8192
	z, power, _ := raise(s, m)
	hz, _ := strongest(z, size, -0.5, 0.5)
	return hz / float64(power)
}

// align returns what to multiply each symbol with to bring it to its place, and the
// errors that are left. The phase may wander, as it does in the analyzer's IF.
func align(s []complex128, m Modulation) ([]complex128, Measurement) {
	points := m.Points()
	reaches := []int{10, 24, 24}
	if m == QAM16 || m == QAM64 {
		reaches = []int{40, 80}
	}
	z, power, _ := raise(s, m)
	level := 0.0
	for _, v := range s {
		level += real(v)*real(v) + imag(v)*imag(v)
	}
	gain := 1 / math.Sqrt(max(level/float64(len(s)), 1e-30))
	phase := make([]float64, len(s))
	for _, reach := range reaches { // each round follows the phase closer
		last := 0.0
		for i, v := range around(z, reach) {
			by := cmplx.Phase(v)
			by -= 2 * math.Pi * math.Round((by-last)/(2*math.Pi)) // without jumps
			last = by
			phase[i] += by
			z[i] *= cmplx.Rect(1, -by)
		}
	}
	fix := make([]complex128, len(s))
	for i := range fix {
		fix[i] = cmplx.Rect(gain, -phase[i]/float64(power))
	}
	turned := make([]complex128, len(s))
	for i, v := range s {
		turned[i] = v
		if m == Pi4PSK {
			turned[i] *= cmplx.Rect(1, -math.Pi/4*float64(i))
		}
	}
	if m == PSK8 || m == QAM16 || m == QAM64 {
		track(turned, fix, points)
	}
	// The nearest points are now mostly the right ones, and tell the rest.
	near := make([]complex128, len(s))
	for range 5 {
		for i, v := range turned {
			near[i] = nearest(v*fix[i], points) * cmplx.Conj(v*fix[i])
		}
		got, want := 0.0, 0.0
		for i, v := range around(near, 24) {
			by := cmplx.Rect(1, cmplx.Phase(v))
			got += real(near[i] * cmplx.Conj(by))
			p := cmplx.Abs(turned[i] * fix[i])
			want += p * p
			fix[i] *= by
		}
		for i := range fix {
			fix[i] *= complex(max(got/max(want, 1e-30), 1e-6), 0)
		}
	}
	sum, peak := 0.0, 0.0
	sent := near
	for i, v := range turned {
		p := v * fix[i]
		sent[i] = nearest(p, points)
		e := cmplx.Abs(p - sent[i])
		sum += e * e
		peak = max(peak, e)
	}
	rms := math.Sqrt(sum / float64(len(s)))
	return fix, Measurement{ErrorPct: 100 * rms, PeakPct: 100 * peak, Symbols: len(s), fit: rms / m.reach(), repeats: repeats(sent)}
}

// track improves the phases in fix: from the stretch where the symbols are closest to
// their points it follows them to both ends, symbol by symbol.
func track(s, fix, points []complex128) {
	const (
		reach        = 32
		follow, lead = 0.2, 0.01 // loop gains
	)
	if len(s) <= 2*reach {
		return
	}
	miss := make([]complex128, len(s))
	for i, v := range s {
		p := v * fix[i]
		miss[i] = complex(cmplx.Abs(p-nearest(p, points)), 0)
	}
	best := reach
	sums := around(miss, reach)
	for i := reach; i < len(s)-reach; i++ {
		if real(sums[i]) < real(sums[best]) {
			best = i
		}
	}
	const part = reach / 2
	speed := cmplx.Phase(fix[best+part]*cmplx.Conj(fix[best-part])) / (2 * part)
	size := cmplx.Abs(fix[best])
	start := cmplx.Phase(fix[best])
	for _, way := range []int{1, -1} {
		phase, turn := start, speed*float64(way)
		for i := best; i >= 0 && i < len(s); i += way {
			fix[i] = cmplx.Rect(size, phase)
			p := s[i] * fix[i]
			off := cmplx.Phase(nearest(p, points) * cmplx.Conj(p))
			turn += lead * off
			phase += turn + follow*off
		}
	}
}

// around returns for each value the sum of those up to reach away, the near ones
// counting most. Repeating a correction from it is safe, which it is not from a sum
// in which all count the same: that answers to fast changes with the wrong sign.
func around(v []complex128, reach int) []complex128 {
	for range 2 {
		out := make([]complex128, len(v))
		var sum complex128
		for i := range min(reach/2, len(v)) {
			sum += v[i]
		}
		for i := range v {
			if k := i + reach/2; k < len(v) {
				sum += v[k]
			}
			if k := i - reach/2 - 1; k >= 0 {
				sum -= v[k]
			}
			out[i] = sum
		}
		v = out
	}
	return v
}

func nearest(v complex128, points []complex128) complex128 {
	best, miss := points[0], math.Inf(1)
	for _, p := range points {
		if d := cmplx.Abs(v - p); d < miss {
			best, miss = p, d
		}
	}
	return best
}

// --- FSK and OOK --------------------------------------------------------------

func measureLevels(x []complex64, rate float64, set Digital) Measurement {
	// The average frequency over half a symbol is the turn of the phase in it; the
	// average level comes from a running sum in the same way.
	total := make([]float64, len(x))
	for i := 1; i < len(x); i++ {
		v := float64(cmplx.Abs(complex128(x[i])))
		if set.Modulation != OOK {
			v = cmplx.Phase(complex128(x[i])*cmplx.Conj(complex128(x[i-1]))) * rate / (2 * math.Pi)
		}
		total[i] = total[i-1] + v
	}
	each := rate / set.SymbolRate
	value := func(at float64) float64 { // at in symbols from x[0]
		sum := func(n float64) float64 {
			n = min(max(n, 0), float64(len(total)-2))
			k := int(n)
			return total[k] + (n-float64(k))*(total[k+1]-total[k])
		}
		return (sum((at+0.25)*each) - sum((at-0.25)*each)) / (each / 2)
	}
	read := func(start, step float64, count int) []float64 {
		out := make([]float64, count)
		for i := range out {
			out[i] = value(start + float64(i)*step)
		}
		return out
	}
	symbols := int(float64(len(x))/each) - 3
	y := read(1, 1./perSymbol, symbols*perSymbol)
	sorted := slices.Sorted(slices.Values(y))
	low, high := sorted[len(sorted)/20], sorted[len(sorted)-1-len(sorted)/20]
	middle, swing := (low+high)/2, max((high-low)/2, 1e-9)
	power := make([]float64, len(y))
	for i, v := range y {
		// Beyond the levels is noise, which must not decide.
		d := min(math.Abs(v-middle)/swing, 1)
		power[i] = d * d
	}
	at := findClock(power)
	eye := read(1+at.start, at.step/perSymbol, (symbols-1)*perSymbol)
	s := make([]float64, symbols-1)
	for i := range s {
		s[i] = eye[i*perSymbol]
	}

	// Fit middle and swing to the nearest levels.
	levels := set.Modulation.Levels()
	closest := func(v float64) float64 {
		return slices.MinFunc(levels, func(a, b float64) int {
			if math.Abs(v-a) < math.Abs(v-b) {
				return -1
			}
			return 1
		})
	}
	for range 10 {
		var n, l, ll, v, lv float64
		for _, y := range s {
			a := closest((y - middle) / swing)
			n, l, ll, v, lv = n+1, l+a, ll+a*a, v+y, lv+a*y
		}
		if d := n*ll - l*l; d > 1e-9 {
			swing = max((n*lv-l*v)/d, 1e-9)
			middle = (v - swing*l) / n
		}
	}
	r := Measurement{Symbols: len(s), SymbolRate: set.SymbolRate / at.step}
	sum, peak := 0.0, 0.0
	sent := make([]complex128, len(s))
	for i, y := range s {
		v := (y - middle) / swing
		a := closest(v)
		sent[i] = complex(a, 0)
		e := math.Abs(v - a)
		sum += e * e
		peak = max(peak, e)
	}
	rms := math.Sqrt(sum / float64(len(s)))
	r.ErrorPct, r.PeakPct, r.fit = 100*rms, 100*peak, rms/set.Modulation.reach()
	r.repeats = repeats(sent)
	if set.Modulation == OOK {
		if middle > 2*swing {
			r.fit = math.Inf(1) // it does not go off, not even halfway
		}
		r.DepthDB = 20 * math.Log10((middle+swing)/max(middle-swing, 1e-3*swing))
	} else {
		r.OffsetHz, r.DeviationHz = middle, swing
	}
	for i := 1; i+3 < len(s) && len(r.Eye) < eyeTraces; i += 2 {
		var a []int16
		for k := range 2*perSymbol + 1 {
			a = append(a, milli((eye[i*perSymbol+k]-middle)/swing))
		}
		r.Eye = append(r.Eye, a)
	}
	return r
}

// --- lines --------------------------------------------------------------------

// strongest returns the strongest frequency in x between two, in turns for each
// value, and how far it stands above the usual. It looks in a transform of size, a
// power of 2.
func strongest(x []complex128, size int, from, to float64) (at, above float64) {
	work := make([]complex128, size)
	n := min(len(x), size)
	for i, v := range x[:n] {
		w := 0.5 - 0.5*math.Cos(2*math.Pi*(float64(i)+0.5)/float64(n))
		work[i] = v * complex(w, 0)
	}
	fft(work)
	level := func(k int) float64 { return cmplx.Abs(work[((k%size)+size)%size]) }
	best := int(math.Ceil(from * float64(size)))
	var all []float64
	for k := best; k <= int(to*float64(size)); k++ {
		all = append(all, level(k))
		if level(k) > level(best) {
			best = k
		}
	}
	if len(all) == 0 {
		return 0, 0
	}
	slices.Sort(all)
	// The top of a parabola through the three highest.
	a, b, c := level(best-1), level(best), level(best+1)
	shift := 0.0
	if d := a - 2*b + c; d < 0 {
		shift = 0.5 * (a - c) / d
	}
	return (float64(best) + shift) / float64(size), b / max(all[len(all)/2], 1e-30)
}

// fft is a fast Fourier transform; the length of x is a power of 2.
func fft(x []complex128) {
	n := len(x)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			x[i], x[j] = x[j], x[i]
		}
	}
	turn := make([]complex128, n/2)
	for i := range turn {
		turn[i] = cmplx.Rect(1, -2*math.Pi*float64(i)/float64(n))
	}
	for size := 2; size <= n; size *= 2 {
		half, stride := size/2, n/size
		for start := 0; start < n; start += size {
			for i := range half {
				a, b := x[start+i], x[start+i+half]*turn[i*stride]
				x[start+i], x[start+i+half] = a+b, a-b
			}
		}
	}
}

// repeats returns how much v repeats itself after some number of values: 1 if exactly.
func repeats(v []complex128) float64 {
	const longest = 40
	var mean complex128
	for _, a := range v {
		mean += a / complex(float64(len(v)), 0)
	}
	most := 0.0
	for lag := 1; lag <= longest && lag < len(v)/2; lag++ {
		var both, all float64
		for i := lag; i < len(v); i++ {
			a, b := v[i]-mean, v[i-lag]-mean
			both += real(a * cmplx.Conj(b))
			all += (real(a*cmplx.Conj(a)) + real(b*cmplx.Conj(b))) / 2
		}
		if all < 0.05*float64(len(v)) {
			return 1 // hardly any changes
		}
		most = max(most, both/all)
	}
	return most
}
