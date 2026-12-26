package machine_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"github.com/windhooked/HP859X_SA/internal/emutest"
	"github.com/windhooked/HP859X_SA/pkg/emu/bus"
	"github.com/windhooked/HP859X_SA/pkg/emu/cpu"
	"github.com/windhooked/HP859X_SA/pkg/emu/machine"
	"github.com/windhooked/HP859X_SA/pkg/emu/romloader"
)

// eepromDir returns the absolute path to hp8593a_eeproms/ regardless of where
// the test binary is run from.
func eepromDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Join(filepath.Dir(file), "../../../hp8593a_eeproms")
}

func newMachine(t *testing.T) *machine.Machine {
	t.Helper()
	rom, err := romloader.LoadDir(eepromDir(t))
	if err != nil {
		t.Fatalf("romloader.LoadDir: %v", err)
	}
	m, err := machine.New8593A(rom)
	if err != nil {
		t.Fatalf("New8593A: %v", err)
	}
	m.CPU.Reset()
	return m
}

// TestMachineResetVector verifies the bus-backed machine loads the correct
// reset vector via the ROM region (built from the four Rev L Intel-HEX dumps).
func TestMachineResetVector(t *testing.T) {
	m := newMachine(t)
	if got := m.CPU.Reg(cpu.PC); got != 0x00001B34 {
		t.Errorf("PC = %#08X, want 0x00001B34 (Rev L)", got)
	}
	if got := m.CPU.Reg(cpu.A7); got != 0x00FF948A {
		t.Errorf("A7 = %#08X, want 0x00FF948A (Rev L)", got)
	}
	if got := m.CPU.Reg(cpu.SR); got != 0x00002700 {
		t.Errorf("SR = %#08X, want 0x00002700", got)
	}
}

// TestMachineBootMilestone_50 — Phase-1 gate: the machine must execute at
// least 50 boot instructions from reset without errors and end up in ROM.
//
// Rev L boot prologue (empirically): 0x1B34→1B3C are three MOVEA setup
// instructions, then BRA to 0x3998 ORI #$700,SR (supervisor enter), then
// hardware init at 0x399C+. At step 50 PC is around 0x4426 in the early
// register-zero / hardware-poll block.
//
// The test deliberately doesn't assert a specific landing PC — that's fragile
// across firmware revisions. It checks (a) no Step error, (b) the machine
// hasn't wandered out of ROM (catches stack-corruption / vector-table mis-
// routing), and (c) it actually moved forward past the reset vector.
func TestMachineBootMilestone_50(t *testing.T) {
	m := newMachine(t)
	const steps = 50
	const resetPC = uint32(0x00001B34) // Rev L reset PC
	for i := 0; i < steps; i++ {
		if err := m.CPU.Step(); err != nil {
			t.Fatalf("step %d (PC=%#06X): %v", i, m.CPU.Reg(cpu.PC), err)
		}
	}
	pc := m.CPU.Reg(cpu.PC)
	if pc == resetPC {
		t.Errorf("after %d steps PC still at reset vector %#06X — no forward progress", steps, pc)
	}
	if pc < 0x100 || pc >= machine.ROMSize {
		t.Errorf("after %d steps PC=%#06X is outside ROM body — likely fault", steps, pc)
	}
	t.Logf("Phase-1 gate PASS: %d boot instructions executed; PC=%#06X", steps, pc)
}

// TestMachineBootDeep — Run 1000 instructions from reset; the machine must not
// error or panic. This checks that the ROM/RAM/fault-path combination is stable
// deep into the boot sequence.
func TestMachineBootDeep(t *testing.T) {
	m := newMachine(t)
	for i := 0; i < 1000; i++ {
		if err := m.CPU.Step(); err != nil {
			t.Fatalf("step %d (PC=%#08X): %v", i, m.CPU.Reg(cpu.PC), err)
		}
	}
	finalPC := m.CPU.Reg(cpu.PC)
	t.Logf("1000 steps complete, final PC=%#08X", finalPC)
	if finalPC < 0x1000 {
		t.Errorf("final PC %#08X suspiciously low — machine may be stuck", finalPC)
	}
}

// TestMachineBootBulk — Phase-2 gate: use Run() to execute M68K cycles from
// reset, skipping known delay loops via LoopBreaker and injecting periodic
// IRQ5 ticks to drive the firmware timer. The machine must reach PC ≥ 0xB000
// (well into the main operating loop, past all boot stall points).
//
// Expected path (empirical, from boot-trace disassembly):
//
//	0x0B3E  reset vector
//	0x0B4A  SCI command write → SCI-ready loop unblocked by MMIO stub
//	0x1F5A  ROM checksum loop  — terminated by LoopBreaker(D0=0)
//	0x2160  March RAM test over 0xFEC000–0xFFC000 — passes (TestRAM mapped)
//	0x2420  Calibration delay  — terminated by LoopBreaker(D2=0)
//	0x36D66 Timer wait (bfca counter) — unblocked by periodic IRQ5 ticks
//	0x73C2  Display-controller init — unblocked by SCI status stub (bits 0,1,2)
//	0xF608  Sweep-ready wait (bit 12 of 0xFFF300) — unblocked by MMIO stub
//	0xB000+ Main operating loop — firmware is running
//
// Periodic IRQ5 injection: the IRQ5 handler at 0x19E2 increments RAM[0xFFBFCA]
// (the timer counter). Injecting IRQ5 every irqPeriod chunks drives the timer
// so that timer-wait loops exit normally. See also machine.go package comment.
func TestMachineBootBulk(t *testing.T) {
	m := newMachine(t)

	const totalCycles = 20_000_000
	const chunkCycles = 2000 // cycles per Run() call
	const breakThresh = 50   // consecutive same-loop chunks before forcing exit
	const targetPC = uint32(0xB000)

	// IRQ5 injection: fire a timer tick every irqPeriod chunks.
	// irqServiceCycles: enough cycles for the ~40-instruction IRQ5 handler.
	const irqPeriod = 5
	const irqServiceCycles = 400

	lb := emutest.NewLoopBreaker(breakThresh)

	for cyclesDone := 0; cyclesDone < totalCycles; cyclesDone += chunkCycles {
		m.CPU.Run(chunkCycles)
		pc := m.CPU.Reg(cpu.PC)
		lb.Check(pc, m.CPU.SetReg)

		// Periodic timer tick: assert IRQ5, let the handler run, deassert.
		chunk := cyclesDone / chunkCycles
		if chunk%irqPeriod == 0 {
			m.CPU.SetIRQ(5)
			m.CPU.Run(irqServiceCycles)
			m.CPU.SetIRQ(0)
		}

		if pc >= targetPC {
			t.Logf("Phase-2 gate PASS: reached PC=%#08X after ~%d cycles", pc, cyclesDone+chunkCycles)
			return
		}
	}

	finalPC := m.CPU.Reg(cpu.PC)
	t.Errorf("Phase-2 gate FAIL: only reached PC=%#08X after %d cycles (want ≥ %#08X)",
		finalPC, totalCycles, targetPC)
}

// TestMachineOperatingLoopNoReboot — regression guard for the corrupt-dump
// reboot loop. The bad Opt-027 EEPROM dump left the __PKIP power-up DLP routine
// blank, which derailed into a 68000 address error → the firmware rebooted and
// re-ran POST (destructive march RAM test) over live RAM, in an infinite loop
// (see docs/DLP_STARTUP_DERAIL.md). On the complete Rev L 98.06.15 image the
// firmware must boot ONCE and stay in its operating loop. This test boots, then
// runs additional cycles asserting the firmware never re-enters the boot
// prologue / POST ROM-checksum, and that the sweep state in live RAM is never
// clobbered by the 0x5555/0xAAAA march pattern.
func TestMachineOperatingLoopNoReboot(t *testing.T) {
	if testing.Short() {
		t.Skip("boots to the operating loop then runs ~30M more cycles")
	}
	m := newMachine(t)
	m.BootToOperating(60_000_000) // reach the operating loop

	const chunk = 2000
	for i := 0; i < 15000; i++ { // ~30M cycles past boot
		m.CPU.Run(chunk)
		pc := m.CPU.Reg(cpu.PC)
		// The POST ROM-checksum inner loop is long, so a reboot is reliably
		// caught here even with chunk-granularity sampling.
		if pc >= 0x454A && pc <= 0x456A {
			t.Fatalf("firmware re-entered POST ROM-checksum at PC=%#06X after %d post-boot cycles "+
				"— reboot loop (is the firmware dump complete?)", pc, i*chunk)
		}
		if pc >= 0x3998 && pc <= 0x39D0 {
			t.Fatalf("firmware re-entered boot prologue at PC=%#06X after %d post-boot cycles — reboot loop",
				pc, i*chunk)
		}
		if i%5 == 0 {
			m.CPU.SetIRQ(5)
			m.CPU.Run(400)
			m.CPU.SetIRQ(0)
		}
	}
	// The sweep-handler pointer $bf34 lives in the march-test range; if POST ran
	// over live RAM it would be clobbered to the 0x5555/0xAAAA fill pattern.
	if v := m.Bus.Read(0xFFBF34, bus.Long); v == 0x55555555 || v == 0xAAAAAAAA {
		t.Fatalf("sweep state $bf34 = %#08X (march fill pattern) — POST ran over live RAM (reboot loop)", v)
	}
}
