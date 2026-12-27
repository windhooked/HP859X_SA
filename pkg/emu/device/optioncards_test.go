package device

import (
	"math"
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/analog"
	"github.com/windhooked/HP859X_SA/pkg/emu/bus"
)

// port returns writers and a reader for a card's select and data registers.
func port(m *HP8593AMMIO, sel, data uint32) (write func(s, v uint16), read func(s uint16) uint16) {
	write = func(s, v uint16) {
		m.Write(sel, bus.Word, uint32(s))
		m.Write(data, bus.Word, uint32(v))
	}
	read = func(s uint16) uint16 {
		m.Write(sel, bus.Word, uint32(s))
		return uint16(m.Read(data, bus.Word))
	}
	return write, read
}

func near(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s = %g, want %g", what, got, want)
	}
}

func TestCardReader(t *testing.T) {
	m := NewHP8593AMMIO()
	write, read := port(m, 0x75A, 0x758)
	seek := func(addr uint32) {
		write(cardAddrLow, uint16(addr))
		write(cardAddrHigh, uint16(addr>>16))
	}
	if got := read(cardStatus); got != 0 {
		t.Errorf("status with no card = %#x, want 0", got)
	}
	seek(0)
	if got := read(cardRead); got != 0xFF {
		t.Errorf("read with no card = %#x, want 0xFF", got)
	}

	card := NewMemoryCard(128 << 10)
	m.Card.Insert(card)
	if got := read(cardStatus); got != 0x0500 {
		t.Errorf("status = %#x, want 0x0500", got)
	}
	seek(0x1FFFF)
	write(cardWrite, 0x12)
	m.Write(0x758, bus.Word, 0x34) // the next address, which wraps to 0
	if card.Data[0x1FFFF] != 0x12 || card.Data[0] != 0x34 {
		t.Errorf("card holds %#x, %#x, want 0x12, 0x34", card.Data[0x1FFFF], card.Data[0])
	}
	seek(0x1FFFF)
	if a, b := read(cardRead), uint16(m.Read(0x758, bus.Word)); a != 0x12 || b != 0x34 {
		t.Errorf("read back %#x, %#x, want 0x12, 0x34", a, b)
	}

	card.WriteProtected = true
	if got := read(cardStatus); got != 0x0700 {
		t.Errorf("protected status = %#x, want 0x0700", got)
	}
	seek(0)
	write(cardWrite, 0x99)
	if card.Data[0] != 0x34 {
		t.Error("wrote to a protected card")
	}
}

func TestMemoryCardSize(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("a 1000-byte card was accepted")
		}
	}()
	NewMemoryCard(1000)
}

func TestFastADC(t *testing.T) {
	m := NewHP8593AMMIO()
	write, read := port(m, 0x750, 0x752)
	m.FastADC.Video = func(s FastSample) uint16 { return uint16(s.N*4 + 3) }

	write(0x6EE0, 0x00FD)
	near(t, "period", m.FastADC.SamplePeriod(), 150e-9, 1e-12)
	write(0x6EE0, 0x0100)
	near(t, "fastest period", m.FastADC.SamplePeriod(), 50e-9, 1e-12)

	const base, count = 0x3FF0, 100
	write(0x7C60, 0x3FFE-count)
	write(0x3EE0|0x10, 0) // no delay, with a detector option bit
	write(0x5FC3|0x10, base)
	trig := read(0x77E0)
	if trig != base {
		t.Fatalf("trigger address = %#x, want %#x", trig, base)
	}
	write(0x7CA0, trig+20) // past the end of the ring
	for i := 20; i < 23; i++ {
		if got, want := read(0x78E0), uint16(i*4)&0x3FC; got != want {
			t.Errorf("sample %d = %#x, want %#x", i, got, want)
		}
	}
	var at int
	var last FastSample
	m.FastADC.Video = func(s FastSample) uint16 { at, last = s.N, s; return 0 }
	write(0x7CA0, trig-5)
	read(0x78E0)
	if at != -5 {
		t.Errorf("sample before the trigger is number %d, want -5", at)
	}
	if last.Total != count+1 || last.Detector != DetectPositive {
		t.Errorf("sample %+v, want %d in all, positive peak", last, count+1)
	}
	write(0x5FC3|0x8010, base)
	write(0x7C60, 1) // the firmware reuses this register to read
	write(0x7CA0, trig)
	if read(0x78E0); last.Total != count+1 || last.Detector != DetectNegative {
		t.Errorf("sample %+v, want %d in all, negative peak", last, count+1)
	}
	write(0x3EE0, 10)
	write(0x7CA0, trig)
	read(0x78E0)
	if at != 40 {
		t.Errorf("first sample after a delay of 10 is number %d, want 40", at)
	}
}

func TestGateCard(t *testing.T) {
	m := NewHP8593AMMIO()
	write, _ := port(m, 0x76E, 0x76C)
	g := m.Gate
	if g.On() || !g.OpenDuring(0, 0) {
		t.Error("the gate must pass video until it is switched on")
	}
	write(0x0D, 1000)
	write(0x0B, 2000)
	for _, c := range []struct {
		name    string
		control uint16
		input   *PulseTrain
		t0, t1  float64
		want    bool
	}{
		{"no input", 0x00, nil, 0, 1, false},
		{"no input, active low level", 0x22, nil, 0, 0, true},
		{"before the delay", 0x00, &PulseTrain{10e-3, 4e-3}, 0, 0.9e-3, false},
		{"open", 0x00, &PulseTrain{10e-3, 4e-3}, 2e-3, 2e-3, true},
		{"after the length", 0x00, &PulseTrain{10e-3, 4e-3}, 3.5e-3, 9e-3, false},
		{"next period", 0x00, &PulseTrain{10e-3, 4e-3}, 12e-3, 12e-3, true},
		{"opens within the point", 0x00, &PulseTrain{10e-3, 4e-3}, 5e-3, 11.5e-3, true},
		{"falling edge", 0x20, &PulseTrain{10e-3, 4e-3}, 5.5e-3, 5.5e-3, true},
		{"falling edge, too early", 0x20, &PulseTrain{10e-3, 4e-3}, 4.5e-3, 4.5e-3, false},
		{"high level", 0x02, &PulseTrain{10e-3, 4e-3}, 3.9e-3, 3.9e-3, true},
		{"low level", 0x22, &PulseTrain{10e-3, 4e-3}, 3.9e-3, 3.9e-3, false},
	} {
		write(0x0E, c.control)
		g.Input = c.input
		if got := g.OpenDuring(c.t0, c.t1); got != c.want {
			t.Errorf("%s: open = %v, want %v", c.name, got, c.want)
		}
	}
	write(0x0E, 0)
	write(0x0B, 0)
	g.Input = &PulseTrain{10e-3, 4e-3}
	if g.OpenDuring(0, 1) {
		t.Error("a zero-length gate opened")
	}
}

func TestTVTriggerCard(t *testing.T) {
	m := NewHP8593AMMIO()
	write, _ := port(m, 0x756, 0x754)
	c := m.TV
	arm := func(control, line uint16) {
		write(0xFFFB, 0xA000)
		write(0xFFFE, control)
		write(0xFFFB, 0x7000|line)
	}
	// wait returns the time until the trigger fires, or -1.
	wait := func() float64 {
		const dt = 10e-6
		for i := 0; i < 10000; i++ {
			if !c.Waiting() {
				return float64(i) * dt
			}
			c.Advance(dt)
		}
		return -1
	}
	write(0xFFFF, 0) // selects nothing
	if c.Waiting() {
		t.Error("waiting before it is armed")
	}

	const negNTSC, negPAL = 0x0882, 0x2882
	arm(negNTSC, 18)
	if c.Line() != 17 || c.PAL() {
		t.Errorf("line %d, PAL %v, want 17, false", c.Line(), c.PAL())
	}
	if got := wait(); got != -1 {
		t.Errorf("triggered after %g s with no signal", got)
	}

	line, field := (&TVSignal{}).timing()
	for _, tc := range []struct {
		name          string
		sig           TVSignal
		control, line uint16
		first, period float64 // seconds, or first = -1
	}{
		{"every field", TVSignal{}, negNTSC, 18, 17 * line, field},
		{"odd field", TVSignal{}, negNTSC, 18 | 0x800, 17 * line, 2 * field},
		{"even field", TVSignal{}, negNTSC, 18 | 0x400, 17*line + field, 2 * field},
		{"wrong polarity", TVSignal{Positive: true}, negNTSC, 18, -1, 0},
		{"wrong standard", TVSignal{PAL: true}, negNTSC, 18, -1, 0},
		{"PAL", TVSignal{PAL: true}, negPAL, 20, 17 * 64e-6, 20e-3},
	} {
		c.Signal, c.phase = &tc.sig, 0
		arm(tc.control, tc.line)
		got := wait()
		near(t, tc.name+": first trigger", got, tc.first, 20e-6)
		if got < 0 {
			continue
		}
		c.Advance(1e-3)
		for _, mode := range []uint16{0x1000, 0x5000, 0x7000} { // as before each sweep
			write(0xFFFB, mode|tc.line)
			if !c.Waiting() {
				t.Errorf("%s: mode %#x does not hold off the sweep", tc.name, mode)
			}
		}
		near(t, tc.name+": period", wait()+1e-3, tc.period, 30e-6)
	}
	write(0xFFFB, 0xA000)
	if c.Waiting() {
		t.Error("waiting after it was switched off")
	}
}

func TestQuasiPeakCard(t *testing.T) {
	m := NewHP8593AMMIO()
	write, _ := port(m, 0x762, 0x760)
	q := m.QP
	write(0xFFFE, 0x0801)
	if q.On() {
		t.Error("on in peak detection")
	}
	write(0xFFFE, 0x080D)
	if !q.On() {
		t.Error("off in quasi-peak detection")
	}
	for _, c := range []struct {
		timing          uint16
		charge, release float64
	}{{0x2000, 45e-3, 500e-3}, {0x4000, 1e-3, 160e-3}, {0x8000, 1e-3, 550e-3}} {
		write(0xFFFB, c.timing)
		if a, b := q.TimeConstants(); a != c.charge || b != c.release {
			t.Errorf("%#x: %g, %g s, want %g, %g", c.timing, a, b, c.charge, c.release)
		}
	}
	// One charge time constant reaches 63% of the voltage, -3.98 dB; one
	// discharge time constant loses 8.69 dB.
	q.reset()
	near(t, "charge", q.Detect(-20, 1e-3), -23.98, 0.01)
	near(t, "settled", q.Detect(-20, 1), -20, 0.01)
	near(t, "discharge", q.Detect(-200, 550e-3), -28.69, 0.01)
	write(0xFFFB, 0x8000|qpGain)
	near(t, "gain", q.Detect(-20, 1), 0, 0.01)
}

func TestNarrowBandCard(t *testing.T) {
	m := NewHP8593AMMIO()
	w := func(v uint32) { m.Write(0x740, bus.Word, v) }
	for code, want := range map[uint32]float64{0xF1: 300, 0xE9: 200, 0xE1: 100, 0x91: 30, 0x81: 10} {
		w(0x9700 | code)
		w(0x9600 | code)
		if hz, ok := m.NBW.RBW(); !ok || hz != want {
			t.Errorf("code %#x: %g Hz, %v, want %g", code, hz, ok, want)
		}
	}
	w(0x9781)
	w(0x8B64) // an alignment DAC, which leaves the filter alone
	w(0x9681)
	if hz, _ := m.NBW.RBW(); hz != 10 || m.NBW.dacs[0xB] != 0x64 {
		t.Errorf("after a DAC load: %g Hz, DAC %#x", hz, m.NBW.dacs[0xB])
	}
	for _, v := range []uint32{0xF681, 0xD681, 0xB681} {
		w(v)
		if _, ok := m.NBW.RBW(); ok {
			t.Errorf("%#x: not bypassed", v)
		}
	}
}

func TestTrackingGenerator(t *testing.T) {
	m := NewHP8593AMMIO()
	write, read := port(m, 0x766, 0x764)
	g := m.TG
	if read(tgStatus) != 0 {
		t.Error("status must read zero while levelled")
	}
	g.Unlevelled = true
	if read(tgStatus) == 0 {
		t.Error("no fault reported")
	}
	write(tgControl, 0x0088)
	if !g.On() {
		t.Error("off after it was switched on")
	}
	write(tgLevel, 3200)
	near(t, "level", g.LevelDBm(), -10, 1e-9)
	write(tgLevel, 0x2000|(3200+268))
	near(t, "attenuated level", g.LevelDBm(), -25, 0.01)
	write(tgControl, 0x0008)
	if g.On() {
		t.Error("on after it was switched off")
	}
}

func TestOptionCardsShapeVideo(t *testing.T) {
	m := setReceiver(map[uint32]uint32{ // 0-2.9 GHz in a 1 MHz bandwidth
		regFM: 0x087E, regFine: 0x0818, regCoarse: 0x08E8, regSpan: 0x0B71,
		regSweep: 0x818C, regCalAtten: 0x6A00, regBandwidth: 0xA5FF,
	})
	s := m.Sweep
	s.NoiseAmpDB = 0
	s.SweepTime = func() float64 { return 401e-3 } // 1 ms a point
	const peak = 41                                // the bucket with the calibrator
	near(t, "calibrator", s.LevelAt(peak), -20, 0.1)

	m.Write(0x740, bus.Word, 0x9791)
	m.Write(0x740, bus.Word, 0x9691)
	near(t, "calibrator in 30 Hz", s.LevelAt(peak), -20, 0.1)
	m.Write(0x740, bus.Word, 0xF691)

	m.TG.Through = true
	write, _ := port(m, 0x766, 0x764)
	write(tgLevel, 0x2000|3200)
	before := s.LevelAt(200)
	write(tgControl, 0x0088)
	if near(t, "through", s.LevelAt(200), -26, 0.1); before > -80 {
		t.Errorf("level %g dBm with the generator off", before)
	}

	gate, _ := port(m, 0x76E, 0x76C)
	m.Gate.Input = &PulseTrain{Period: 100e-3, Width: 50e-3}
	gate(0x0B, 10000)
	gate(0x0E, 0)
	reading := func(p int) uint16 {
		s.PosFunc = func() (int, bool) { return p, true }
		return s.DetectADC()
	}
	if in, out := reading(105), reading(150); in == 0 || out != 0 {
		t.Errorf("gated readings %d, %d, want signal then none", in, out)
	}
	gate(0x0E, 1)

	write(tgControl, 0)
	qp, _ := port(m, 0x762, 0x760)
	qp(0xFFFE, 0x080D)
	qp(0xFFFB, 0x8000)
	s.Spectrum = analog.SpectrumModel{RBWHz: 1e6, Signals: []analog.Signal{{Hz: 300e6, DBm: -20}}}
	var trace [401]uint16
	for p := range trace {
		trace[p] = reading(p)
		if again := reading(p); again != trace[p] {
			t.Fatalf("point %d changed from %d to %d on a second read", p, trace[p], again)
		}
	}
	if trace[peak-1] != 0 || trace[peak+100] == 0 || trace[peak+100] >= trace[peak+1] {
		t.Errorf("quasi-peak trace %d, %d, %d: want a slow decay after the peak",
			trace[peak-1], trace[peak+1], trace[peak+100])
	}
}

func TestConverterReferences(t *testing.T) {
	m := NewHP8593AMMIO()
	m.SweepActive = true
	s := m.Sweep
	s.Spectrum = analog.SpectrumModel{RBWHz: 1e6, Signals: []analog.Signal{{Hz: 1.45e9, DBm: 10}}}
	for _, c := range []struct {
		input      uint32
		main, fast uint16
	}{{0x4182, adcGround, 0}, {0x4083, adcRef, 0x3FF}, {0x4382, (adcGround + adcRef) / 2, 0}} {
		m.Write(0x200, bus.Word, c.input)
		if got := uint16(m.Read(0x200, bus.Word)); got != c.main {
			t.Errorf("input %#x reads %#x, want %#x", c.input, got, c.main)
		}
		if got := s.FastVideo(FastSample{}); got != c.fast {
			t.Errorf("input %#x fast reads %#x, want %#x", c.input, got, c.fast)
		}
	}
	m.Write(0x200, bus.Word, 0xD082)
	s.PosFunc = func() (int, bool) { return 200, true }
	if got := uint16(m.Read(0x200, bus.Word)); got != adcRef {
		t.Errorf("full-scale video reads %#x, want %#x", got, adcRef)
	}
	if got := s.FastVideo(FastSample{}); got < 0x3FC {
		t.Errorf("full-scale fast video reads %#x", got)
	}
}
