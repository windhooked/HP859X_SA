package device

import (
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/analog"
	"github.com/windhooked/HP859X_SA/pkg/emu/bus"
)

// TestDigitalDemodulator sends the words the firmware sends for a negative-peak sweep.
func TestDigitalDemodulator(t *testing.T) {
	m := NewHP8593AMMIO()
	var got FastSample
	m.abus.demod.Video = func(s FastSample) uint16 { got = s; return 0x300 }
	send := func(words ...uint32) {
		for _, w := range words {
			for i, sel := range []uint32{abSelDACHi, abSelDACMid, abSelDACLo} {
				m.Write(0x75C, bus.Word, sel)
				m.Write(0x75E, bus.Word, w>>(16-8*i)&0xFF)
			}
		}
	}
	sample := func() bool {
		got = FastSample{}
		m.Write(0x75C, bus.Word, abSelADC)
		v := uint16(m.Read(0x75E, bus.Word))
		if got == (FastSample{}) {
			return false
		}
		if v != 0x100 {
			t.Errorf("reading %#x, want 0x100", v)
		}
		return true
	}

	send(0x92, 7, 9, 0xF4, 1, 2, 0, 0, 0, 0x91, 0x90, 0x93, 1, 0, 0x97)
	if sample() {
		t.Error("a sample before any was asked for")
	}
	send(2, 3, 0xFFFFFE, 0x94, 0x95) // three samples, the first two before the trigger
	for n := -2; n <= 0; n++ {
		if !sample() || got.N != n || got.Detector != DetectNegative {
			t.Errorf("sample %+v, want number %d", got, n)
		}
		near(t, "time", got.Time, float64(n)*24.4e-6, 1e-12)
		near(t, "period", got.Period, 24.4e-6, 1e-12)
	}
	if sample() {
		t.Error("a fourth sample of three")
	}

	// The words of a table are not parameters or functions.
	send(1, 5, 0x8F, 0xAF)
	for i := 0; i < demodDSPTableLen; i++ {
		send(0x95)
	}
	send(2, 1, 7, 0x94, 0x95)
	if !sample() || got.N != 7 {
		t.Errorf("after a table: sample %+v, want number 7", got)
	}
}

// TestFastVideoSweeps follows a tone through a 100 MHz sweep of 100 points.
func TestFastVideoSweeps(t *testing.T) {
	s := NewSweepEngine()
	s.NoiseAmpDB = 0
	s.StartHz, s.StopHz, s.Points = 1e9, 1.1e9, 101
	s.Spectrum = analog.SpectrumModel{RBWHz: 1e6, Signals: []analog.Signal{{Hz: 1.03e9, DBm: -20}}}
	// One sample a point, and a point every 1 MHz.
	level := func(n int, d FastDetector) float64 {
		at := FastSample{N: n, Total: 101, Detector: d}
		return float64(s.FastVideo(at))/fastVideoFull*80 - 80
	}
	near(t, "on the tone", level(30, DetectSample), -20, 0.2)
	near(t, "highest from 1 MHz below", level(29, DetectPositive), -20, 1)
	if on, low := level(30, DetectSample), level(30, DetectNegative); low > on-3 {
		t.Errorf("lowest over a point %.1f dBm, highest %.1f", low, on)
	}
	if off := level(60, DetectPositive); off > -60 {
		t.Errorf("%.1f dBm far from the tone", off)
	}
}

// TestDigitalDemodulatorCalibration sends what CAL AMP sends: a measurement at each
// of 20 reference levels, then the request for the table.
func TestDigitalDemodulatorCalibration(t *testing.T) {
	m := NewHP8593AMMIO()
	level := uint16(0)
	m.abus.demod.Video = func(FastSample) uint16 { return level }
	send := func(words ...uint32) {
		for _, w := range words {
			for i, sel := range []uint32{abSelDACHi, abSelDACMid, abSelDACLo} {
				m.Write(0x75C, bus.Word, sel)
				m.Write(0x75E, bus.Word, w>>(16-8*i)&0xFF)
			}
		}
	}
	read := func(sel uint32) uint32 {
		m.Write(0x75C, bus.Word, sel)
		return m.Read(0x75E, bus.Word)
	}
	const rows = 20
	ref := func(i int) uint32 { return uint32(-2600+100*i) & 0xFFFFFF }
	for i := range rows {
		level = uint16(0x100 + i)
		send(3, ref(i), 0x4081, uint32(i), demodDSPCalStep)
		for range 3 {
			if read(abSelADC) == 3 {
				t.Fatalf("step %d has to be repeated", i)
			}
		}
	}
	level = 0x1F0
	send(demodDSPLevel)
	if got := int16(read(abSelADC)); got != -0x10 {
		t.Errorf("level %d, want -16", got)
	}

	if read(abSelStatus)&dspTableWaiting != 0 {
		t.Error("the table flag is set too early")
	}
	send(demodDSPCalResult)
	if read(abSelStatus)&dspTableWaiting == 0 {
		t.Error("the table flag is not set")
	}
	var table [demodDSPTableLen]uint32
	for i := range table {
		table[i] = read(abSelADCHi)<<16 | read(abSelADC)
	}
	for i := range rows {
		if table[rows+i] != ref(i) || table[4*rows+i] != uint32(0x100+i) || table[5*rows+i] != 0x80 {
			t.Errorf("row %d: reference %#x, level %#x, code %#x", i, table[rows+i], table[4*rows+i], table[5*rows+i])
		}
	}
	if read(abSelStatus)&dspTableWaiting != 0 {
		t.Error("the table flag stays set")
	}
}
