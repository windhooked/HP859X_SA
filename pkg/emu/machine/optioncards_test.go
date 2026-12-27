package machine_test

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/analog"
	"github.com/windhooked/HP859X_SA/pkg/emu/device"
	"github.com/windhooked/HP859X_SA/pkg/emu/machine"
	"github.com/windhooked/HP859X_SA/pkg/emu/romloader"
)

// bench drives a booted instrument over HP-IB.
type bench struct {
	*machine.Machine
	t *testing.T
}

func newBench(t *testing.T, setup func(*machine.Machine)) bench {
	t.Helper()
	if testing.Short() {
		t.Skip("boots to the operating loop")
	}
	rom, err := romloader.LoadDir(eepromDir(t))
	if err != nil {
		t.Fatal(err)
	}
	return bootBench(t, rom, setup)
}

func bootBench(t *testing.T, rom []byte, setup func(*machine.Machine)) bench {
	t.Helper()
	m, err := machine.New8593A(rom)
	if err != nil {
		t.Fatal(err)
	}
	if setup != nil {
		setup(m)
	}
	m.CPU.Reset()
	m.BootToOperatingWithSweep(100_000_000)
	b := bench{m, t}
	b.query("ID?;")
	b.send("SNGLS;")
	return b
}

func (b bench) send(cmd string) {
	b.t.Helper()
	if !b.HPIBWrite(cmd, 200_000_000) {
		b.t.Fatalf("%s: not accepted", cmd)
	}
	b.RunHPIB(20_000_000, nil)
}

func (b bench) query(cmd string) string {
	b.t.Helper()
	r, ok := b.HPIBQuery(cmd, 200_000_000)
	if !ok {
		b.t.Fatalf("%s: no complete reply, got %q", cmd, r)
	}
	return strings.TrimSpace(string(r))
}

// sweep sends cmd, takes a sweep and returns trace A in dBm.
func (b bench) sweep(cmd string) []float64 {
	b.t.Helper()
	b.send(cmd + "TS;")
	fields := strings.Split(b.query("TRA?;"), ",")
	if len(fields) != 401 {
		b.t.Fatalf("%s: trace has %d points", cmd, len(fields))
	}
	trace := make([]float64, len(fields))
	for i, f := range fields {
		v, err := strconv.ParseFloat(strings.TrimSpace(f), 64)
		if err != nil {
			b.t.Fatal(err)
		}
		trace[i] = v
	}
	return trace
}

func (b bench) near(what string, got, want, tol float64) {
	b.t.Helper()
	if math.Abs(got-want) > tol {
		b.t.Errorf("%s = %.2f dBm, want %.2f", what, got, want)
	}
}

// share returns the fraction of points above a level.
func share(trace []float64, level float64) float64 {
	n := 0
	for _, v := range trace {
		if v > level {
			n++
		}
	}
	return float64(n) / float64(len(trace))
}

func peak(trace []float64) float64 {
	p := math.Inf(-1)
	for _, v := range trace {
		p = math.Max(p, v)
	}
	return p
}

func TestMemoryCardOption(t *testing.T) {
	b := newBench(t, func(m *machine.Machine) { m.MMIO.Card.Insert(device.NewMemoryCard(32 << 10)) })
	b.send("FORMAT %TSTVOL%;")
	b.send("MSI CARD;CF 300MZ;SP 10MZ;")
	b.send("STOR s,%sSETUP%;")
	b.send("STOR t,%tTRACE%,TRA;")
	if cat := b.query("CAT *,CARD;"); !strings.Contains(cat, "TSTVOL  128") ||
		!strings.Contains(cat, "sSETUP") || !strings.Contains(cat, "tTRACE") {
		t.Errorf("catalog after storing: %q", cat)
	}
	b.send("CF 1GZ;")
	b.send("LOAD %sSETUP%;")
	if got := b.query("CF?;"); got != "300000000" {
		t.Errorf("centre frequency after recall = %s", got)
	}
	b.send("PURGE %sSETUP%;")
	if cat := b.query("CAT *,CARD;"); strings.Contains(cat, "sSETUP") || !strings.Contains(cat, "tTRACE") {
		t.Errorf("catalog after purging: %q", cat)
	}
	if got := b.query("ERR?;"); got != "0,0,0,0" {
		t.Errorf("errors %s", got)
	}
}

// TestFastADCOption takes 50 µs zero-span sweeps with the card and with the
// digital demodulator, which the firmware prefers.
func TestFastADCOption(t *testing.T) {
	const noDemod = 0x2000
	for name, strap := range map[string]uint16{"card": noDemod, "digital demodulator": 0} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, func(m *machine.Machine) { m.MMIO.SystemID[3] = strap })
			b.sweep("SP 0HZ;ST 50US;")
			tone := func(dBm float64) {
				hz := b.MMIO.Sweep.Tune.TunedHz()
				b.MMIO.Sweep.Spectrum.Signals = []analog.Signal{{Hz: hz, DBm: dBm}}
			}
			for _, dBm := range []float64{-10, -40} {
				tone(dBm)
				b.near("level", b.sweep("")[200], dBm, 0.5)
			}
			b.MMIO.Gate.Input = &device.PulseTrain{Period: 20e-6, Width: 5e-6}
			got := share(b.sweep("GATE ON;GD 1US;GL 10US;"), -60)
			if got < 0.4 || got > 0.65 {
				t.Errorf("signal on %.0f%% of a trace gated half the time", got*100)
			}
		})
	}
}

// TestNegativePeakDetector compares DET NEG, which the firmware leaves to a fast
// converter in any span, with DET POS. The second span crosses bands, so the
// firmware sweeps it in two segments.
func TestNegativePeakDetector(t *testing.T) {
	const noDemod = 0x2000
	for name, strap := range map[string]uint16{"card": noDemod, "digital demodulator": 0} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, func(m *machine.Machine) { m.MMIO.SystemID[3] = strap })
			b.MMIO.Sweep.Spectrum.Signals = []analog.Signal{{Hz: 2.86e9, DBm: -20}, {Hz: 2.98e9, DBm: -20}}
			for _, c := range []struct {
				cmd   string
				tones []int
			}{
				{"CF 300MZ;SP 10MZ;RB 1MZ;", []int{200}},
				{"FA 2.8GZ;FB 3GZ;RB 3MZ;", []int{120, 360}},
				{"ST 100MS;", []int{120, 360}},
			} {
				pos := b.sweep(c.cmd + "DET POS;")
				neg := b.sweep("DET NEG;")
				for _, p := range c.tones {
					b.near(c.cmd+" highest", peak(pos[p-3:p+4]), -20, 0.5)
					b.near(c.cmd+" lowest", peak(neg[p-3:p+4]), -20.5, 1)
				}
				if h, l := mean(pos), mean(neg); l > h-1 {
					t.Errorf("%s mean %.1f dBm with DET NEG, %.1f with DET POS", c.cmd, l, h)
				}
			}
			if got := b.query("DET?;"); got != "NEG" {
				t.Errorf("DET? = %s", got)
			}
		})
	}
}

func mean(trace []float64) float64 {
	sum := 0.0
	for _, v := range trace {
		sum += v
	}
	return sum / float64(len(trace))
}

func TestTimeGateOption(t *testing.T) {
	b := newBench(t, func(m *machine.Machine) {
		m.MMIO.Gate.Input = &device.PulseTrain{Period: 40e-3, Width: 10e-3}
	})
	for _, c := range []struct {
		cmd  string
		want float64
	}{
		{"ST 100MS;", 1},
		{"GATE ON;GD 1MS;GL 10MS;", 0.30}, // open 1-11, 41-51 and 81-91 ms
		{"GATECTL LEVEL;", 0.30},
		{"GP NEG;", 0.70},
		{"GATE OFF;", 1},
	} {
		if got := share(b.sweep(c.cmd), -75); math.Abs(got-c.want) > 0.03 {
			t.Errorf("%s: signal on %.2f of the trace, want %.2f", c.cmd, got, c.want)
		}
	}
}

func TestNarrowBandwidthOption(t *testing.T) {
	b := newBench(t, nil)
	b.send("FA 100MZ;FB 500MZ;")
	for cmd, want := range map[string]float64{"300": 300, "100": 100, "30": 30, "10": 10} {
		trace := b.sweep("RB " + cmd + "HZ;VB 3KHZ;ST 100MS;")
		if hz, ok := b.MMIO.NBW.RBW(); !ok || hz != want {
			t.Errorf("RB %s: card at %g Hz, in circuit %v", cmd, hz, ok)
		}
		b.near("calibrator at RB "+cmd, peak(trace), -20, 0.5)
		if got := share(trace, -75); got > 0.02 {
			t.Errorf("RB %s: noise on %.0f%% of the trace", cmd, got*100)
		}
	}
	trace := b.sweep("RB 1MZ;")
	if _, ok := b.MMIO.NBW.RBW(); ok || share(trace, -75) < 0.95 {
		t.Error("the card stayed in circuit at 1 MHz")
	}
}

func TestQuasiPeakOption(t *testing.T) {
	b := newBench(t, nil)
	const after = 100 // points past the calibrator
	sharp := b.sweep("FA 150MZ;FB 2.9GZ;RB 1MZ;ST 1SC;DET POS;")
	at := highest(sharp)
	b.near("peak-detected level after the calibrator", sharp[at+after], -66, 2)
	trace := b.sweep("DET QPD;")
	// One 2.5 ms point against a 1 ms charge time falls 0.74 dB short.
	b.near("calibrator", trace[at], -20.74, 0.5)
	// 100 of 401 points in 1 s against a 550 ms time constant.
	b.near("quasi-peak level after the calibrator", trace[at+after], -20.74-8.69*100/401/0.55, 1)
	b.near("with gain", b.sweep("QPGAIN ON;")[at+after]-trace[at+after], 20, 0.5)
	if b.sweep("DET POS;"); b.MMIO.QP.On() {
		t.Error("the detector stayed on")
	}
}

func TestTVTriggerOption(t *testing.T) {
	b := newBench(t, nil)
	b.send("CONTS;SP 0HZ;ST 20MS;TVSTND NTSC;TVSYNC NEG;TVLINE 17;TM TV;")
	// held counts how often the sweep is found waiting for a trigger.
	held := func() (n int) {
		for i := 0; i < 300; i++ {
			b.RunHPIB(100_000, nil)
			if b.MMIO.TV.Waiting() {
				n++
			}
		}
		return n
	}
	if n := held(); n != 300 {
		t.Errorf("no signal: waiting %d of 300 times", n)
	}
	if got := b.MMIO.TV.Line(); got != 17 {
		t.Errorf("line %d, want 17", got)
	}
	b.query("ID?;") // still answers while it waits
	b.MMIO.TV.Signal = &device.TVSignal{}
	if n := held(); n == 0 || n > 150 {
		t.Errorf("with a signal: waiting %d of 300 times", n)
	}
	b.send("TVSTND PAL;")
	if n := held(); n != 300 || !b.MMIO.TV.PAL() {
		t.Errorf("NTSC signal, PAL card: waiting %d of 300 times", n)
	}
	b.send("TM FREE;")
	if n := held(); n != 0 {
		t.Errorf("free run: waiting %d of 300 times", n)
	}

	// TS holds up the bus until the sweep has been triggered and is complete.
	b.send("SNGLS;TVSTND NTSC;")
	b.MMIO.TV.Signal = nil
	if b.HPIBWrite("TM TV;TS;CF 2GZ;", 60_000_000) {
		t.Error("took commands during a sweep that had not been triggered")
	}
	b.MMIO.TV.Signal = &device.TVSignal{}
	if got := b.query("CF?;"); got != "2000000000" {
		t.Errorf("centre frequency after the trigger = %s", got)
	}
}

func TestTrackingGeneratorOption(t *testing.T) {
	b := newBench(t, func(m *machine.Machine) { m.MMIO.TG.Through = true })
	if got := b.sweep("")[200]; got > -60 || b.MMIO.TG.On() {
		t.Errorf("level %.2f dBm before the output is on", got)
	}
	for cmd, want := range map[string]float64{"-10": -10, "-18": -18, "-66": -66} {
		b.sweep("SRCPWR " + cmd + "DB;")
		b.near("output", b.MMIO.TG.LevelDBm(), want, 0.5)
	}
	b.near("through", b.sweep("SRCPWR -10DB;")[200], -10, 0.5)
	if b.sweep("SRCPWR OFF;"); b.MMIO.TG.On() {
		t.Error("the output stayed on")
	}
}
