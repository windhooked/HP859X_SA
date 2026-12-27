package machine_test

import (
	"math"
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/analog"
	"github.com/windhooked/HP859X_SA/pkg/emu/bus"
	"github.com/windhooked/HP859X_SA/pkg/emu/cpu"
)

// TestBootToOperatingWithSweep verifies the analog-sweep-driven boot. With the
// capture interrupt (IRQ6) driven, the firmware runs real sweep
// cycles: it captures the modelled spectrum into the trace buffer, completes a
// sweep the faithful way (its own IRQ6 end-of-sweep handler sets befa bit13), and
// draws the trace. This is distinct from the plain BootToOperating, which never
// fires the sweep IRQs so the buffer stays empty and no trace draws.
func TestBootToOperatingWithSweep(t *testing.T) {
	if testing.Short() {
		t.Skip("250M-cycle sweep boot is slow; skipped under -short")
	}
	m := newMachine(t)
	// Inject a visible mid-band tone so the captured trace has content beyond the
	// 300 MHz CAL peak.
	m.MMIO.Sweep.Spectrum.Signals = []analog.Signal{{Hz: 1.45e9, DBm: -30}}
	m.BootToOperatingWithSweep(220_000_000)

	// The firmware's own end-of-sweep IRQ handler must raise the sweep-done flag
	// (befa bit13) — i.e. a sweep completes without us forcing the flag. The
	// flag is TRANSIENT (the operating loop clears it at 0x121CA when it
	// processes the sweep), so sample across a short window rather than at one
	// arbitrary instant.
	seen := false
	for i := 0; i < 200 && !seen; i++ {
		m.BootToOperatingWithSweep(100_000)
		if uint16(m.Bus.Read(0xFFBEFA, bus.Word))&0x2000 != 0 {
			seen = true
		}
	}
	if !seen {
		t.Errorf("befa bit13 (sweep-done) never observed across the window — sweep did not complete")
	}

	// The trace buffer (0x2FD508..bf30=0x2FD82A) must hold captured samples — the
	// CAL peak and the injected tone are non-zero against the off-screen floor.
	nz := 0
	for a := uint32(0x2FD508); a < 0x2FD82A; a += 2 {
		if uint16(m.Bus.Read(a, bus.Word)) != 0 {
			nz++
		}
	}
	if nz == 0 {
		t.Error("trace buffer empty — no samples captured during the sweep")
	}

	// The sweep must have produced substantially more drawing than a non-swept
	// boot (~7.9k vectors); the trace + repeated redraws push this well higher.
	if lines := m.MMIO.Display.Chip.Lines; lines < 15000 {
		t.Errorf("only %d vectors drawn — trace not drawn (expected the sweep to draw)", lines)
	}
}

// TestBootWithHPIBOption verifies the HP-IB option board (Option 041) can be
// installed without regressing the boot. Previously, setting the I/O-board
// descriptor to "HP-IB present" hung the boot in the option-board serial-chip
// init handshake (it polls 0xFFF148 forever); the f148 status model fixes that.
// With the option installed the firmware enters HP-IB mode (bf09=4) AND the boot
// still reaches the operating loop and renders the UI.
func TestBootWithHPIBOption(t *testing.T) {
	if testing.Short() {
		t.Skip("250M-cycle boot is slow; skipped under -short")
	}
	m := newMachine(t)
	m.MMIO.InstallHPIB() // Option 041 present
	m.BootToOperatingWithSweep(250_000_000)

	if bf09 := byte(m.Bus.Read(0xFFBF09, bus.Byte)); bf09 != 0x04 {
		t.Errorf("bf09 = %#02x, want 0x04 (HP-IB mode active)", bf09)
	}
	// The boot must still render the operating UI — the regression was a blank
	// screen (Lines=0) stuck in the f148 handshake. >10k vectors confirms the UI.
	if lines := m.MMIO.Display.Chip.Lines; lines < 10000 {
		t.Errorf("only %d vectors drawn with HP-IB installed — boot regressed (handshake hang?)", lines)
	}
}

// TestPresetSweepsBeatTheirTimeout presets the instrument. A preset takes sweeps
// with a timeout, and the firmware shows ADC-TIME FAIL when one overruns. It
// sweeps the full span in segments, each ending at its own point in the buffer.
func TestPresetSweepsBeatTheirTimeout(t *testing.T) {
	b := newBench(t, nil)
	const (
		timedOut  = 0x17484 // about to show ADC-TIME FAIL
		ended     = 0x1748A
		fastSweep = 0xFFA9A0 // negative unless the fast converter takes the sweep
		bufferEnd = 0xFFBF30
	)
	var sweeps, fails, short int
	b.Bus.OnRead = func(addr uint32, _ bus.Size, _ uint32) {
		switch addr {
		case timedOut:
			fails++
		case ended:
			if int16(b.Bus.Read(fastSweep, bus.Word)) >= 0 {
				return
			}
			sweeps++
			if b.CPU.Reg(cpu.A5) < b.Bus.Read(bufferEnd, bus.Long) {
				short++
			}
		}
	}
	b.send("IP;")
	b.Bus.OnRead = nil
	if sweeps == 0 || fails > 0 || short > 0 {
		t.Errorf("%d sweeps: %d timed out, %d ended early", sweeps, fails, short)
	}
}

// TestSweepsTakeTheirTime times single sweeps with every way of making a point
// from its readings.
func TestSweepsTakeTheirTime(t *testing.T) {
	b := newBench(t, nil)
	b.send("CF 300MZ;SP 10MZ;")
	const control, run = 0xFFF300, 0x08
	var began, took uint64
	b.Bus.OnWrite = func(addr uint32, _ bus.Size, v uint32) {
		if addr != control {
			return
		}
		if now := b.CPU.Cycles(); v&run != 0 {
			began = now
		} else if began != 0 {
			took, began = now-began, 0
		}
	}
	for _, c := range []struct {
		cmd string
		ms  float64
	}{
		{"ST 20MS;", 20},   // one reading per point
		{"ST 465MS;", 465}, // highest of 19
		{"ST 1SC;", 1000},
		{"DET SMP;ST 200MS;TS;", 200},        // last of 8
		{"DET NEG;RB 1MZ;ST 100MS;TS;", 100}, // fast converter
	} {
		_, level := peakAt(b.sweep(c.cmd))
		b.near(c.cmd, level, -20, 0.1)
		if ms := float64(took) / 16e3; math.Abs(ms-c.ms) > 0.02*c.ms+0.5 {
			t.Errorf("%s took %.1f ms", c.cmd, ms)
		}
	}
	// Two segments, the second with 39 % of the points.
	b.sweep("FA 2.8GZ;FB 3GZ;ST 180MS;TS;")
	if ms := float64(took) / 16e3; math.Abs(ms-71) > 3 {
		t.Errorf("the second segment took %.1f ms, want 71", ms)
	}
}

// TestOscillatorsLocked: the real instrument shows neither REF UNLOCK nor SMPLR
// UNLCK. The firmware notes in RAM that it shows them.
func TestOscillatorsLocked(t *testing.T) {
	b := newBench(t, nil)
	b.sweep("CF 300MZ;SP 5MZ;")
	const shown, refUnlock, samplerUnlock = 0xFFAD65, 1 << 1, 1 << 2
	if v := b.Bus.Read(shown, bus.Byte); v&(refUnlock|samplerUnlock) != 0 {
		t.Errorf("unlock messages shown: %#02x", v)
	}
}

// TestCalDispStays: no sweep runs behind the calibration table, even in continuous
// sweep, so nothing draws over it.
func TestCalDispStays(t *testing.T) {
	b := newBench(t, nil)
	b.send("CONTS;CAL DISP;")
	b.RunHPIB(60_000_000, nil)
	chip := b.MMIO.Display.Chip
	want, lines := chip.RenderScanout(), chip.Lines
	if lit := litPixels(want); lit < 2000 {
		t.Fatalf("no table: %d lit pixels", lit)
	}
	b.RunHPIB(100_000_000, nil)
	if !sameImage(chip.RenderScanout(), want) || chip.Lines != lines {
		t.Errorf("the table changed; %d lines drawn", chip.Lines-lines)
	}
}
