package machine_test

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/analog"
	"github.com/windhooked/HP859X_SA/pkg/emu/bus"
	"github.com/windhooked/HP859X_SA/pkg/emu/device"
	"github.com/windhooked/HP859X_SA/pkg/emu/machine"
	"github.com/windhooked/HP859X_SA/pkg/emu/romloader"
)

func (b bench) number(cmd string) float64 {
	b.t.Helper()
	v, err := strconv.ParseFloat(b.query(cmd), 64)
	if err != nil {
		b.t.Fatalf("%s: %v", cmd, err)
	}
	return v
}

func highest(trace []float64) int {
	at := 0
	for i, v := range trace {
		if v > trace[at] {
			at = i
		}
	}
	return at
}

// The marker counter stops the sweep at the marker to count the signal there. It
// reads the signal's frequency, not the marker's, and leaves the trace as it was.
func TestMarkerCounter(t *testing.T) {
	b := newBench(t, func(m *machine.Machine) {
		m.MMIO.Sweep.Spectrum.Signals = []analog.Signal{{Hz: 1.2345678e9, DBm: -25}, {Hz: 5.0123e9, DBm: -15}}
	})
	b.send("IP;SNGLS;MKFC ON;")
	for _, c := range []struct {
		setup  string
		marker string
		want   float64 // hertz
		tol    float64
		peak   int // trace point of the signal
	}{
		{"CF 300MZ;SP 1MZ;", "300MZ", 300e6, 200, 200},
		{"CF 302MZ;SP 10MZ;", "300.03MZ", 300e6, 1000, 120},
		{"CF 1.2345678GZ;SP 200KZ;", "1.2345678GZ", 1.2345678e9, 50, 200},
		{"CF 5.0123GZ;SP 10MZ;", "5.0123GZ", 5.0123e9, 1000, 200},
	} {
		trace := b.sweep(c.setup + "TS;MKN " + c.marker + ";")
		if got := b.number("MKF?;"); math.Abs(got-c.want) > c.tol {
			t.Errorf("%s: counted %.0f Hz, want %.0f", c.setup, got, c.want)
		}
		if got := highest(trace); got < c.peak-1 || got > c.peak+1 {
			t.Errorf("%s: signal at point %d, want %d", c.setup, got, c.peak)
		}
	}
}

// CAL FREQ finds the constants of an instrument that is not what the firmware
// assumes, from the signals at 0 Hz and at multiples of 300 MHz.
func TestCalFreq(t *testing.T) {
	b := newBench(t, nil)
	unit := device.DefaultUnit()
	c := &unit.Tuning
	c.OffsetHz += 3e6
	c.CountsPerHz *= 1.004
	c.MainSpanPerHz *= 1.02
	c.FMGain = [2]float64{c.FMGain[0] * 0.96, c.FMGain[1] * 1.05}
	c.FMSpanPerHz = [2]float64{c.FMSpanPerHz[0] * 1.03, c.FMSpanPerHz[1] * 0.97}
	unit.NarrowBand.Poles = [4]int{110, 140, 120, 135}
	b.MMIO.SetUnit(unit)

	b.HPIBWrite("CAL FREQ;", 200_000_000)
	if _, ok := b.HPIBQuery("ERR?;", 3_000_000_000); !ok {
		t.Fatal("CAL FREQ does not end")
	}
	long := func(a uint32) uint32 { return b.Bus.Read(b.Working(a), bus.Long) }
	float := func(a uint32) float64 {
		v := long(a)
		return math.Ldexp(float64(int32(v)>>8)/(1<<23), int(int8(v)))
	}
	for _, v := range []struct {
		name           string
		got, want, tol float64
	}{
		{"LO offset", float64(long(0xFF9F5C)), c.OffsetHz, 1e-3},
		{"LO slope", float(0xFF9F44), c.CountsPerHz, 1e-4},
		{"main coil span", float(0xFF9F40), c.MainSpanPerHz, 5e-3},
		{"FM coil gain, high range", float(0xFF9F48), c.FMGain[1], 5e-3},
		{"FM coil gain, low range", float(0xFF9F4C), c.FMGain[0], 5e-3},
		{"FM coil span, high range", float(0xFF9F3C), c.FMSpanPerHz[1], 5e-3},
		{"FM coil span, low range", float(0xFF9F50), c.FMSpanPerHz[0], 5e-3},
	} {
		if math.Abs(v.got/v.want-1) > v.tol {
			t.Errorf("%s = %g, want %g", v.name, v.got, v.want)
		}
	}

	// It tunes the poles of the narrow bandwidth card too.
	for i, want := range unit.NarrowBand.Poles {
		if got := int(b.Bus.Read(b.Working(0xFF9F68+uint32(i)), bus.Byte)); got < want-2 || got > want+2 {
			t.Errorf("POLE%d = %d, want %d", i, got, want)
		}
	}

	// The narrowest spans need the last of the constants: it is 0 before calibration.
	trace := b.sweep("IP;SNGLS;CF 300MZ;SP 20KZ;RB 1KZ;")
	if at := highest(trace); at < 199 || at > 201 || trace[400] > -70 {
		t.Errorf("20 kHz span: signal at point %d, %.1f dBm at the end", at, trace[400])
	}
}

// setSpanConstant gives the firmware the one constant from CAL FREQ that CAL AMP
// cannot do without: spans below 50 kHz stand still while it is 0.
func (b bench) setSpanConstant(perHz float64) {
	fraction, exponent := math.Frexp(perHz)
	b.Bus.Write(b.Working(0xFF9F50), bus.Long, uint32(int32(fraction*(1<<23)))<<8|uint32(uint8(exponent)))
}

// calFails runs CAL AMP to the end. The firmware reports a failed calibration
// as broken hardware in the status byte.
func (b bench) calFails(cmd string) bool {
	b.t.Helper()
	const broken = 8
	b.send("RQS 8;")
	b.HPIBWrite(cmd, 200_000_000)
	reply, ok := b.HPIBQuery("STB?;", 6_000_000_000)
	if !ok {
		b.t.Fatalf("%s does not end", cmd)
	}
	status, err := strconv.Atoi(strings.TrimSpace(string(reply)))
	if err != nil {
		b.t.Fatal(err)
	}
	return status&broken != 0
}

// Without the constants from CAL FREQ, CAL AMP loses the signal in a 50 kHz span
// and says so.
func TestCalAmpNeedsCalFreq(t *testing.T) {
	b := newBench(t, nil)
	b.send("IP;SNGLS;")
	if !b.calFails("CAL AMP;") {
		t.Error("CAL AMP reports no failure")
	}
}

// calAmp runs CAL AMP on an instrument and returns the words it leaves in memory.
func (b bench) calAmp(unit device.Unit) (word func(addr uint32, i int) float64) {
	b.t.Helper()
	b.MMIO.SetUnit(unit)
	b.send("IP;SNGLS;")
	b.setSpanConstant(unit.Tuning.FMSpanPerHz[0])
	if b.calFails("CAL AMP;") {
		b.t.Error("CAL AMP reports a failure")
	}
	return func(addr uint32, i int) float64 {
		return float64(int16(b.Bus.Read(b.Working(addr+2*uint32(i)), bus.Word)))
	}
}

// CAL AMP finds the gain and bandwidth errors of an instrument.
func TestCalAmp(t *testing.T) {
	b := newBench(t, func(m *machine.Machine) {
		m.MMIO.SystemID[2] |= 1 << 10 // no narrow bandwidth card: see TestCalAmpNarrowBand
	})
	unit := device.DefaultUnit()
	unit.GainDAC[0] = 0x8C
	unit.Bandwidths = device.BandwidthTable{
		LC:      []device.FilterPoint{{DAC: 47, Hz: 100e3}, {DAC: 101, Hz: 300e3}, {DAC: 172, Hz: 1e6}, {DAC: 222, Hz: 3e6}, {DAC: 244, Hz: 5e6}},
		Crystal: []device.FilterPoint{{DAC: 40, Hz: 30e3}, {DAC: 97, Hz: 10e3}, {DAC: 150, Hz: 3e3}, {DAC: 206, Hz: 1e3}},
	}
	g := &unit.Gain
	g.StepGain = [10]float64{0, 0.3, -0.2, 0.25, 0.4, -0.3, -0.3, -0.3, -0.3, -0.3} // the rest are not measured
	g.Attenuator = [8]float64{0.4, 0, -0.3, 0.2, 0.5, -0.2, 0.3, 0.6}
	g.LC = map[int]float64{47: 0.3, 101: -0.2, 172: 0.4, 222: 0.5, 244: -0.4}
	g.Crystal = map[int]float64{40: 0.2, 97: -0.3, 150: 0, 206: 0.6}
	unit.LogDB = make([]float64, 129)
	for i := range unit.LogDB {
		unit.LogDB[i] = 0.4 * math.Sin(float64(i)/12)
	}
	word := b.calAmp(unit)

	near := func(what string, got, want, tol float64) {
		t.Helper()
		if math.Abs(got-want) > tol {
			t.Errorf("%s = %g, want %g", what, got, want)
		}
	}
	near("gain DAC", float64(b.Bus.Read(b.Working(0xFF9ECD), bus.Byte)), float64(unit.GainDAC[0]), 1)
	// Errors are in hundredths of a dB, against the 3 kHz filter and the step gain
	// at a reference level of -10 dBm.
	for i, p := range unit.Bandwidths.LC {
		near(fmt.Sprintf("%.0f Hz filter DAC", p.Hz), float64(b.Bus.Read(b.Working(0xFF9EF8+20+2*uint32(i)), bus.Byte)), float64(p.DAC), 2)
		near(fmt.Sprintf("%.0f Hz filter error", p.Hz), word(0xFF9ED8, 10+i), 100*g.LC[p.DAC], 4)
	}
	for i, p := range unit.Bandwidths.Crystal {
		near(fmt.Sprintf("%.0f Hz filter DAC", p.Hz), float64(b.Bus.Read(b.Working(0xFF9EF9+18-2*uint32(i)), bus.Byte)), float64(p.DAC), 2)
		near(fmt.Sprintf("%.0f Hz filter error", p.Hz), word(0xFF9ED8, 9-i), 100*g.Crystal[p.DAC], 4)
	}
	for i, dB := range g.StepGain {
		near(fmt.Sprintf("step gain %d error", i), word(0xFF9F18, i), 100*(dB-g.StepGain[1]), 4)
	}
	for i, dB := range g.Attenuator[:7] { // at 70 dB the noise adds to the signal
		near(fmt.Sprintf("%d dB attenuator error", 10*i), word(0xFF9F2C, i), 100*dB, 6)
	}
	for i := 32; i < len(unit.LogDB); i += 8 { // from 20 dB above the bottom of the screen
		near(fmt.Sprintf("log amplifier error %d", i), word(0xFFA096, i), 100*unit.LogDB[i], 10)
	}
}

// CAL AMP aligns the narrow bandwidth card. To save time this skips to that part,
// at ROM 0x48EF6, from the start of the measurements that TestCalAmp covers.
func TestCalAmpNarrowBand(t *testing.T) {
	rom, err := romloader.LoadDir(eepromDir(t))
	if err != nil {
		t.Fatal(err)
	}
	b := bootBench(t, rom, nil)
	copy(rom[0x488AA:], []byte{0x60, 0x00, 0x06, 0x4A}) // BRA.W

	unit := device.DefaultUnit()
	n := &unit.NarrowBand
	n.Filters = [5]device.NarrowBandFilter{
		{Gain: 90, Pole2Q: 100, Pole3Q: 150}, {Gain: 152, Pole2Q: 128, Pole3Q: 128}, {Gain: 120, Pole2Q: 165, Pole3Q: 165},
		{Gain: 95, Pole2Q: 170, Pole3Q: 170}, {Gain: 108, Pole2Q: 90, Pole3Q: 90},
	}
	n.Notch, n.DCLog = 110, 118
	b.calAmp(unit)

	if at := int(b.Bus.Read(b.Working(0xFF9F65), bus.Byte)); at < n.Notch-4 || at > n.Notch+4 {
		t.Errorf("notch DAC %d, want %d", at, n.Notch)
	}
	// Every filter now has its proper width and level.
	b.send("CF 300MZ;")
	for _, c := range []struct {
		filter         string
		hz, tol        float64
		span           string
		spanHz, downDB float64
	}{
		{"300HZ", 300, 0.06, "1KZ", 1e3, 3},
		{"200HZ", 200, 0.08, "1KZ", 1e3, 6},
		{"100HZ", 100, 0.06, "400HZ", 400, 3},
		{"30HZ", 30, 0.08, "120HZ", 120, 3},
	} {
		trace := b.sweep("SP " + c.span + ";RB " + c.filter + ";VB 3KHZ;")
		top := peak(trace)
		b.near("calibrator at RB "+c.filter, top, -20, 0.5)
		wide := share(trace, top-c.downDB) * c.spanHz
		if math.Abs(wide/c.hz-1) > c.tol {
			t.Errorf("RB %s is %.0f Hz wide", c.filter, wide)
		}
	}
	// So does the bottom of its log scale.
	b.near("calibrator 65 dB down", peak(b.sweep("RB 300HZ;SP 1KZ;AT 50DB;RL 45DM;")), -20, 1)
}

// CAL YTF makes the preselector follow the tuning, with lines of the comb
// generator from 3 to 22 GHz.
func TestCalYTF(t *testing.T) {
	b := newBench(t, nil)
	unit := device.DefaultUnit()
	unit.Preselector.HzPerCount *= 1.015
	unit.Preselector.OffsetHz -= 50e6
	unit.Preselector.SpanHzPerCount *= 1.02
	b.MMIO.SetUnit(unit)

	// worst returns the highest loss in sweeps over each band.
	worst := func() (loss float64) {
		for _, band := range []string{"HNLOCK 1;FA 3GZ;FB 6.4GZ;", "HNLOCK 2;FA 6.1GZ;FB 12.7GZ;", "HNLOCK 3;FA 12.5GZ;FB 19.3GZ;", "HNLOCK 4;FA 19.2GZ;FB 21.9GZ;"} {
			b.sweep(band)
			tune := &b.MMIO.Sweep.Tune
			start, stop := b.MMIO.Sweep.Window()
			for i := range 11 {
				loss = max(loss, tune.PreselectorLossDB(start+(stop-start)*float64(i)/10))
			}
		}
		b.send("HNUNLK;")
		return loss
	}
	if loss := worst(); loss < 20 {
		t.Errorf("before: %.1f dB of loss, want a preselector that is off", loss)
	}
	b.send("IP;SNGLS;")
	b.MMIO.ConnectComb(true)
	if b.calFails("CAL YTF;") {
		t.Error("CAL YTF reports a failure")
	}
	if loss := worst(); loss > 0.5 {
		t.Errorf("after: %.1f dB of loss", loss)
	}
}

// mixerBias returns the firmware's bias DAC setting for bands 1 to 4.
func (b bench) mixerBias() (dacs [4]int) {
	for i := range dacs {
		dacs[i] = int(b.Bus.Read(b.Working(0xFFA02A+8*uint32(i)), bus.Word))
	}
	return dacs
}

// CAL MXR finds the mixer bias that gives the highest level in each band, from
// lines of the comb generator. Like the other service commands it does nothing
// without the passcode, a centre frequency of -2001 Hz.
func TestCalMxr(t *testing.T) {
	b := newBench(t, nil)
	unit := device.DefaultUnit()
	unit.MixerBias = [device.Bands]int{0, 1200, 160, 1500, 700}
	b.MMIO.SetUnit(unit)
	b.MMIO.ConnectComb(true)

	stored := [4]int{1600, 20, 1300, 520}
	b.send("IP;SNGLS;")
	b.calFails("CAL MXR;")
	if got := b.mixerBias(); got != stored {
		t.Errorf("without the passcode: %v, want %v", got, stored)
	}
	b.send("CF -2001HZ;")
	if b.calFails("CAL MXR;") {
		t.Error("CAL MXR reports a failure")
	}
	for i, got := range b.mixerBias() {
		if want := unit.MixerBias[i+1]; got < want-40 || got > want+40 { // it tries every 40th setting
			t.Errorf("band %d: bias %d, want %d", i+1, got, want)
		}
	}
}

// CALMXRDATA sets the bias of one band and INITMXRDATA those of all to the
// firmware's own values. Both need the passcode.
func TestMixerBiasCommands(t *testing.T) {
	b := newBench(t, nil)
	b.MMIO.Sweep.Spectrum.Signals = []analog.Signal{{Hz: 5e9, DBm: -30}}
	b.send("IP;SNGLS;CF -2001HZ;CALMXRDATA 600,1;")
	b.query("ERR?;") // answered once the command is done
	if got, want := b.mixerBias(), [4]int{600, 20, 1300, 520}; got != want {
		t.Errorf("after CALMXRDATA: %v, want %v", got, want)
	}
	b.near("bias off by 1000", peak(b.sweep("CF 5GZ;SP 10MZ;")), -40, 0.5)
	b.send("CF -2001HZ;INITMXRDATA;")
	b.near("best bias", peak(b.sweep("CF 5GZ;SP 10MZ;")), -30, 0.5)
}

// PP peaks the preselector at the marker.
func TestPreselectorPeak(t *testing.T) {
	b := newBench(t, nil)
	unit := device.DefaultUnit()
	unit.Preselector.OffsetHz -= 25e6
	b.MMIO.SetUnit(unit)
	b.MMIO.Sweep.Spectrum.Signals = []analog.Signal{{Hz: 10e9, DBm: -30}}
	b.near("off peak", peak(b.sweep("IP;SNGLS;CF 10GZ;SP 10MZ;")), -34.5, 0.5)
	b.send("MKPK HI;")
	b.HPIBWrite("PP;", 200_000_000)
	b.query("ERR?;")
	b.near("peaked", peak(b.sweep("")), -30, 0.1)
}

// COMB ON switches on lines 100 MHz apart, which show with the cable on COMB OUT.
func TestCombLines(t *testing.T) {
	b := newBench(t, nil)
	lines := func(cmd string) (n int) {
		trace := b.sweep(cmd)
		for i := 1; i < len(trace)-1; i++ {
			if trace[i] > -20 && trace[i] > trace[i-1] && trace[i] >= trace[i+1] {
				n++
			}
		}
		return n
	}
	if n := lines("IP;SNGLS;FA 950MZ;FB 1450MZ;RB 1MZ;COMB ON;"); n != 0 {
		t.Errorf("%d lines with the cable on CAL OUT", n)
	}
	b.MMIO.ConnectComb(true)
	if n := lines(""); n != 5 {
		t.Errorf("%d lines with the comb on, want 5", n)
	}
	if n := lines("COMB OFF;"); n != 0 {
		t.Errorf("%d lines with the comb off", n)
	}
}
