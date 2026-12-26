// Package device contains memory-mapped peripheral models for the HP 8593A
// spectrum analyzer.
//
// All devices implement bus.Device (Read/Write with relative addresses) and
// are mounted on the bus by machine.New8593A.
//
// Phase 2 scope: stubs sufficient to unblock the boot sequence past the
// hardware-polling loops. Each stub documents which real chip it models and
// which registers matter for boot progress.
package device

import (
	"fmt"

	"github.com/windhooked/HP859X_SA/pkg/emu/bus"
)

// guardDisplayPort enforces the HD63484 MMIO-port faithfulness contract: the
// command port (0x5FC) and data port (0x5FE) are word-only — that is the sole
// width by which the firmware drives them and the only width the routing below
// forwards to the controller. A byte/long access to either would bypass the
// word-forwarding and be silently absorbed by the backing store, so surface it
// deterministically instead. (Measured over a full 200M-cycle boot: 0x5FC=Word-W
// only, 0x5FD=Byte-R only, 0x5FE=Word-R/Word-W only — see cmd/dispstream.) The
// 0x5FD status byte is intentionally byte-accessed and modelled by the
// sciStatusReady override, so it is not constrained here.
func (m *HP8593AMMIO) guardDisplayPort(addr uint32, sz bus.Size, isWrite bool) {
	switch addr {
	case 0x5FC, 0x5FE:
		if sz != bus.Word {
			dir := "read"
			if isWrite {
				dir = "write"
			}
			panic(fmt.Sprintf("hd63484 MMIO faithfulness gate — non-word %s of display port %#05x (size=%d bytes): the command/data ports are word-only; a byte/long access would not reach the controller", dir, addr, int(sz)))
		}
	}
}

// ───────────────────────────────────────────────────────────────────────────
// HP8593AMMIO — 4 KB MMIO window (0xFFF000–0xFFFFFF)
//
// The HP 8593A maps several chips into the top 4 KB of its 24-bit address
// space. This stub covers the full window with RAM-backed read/write, but
// overrides certain registers to return "ready/idle" values so the boot
// firmware does not hang in polling loops.
//
// Known register clusters (offsets from 0xFFF000):
//
//	0x000–0x00F   82C55A PPI — front-panel I/O (control at 0x007)
//	0x200         sweep-start latch (word, written from IRQ1/6 handlers)
//	                bit 13 = "sweep active/trigger"
//	0x300         sweep-status register (word, written from IRQ1/5/6 handlers)
//	                bit 12 = "sweep hardware ready" — polled at 0xF608/0xF626/0xF66E
//	0x400         ADC/sweep DAC output register (word, written by IRQ5 handler)
//	0x5FC–0x5FF   SCI/display controller:
//	                0x5FC (W): command word
//	                0x5FD (R): status byte — bits 0,1,2 = "ready" ← polling target
//	                0x5FE (W/R): data word
//	0x600–0x61F   TMS9914A HP-IB (32-byte window, 2-byte stride per register)
//	0x626         HP-IB extended address register
//	0x634         timer interrupt acknowledge (write 1 to ack IRQ5 tick)
//	0x716         sweep DAC / front-panel (written by boot init)
// ───────────────────────────────────────────────────────────────────────────

const MMIOBase = uint32(0xFFF000)
const MMIOSize = uint32(0x001000) // 4 KB

// sciStatusOffset is the byte offset of the SCI/display controller status
// register within the MMIO window.
//
// Known polling locations and the bits they test (mixed across revisions —
// PCs cited are from whichever firmware they were first observed in):
//
//	17.12.90  0x220C / 0x2252 / 0x3690  btst #1, $f5fd.w  — bit 1 = "transmit ready"
//	17.12.90  0x7394 / 0x7426 / 0x73D0  btst D5, (A3)     — D5=0 → bit 0
//	Rev L     0xD6C4                    btst #1, $f5fd.w  — bit 1 (display init)
//	Rev L     0xD700                    btst #5, $f5fd.w  — bit 5 ("Area Ready")
//	Rev L     0xD70E                    btst #2, $f5fd.w  — bit 2
//
// All polled bits are asserted via sciStatusReady so the emulator's
// "instant-complete" hardware model never blocks the firmware.
const sciStatusOffset = 0x5FD

// sciStatusReady is the constant value returned by hard-override reads of
// the SCI status byte. Bits 0, 1, 2, 5 are asserted — covers every
// polling pattern observed across the 17.12.90 and Rev L firmware builds.
// Bit 5 on a real HD63484 is "Area Ready" (set after the chip finishes a
// pattern/area operation); permanently asserting it is consistent with the
// rest of the stub which treats every operation as instantaneous.
const sciStatusReady = uint32(0x27)

// sweepStatusOffset is the word offset of the sweep-status register.
// The firmware polls bit 12 (0x1000 = "sweep hardware ready") at
// multiple points during the main-loop entry sequence (first observed at
// 0xF608). In real hardware this bit is set by the sweep/ADC hardware when
// a new sweep sample is available; the emulator asserts it permanently so
// that display-update loops do not stall waiting for the sweep clock.
const sweepStatusOffset = 0x300

// sweepStatusReady is OR'd into all word reads of sweepStatusOffset.
// Bit 12 = sweep-hardware-ready. Additional bits (e.g. 0x0004 = sweep-step
// mode) are preserved from whatever the firmware wrote.
const sweepStatusReady = uint32(0x1000)

// Sweep-wait PC regions: a 0xFFF300 read from inside these is the firmware
// waiting for a sweep (spectrum display only). measRegion covers the measurement
// /sweep-processor fcn.171f6 (the sweep-waits at 0x1723A/0x17258/0x17460);
// opWaitRegion covers fcn.18568's idle-wait read at 0x188BA. The background poll
// (0x3F00) and the op-tick entry read (0x18570) are deliberately outside both,
// so CAL DISP / menus — which reach only those — never open the sweep gate.
const (
	measRegionLo = 0x017000
	measRegionHi = 0x017600
	opWaitLo     = 0x018800
	opWaitHi     = 0x0188F0
)

// ConsumeSweepRegionPoll reports whether the firmware has read the sweep-status
// register from one of its sweep-wait code regions since the last call, then
// clears the flag. The analog sweep driver uses it (with a short hold) to keep
// injecting while the firmware is sweeping and to stop once it isn't (CAL DISP /
// menus reach neither region). Requires PCFunc to be set.
func (m *HP8593AMMIO) ConsumeSweepRegionPoll() bool {
	v := m.sweepRegionPoll
	m.sweepRegionPoll = false
	return v
}

// 0xFFF75C / 0xFFF75E are an indirect register-select-and-data pair —
// the A16's analog-control hybrid (multiplexer + DAC + ADC readback) based
// on the way the firmware drives it. The firmware writes a select to
// 0xFFF75C, then reads/writes the addressed register through 0xFFF75E.
// Selects observed:
//
//	0x20         calibration setup (write only)
//	0x90/91/93   sweep / IF DAC writes
//	0x95/96/97   front-end mux / gain setup (write)
//	0x9A         ← read-only status / "ready" register (the operating-loop poll target)
//	0x9D/9F      misc post-cal register reads
//
// Operating-loop poll at ROM 0x5E5FA:
//
//	move.w #$9A, $f75c.w
//	move.w $f75e.w,   $9492.w      ← read F75E into RAM[0x9492] (word)
//	move.b (-1,A6), D6              ← D6 = stack(-1,A6) = TEST byte
//	and.b  $9493.w,  D6              ← D6 &= low byte of read (= MASK)
//	cmp.b  (9,A6),  D6              ← compare against stack(+9,A6) = EXPECTED
//	bne    skip_set; move.w #$FFFF, (-12,A6)
//	...
//	beq    poll_top                  ← loop until match
//
// Captured stack values during a real poll (via instrumentation; see
// commit history): stack(-1,A6) = 0x12, stack(+9,A6) = 0x02. Match needs
// `(0x12 & low_byte) == 0x02`; the simplest natural-match return is 0x0002.
//
// Modelled here as a self-clearing match register: 0xFFF75E reads return
// 0x0002 ONCE then snap back to 0 so the polling cadence is preserved
// (the firmware still does its background annunciator-redraw work between
// "ADC ready" events). Returning 0x0002 every time fast-exits the loop and
// degrades the render (see "DO NOT" comment that was here before — now we
// have a real model instead of an override-or-don't binary choice).
const indirectDataOffset = 0x75E

// A16→A7 analog-interface I/O bus indirect register pair (see a7iobus.go).
// Write a select word to a7SelectOffset, then read/write the addressed A7
// register via a7DataOffset.
const (
	a7SelectOffset = 0x728
	a7DataOffset   = 0x72A
)

// HP8593AMMIO is a RAM-backed stub covering the full 4 KB MMIO window.
// On construction it pre-sets any "always-ready" register values.
//
// Writes are stored in the backing array so read-modify-write sequences
// (notb, orb, andb …) work correctly. The SCI status byte is the only
// register with a hard override on read.
//
// Display: writes to the SCI command register (0x5FC) and data FIFO (0x5FE)
// are forwarded to Display (if non-nil), which decodes the in-band glyph/vector
// stream into a framebuffer. See display.go.
type HP8593AMMIO struct {
	b       [MMIOSize]byte
	Display *SCIDisplay

	// abus models the A16 analog-control hybrid (mux + ADC + DAC) behind
	// the indirect register pair at 0xFFF75C/0xFFF75E. See analogbus.go.
	abus analogBus

	// a7bus models the A16→A7 analog-interface "I/O bus" behind the indirect
	// register pair at 0xFFF728/0xFFF72A — the digital control + status
	// readback for the A7 board (LO/YIG/attenuator/gain/bandwidth DACs + A25
	// counterlock/status). Separate from abus. See a7iobus.go.
	// NOTE (★ 2026-07-12 map): the YTO coil DACs are NOT behind this pair —
	// they are direct word ports 0xF700 (FM coil), 0xF702 (fine), 0xF704
	// (main/coarse) landing in the flat backing buffer; see YTOCoilDACs.
	a7bus a7IOBus

	// Option cards. All are fitted as far as the option straps go; see
	// systemid.go.
	Card    *CardReader        // 0x758/0x75A
	FastADC *FastADC           // 0x750/0x752
	Gate    *GateCard          // 0x76C/0x76E
	TV      *TVTriggerCard     // 0x754/0x756
	QP      *QuasiPeakCard     // 0x760/0x762
	NBW     *NarrowBandCard    // 0x740
	TG      *TrackingGenerator // 0x764/0x766

	// SystemID holds the option strap words read at 0x73C, 0x73E, 0x77C and
	// 0x77E. Change it before the CPU starts.
	SystemID [4]uint16

	// SweepStarted is set when the firmware starts a sweep or arms its trigger.
	// The sweep driver clears it.
	SweepStarted bool
	sweepControl uint16

	// HPIB models the TMS9914A IEEE-488 controller at MMIO offset
	// 0x600..0x61F. The firmware initialises it during boot then leaves
	// it alone; in the operating loop it accesses these registers via
	// the IRQ4 handler when HP-IB activity occurs. See tms9914a.go.
	HPIB *TMS9914A

	// HPIBChip is the TMS9914A HP-IB controller at 0xFFF120-0xFFF12E with a bus
	// controller attached. It answers when the option descriptor selects the
	// plain HP-IB board (0xFFF11E < 3, the default). See hpib9914.go.
	HPIBChip *HPIB9914

	// GPIB is the Option 041 "GPIB + Parallel" I/O-board model (the smart
	// option-board microcontroller at 0xFFF100–0xFFF160). It owns the HP-IB
	// receive/transmit/addressing register contract; installed by InstallHPIB.
	// See gpib.go + docs/HPIB_E2E_FLOW.md.
	GPIB *GPIBController

	// HPIBTx, if non-nil, is called whenever the firmware writes a data byte
	// to the secondary HP-IB output register at 0xFFF122 (separate from the
	// TMS9914A CDOR at 0x60E — the real firmware TX path is through the parallel
	// interface at 0xFFF120–0xFFF12F). Use this to capture HP-IB responses like
	// CAL DUMP, CF?, ID?. The TMS9914A's OnTX covers the TMS chip path; this
	// covers the actual data-output register the firmware uses in practice.
	HPIBTx func(b byte)

	// SweepActive enables the detector-ADC model at 0xFFF200. The IRQ6
	// sample-capture handler reads 0xFFF200 ("sweep-start latch / detector
	// ADC" per docs/research.md) once per ADC_SYNC to get the detected video
	// level for the current sweep point. When SweepActive is set, word reads
	// of 0xFFF200 return the synthesized detector level for the current sweep
	// position (a noise floor + a CAL-like peak) and advance the position; the
	// machine's sweep clock fires IRQ6 to step through points. When clear,
	// 0xFFF200 reads return the stored byte-buffer value (the prior behaviour),
	// so non-sweep firmware paths are unaffected. We model only READS — writes
	// (the firmware's LO/sweep-start latching) still store normally, so we do
	// not trigger spurious sweep-starts.
	SweepActive bool
	// sweepPoint advances on each 0xFFF200 detector read; SweepPoints is the
	// sweep length (samples per sweep) over which the synthesized spectrum
	// repeats.
	sweepPoint  int
	SweepPoints int

	// PCFunc, if set, returns the current CPU PC (the machine wires it to
	// m.CPU.Reg(PC)). It lets the sweep-status read handler classify a 0xFFF300
	// read by WHERE it came from: the firmware polls it from its sweep-wait code
	// (the measurement processor fcn.171f6, ROM 0x171xx, and the operating-loop
	// idle-wait at 0x188BA) only while displaying the spectrum. A non-sweep screen
	// (CAL DISP, menus) reaches neither — it touches 0xFFF300 only via the sparse
	// background poll (ROM 0x3F00). So a read from a sweep-wait PC is the genuine,
	// injection-independent "I am sweeping" signal the analog sweep driver gates
	// on. See ConsumeSweepRegionPoll + machine.driveSweepCycle.
	PCFunc          func() uint32
	sweepRegionPoll bool

	// Sweep is the analog-model sweep engine backing the 0xFFF200 video-ADC
	// reads (faithful spectrum: CAL peak + noise floor). See sweepengine.go.
	Sweep *SweepEngine

	// HPIBInstalled models the HP-IB / parallel I/O option board (Option 041)
	// as present. The firmware reads the I/O-board descriptor at 0xFFF110 (byte
	// 0xFFF11E → bf09: 4=HP-IB) to decide whether the option exists. When the
	// option is present the boot runs an init handshake against the option-board
	// serial-interface chip (0xFFF120–0xFFF14F): it writes command bytes to 0xF148
	// and polls status bits 0 (ack) and 1 (ready) until set, reading responses at
	// 0xF140. We model the descriptor byte (0xF11E=4) and the always-ready status
	// (0xF148=0x03) so the handshake completes and HP-IB activates. Off by
	// default — the option is not installed, matching the bare instrument and
	// keeping the golden-screen boot unaffected. Set via InstallHPIB().
	HPIBInstalled bool

	// f160Override forces the option-board status register (0xFFF160) to a fixed
	// value when f160OverrideOn — a diagnostic hook for cmd/caldump to sweep the
	// status the option-board I/O microcontroller reports, identifying the talker-
	// addressed status the firmware needs to open the query-response path.
	f160Override   byte
	f160OverrideOn bool

	// addrLatch is the A16 write-address diagnostic latch read back at
	// 0x320000. The POST address-decoder test (ROM 0x4AA0) writes 0x2555 to
	// 0xFFF700+i*2 for i=0..31 and, after each write, reads 0x320000 expecting
	// its low 5 bits to equal i — verifying the A16 correctly latches the low
	// address bits of every f700-register-block write. We capture that index
	// on each f700-block word write; A16AddrLatch (mapped at 0x320000) returns
	// it. Without this, POST f612 bit 6 stays clear → "FAIL".
	addrLatch uint16
}

// A16AddrLatch is the A16 write-address diagnostic latch at bus address
// 0x320000. It returns the index of the most recent 0xFFF700-block write so
// the POST address-decoder self-test passes. See HP8593AMMIO.addrLatch.
type A16AddrLatch struct{ mmio *HP8593AMMIO }

// AddrLatch returns a Device for 0x320000 backed by this MMIO's write-address
// latch.
func (m *HP8593AMMIO) AddrLatch() *A16AddrLatch { return &A16AddrLatch{mmio: m} }

func (l *A16AddrLatch) Read(addr uint32, sz bus.Size) uint32       { return uint32(l.mmio.addrLatch) }
func (l *A16AddrLatch) Write(addr uint32, sz bus.Size, val uint32) {}

// YTOCoilDACs returns the three direct YTO coil-DAC word ports (★ 2026-07-12
// A7 map, docs/A7_ANALOG_IO_BUS.md): fm = 0xF700 (shadow B1A4, 0x800 midscale
// at tune), fine = 0xF702 (B1A6), coarse = 0xF704 (B1A8). These are the RAW
// ports; note F704 packs coarse-DAC in bits [0:11] with the RF attenuator in
// bits [12:14] and a flag in bit 15 (reg-2 field-map RE), so the 12-bit YTO
// coarse value is (coarse & 0x0FFF) — see RFAttenCode for the top field. F700/
// F702 are pure DACs. The firmware's freq→DAC math (fcn.23e56) programs these.
func (m *HP8593AMMIO) YTOCoilDACs() (fm, fine, coarse uint16) {
	return uint16(beRead(m.b[:], 0x700, bus.Word)),
		uint16(beRead(m.b[:], 0x702, bus.Word)),
		uint16(beRead(m.b[:], 0x704, bus.Word))
}

// RFAttenCode returns the 3-bit RF-attenuator control field the firmware packs
// into F704 bits [12:14] (reg-2 field-map RE 2026-07-12; committed by fcn.7ac8).
// It is an active-low, non-binary line code — steps 0–3 map ~step, steps 4–7
// map ~(step+1) for the 0..−70 dB / 10 dB range — so this is the raw control
// field, not the dB value (dB decode is a documented follow-up). 8593E path;
// the alt/YTF path uses F714 instead.
func (m *HP8593AMMIO) RFAttenCode() uint16 {
	return uint16(beRead(m.b[:], 0x704, bus.Word)>>12) & 0x7
}

// A7YTOChain returns the assembled A7 reg-0 YTO serial DAC chain (8-bit group,
// then two 12-bit groups); see a7IOBus.YTOChain.
func (m *HP8593AMMIO) A7YTOChain() (g0, g1, g2 uint16) { return m.a7bus.YTOChain() }

// A7TimebaseDAC returns the 8-bit 10 MHz timebase reference DAC (A7 reg 5).
func (m *HP8593AMMIO) A7TimebaseDAC() uint8 { return m.a7bus.TimebaseDAC() }

// A7SettleStrobes returns the count of A7 reg-2 settle strobes (0xE2) issued.
func (m *HP8593AMMIO) A7SettleStrobes() int { return m.a7bus.SettleStrobes() }

// SetVideoSample arms the CPU-polled sweep video path on the indirect ADC:
// when the hook returns ok, a 0x9F result read returns the detector sample
// mapped to the signed-12-bit video range (see analogBus.videoSample).
func (m *HP8593AMMIO) SetVideoSample(f func() (uint16, bool)) { m.abus.videoSample = f }

// sweepDetector returns the synthesized detected video level (the ADC reading)
// for sweep position pt: a low noise floor plus a single CAL-like peak. Values
// are in the firmware's video-ADC range (≈0..0x1FF, 0 V→bottom graticule, +2 V
// →top). This is a placeholder spectrum until the real LO/IF/detector chain is
// modelled; it gives the firmware coherent, peaked data to paint.
func sweepDetector(pt, total int) uint16 {
	if total <= 0 {
		total = 401
	}
	pt %= total
	v := 0x20 // noise floor near the bottom
	// a Gaussian-ish peak at ~1/3 of the span (a "signal")
	c := total / 3
	d := pt - c
	if d < 0 {
		d = -d
	}
	if d < total/12 {
		v += (total/12 - d) * 0x180 / (total / 12)
	}
	return uint16(v)
}

// readSweepADC returns the detector level for the current sweep position and
// advances it. Called for word reads of 0xFFF200 when SweepActive. Backed by
// the analog-model SweepEngine (faithful spectrum: CAL peak + noise floor); the
// legacy sweepDetector is retained only as a fallback if the engine is nil.
func (m *HP8593AMMIO) readSweepADC() uint16 {
	if m.Sweep != nil {
		return m.Sweep.ConvertADC()
	}
	v := sweepDetector(m.sweepPoint, m.SweepPoints)
	m.sweepPoint++
	return v
}

// InstallHPIB marks the HP-IB option board (Option 041) as present: it sets the
// I/O-board descriptor byte at 0xFFF11E = 4 (so bf09 = 4 = HP-IB mode) and arms
// the option-board serial-chip handshake model (0xFFF148 = always-ready). Call
// before booting. See the HPIBInstalled field.
// SetF160Override forces the 0xFFF160 option-board status read to v while on is
// true (diagnostic; see f160Override).
func (m *HP8593AMMIO) SetF160Override(v byte, on bool) {
	m.f160Override = v
	m.f160OverrideOn = on
}

func (m *HP8593AMMIO) InstallHPIB() {
	m.HPIBInstalled = true
	m.b[0x11E] = 0x04 // I/O-board descriptor: HP-IB option present
	if m.GPIB == nil {
		m.GPIB = NewGPIBController()
	}
	m.GPIB.Installed = true
}

// hpibChipSelected reports whether an access belongs to the HP-IB chip.
func (m *HP8593AMMIO) hpibChipSelected(addr uint32, sz bus.Size) bool {
	return sz == bus.Byte && addr >= 0x120 && addr <= 0x12F && m.HPIBChip != nil && m.b[0x11E] < 3
}

// ResetSweep rewinds the detector position to the start of the sweep (sweep
// retrace). The sweep clock calls this when the firmware re-arms a new sweep.
func (m *HP8593AMMIO) ResetSweep() {
	m.sweepPoint = 0
	if m.Sweep != nil {
		m.Sweep.Reset()
	}
}

// sweepStartBit starts a sweep, or arms its trigger, when it goes high in 0x300.
const sweepStartBit = 0x08

// writeAnalogControl passes a word write to the sweep model and option cards.
func (m *HP8593AMMIO) writeAnalogControl(addr uint32, v uint16) {
	switch addr {
	case 0x200:
		m.Sweep.adcInput = v
	case 0x300:
		if v&sweepStartBit != 0 && m.sweepControl&sweepStartBit == 0 {
			m.SweepStarted = true
		}
		m.sweepControl = v
	case 0x740:
		m.NBW.write(v)
	case 0x750:
		m.FastADC.writeControl(v)
	case 0x752:
		m.FastADC.writeData(v)
	case 0x754:
		m.TV.writeData(v)
	case 0x756:
		m.TV.writeSelect(v)
	case 0x758:
		m.Card.writeData(v)
	case 0x75A:
		m.Card.writeSelect(v)
	case 0x760:
		m.QP.writeData(v)
	case 0x762:
		m.QP.writeSelect(v)
	case 0x764:
		m.TG.writeData(v)
	case 0x766:
		m.TG.writeSelect(v)
	case 0x76C:
		m.Gate.writeData(v)
	case 0x76E:
		m.Gate.writeSelect(v)
	}
}

// NewHP8593AMMIO returns an initialised MMIO stub with an attached SCIDisplay.
func NewHP8593AMMIO() *HP8593AMMIO {
	m := &HP8593AMMIO{Display: NewSCIDisplay(), HPIB: NewTMS9914A(), HPIBChip: NewHPIB9914(), GPIB: NewGPIBController(), Sweep: NewSweepEngine(),
		Card: &CardReader{}, FastADC: &FastADC{}, Gate: newGateCard(), TV: &TVTriggerCard{},
		QP: &QuasiPeakCard{}, NBW: &NarrowBandCard{}, TG: &TrackingGenerator{},
		SystemID: [4]uint16{SystemIDWord73C, SystemIDWord73E, SystemIDWord77C, SystemIDWord77E}}
	m.Sweep.gate, m.Sweep.qp, m.Sweep.nbw, m.Sweep.tg = m.Gate, m.QP, m.NBW, m.TG
	m.FastADC.Video = m.Sweep.FastVideo

	// SCI/display controller: pre-assert all ready bits so every firmware
	// polling pattern (bits 0, 1, and 2) returns immediately.
	m.b[sciStatusOffset] = byte(sciStatusReady)

	// Sweep-status register: pre-assert "ready" (bit 12).
	// The Read override also ORs this in, but pre-seeding the backing store
	// means read-modify-write sequences (ori, bset …) do not clear it.
	m.b[sweepStatusOffset] = byte(sweepStatusReady >> 8)     // high byte: 0x10
	m.b[sweepStatusOffset+1] = byte(sweepStatusReady & 0xFF) // low byte: 0x00

	// TMS9914A HP-IB (base offset 0x600):
	// IS0 (offset 0x600) = 0x00: no interrupt assertions at idle.
	// All other registers zero — the firmware initialises them itself.

	// A16 power-on self-test (POST) configuration straps at 0xFFF614/0xFFF616.
	// The POST routine at ROM 0x49A0 reads these: when EITHER is non-zero it
	// sets bb2c bits 12/13 and takes the "mark all self-tests pass" branch (ROM
	// 0x49C2 writes f610=f612=0xFF), skipping the detailed analog self-test
	// suite at ROM 0x4534+ (YTF cal, mixer-bias cal, FM-span sense, DAC wraps —
	// the "CAL YTF FAILED" / "MIXER BIAS CAL FAILED" string family). Those
	// detailed tests probe analog hardware we do not yet model, so on our
	// virtual instrument they would all "fail", leaving the f610/f612 POST
	// result latches at f610=0xF0/f612=0x20 → the reporter at ROM 0x184DE
	// renders "FAIL: DF0F" (NOT(f612):NOT(f610)) plus the dependent ADC-*/REF
	// annunciators. Asserting these straps makes the virtual A16 pass POST.
	// bb2c is a self-test-local accumulator (all 27 ROM refs live in 0x4500..
	// 0x49E8), so this only affects the POST verdict. Faithfully *running* the
	// detailed analog suite needs the full analog model — see
	// docs/ANALOG_MODEL_PLAN.md and docs/POST_SELFTEST.md.
	m.b[0x614] = 0xFF
	m.b[0x616] = 0xFF

	return m
}

func (m *HP8593AMMIO) Read(addr uint32, sz bus.Size) uint32 {
	if int(addr)+int(sz) > len(m.b) {
		return 0
	}
	if addr >= 0x5FC && addr <= 0x5FE {
		m.guardDisplayPort(addr, sz, false)
	}
	v := beRead(m.b[:], addr, sz)

	// A16 data-path wrap: 0xFFF780..0xFFF7FF mirrors 0xFFF700..0xFFF77F (the
	// low address bit 7 is not decoded). The POST loopback test (ROM 0x4A0E)
	// writes the patterns 0x0000/0xFFFF/0x5555/0xAAAA to f700 and reads them
	// back at f780; the mirror makes f780 echo f700 so the data-path self-test
	// passes (sets the f612 loopback PASS bits) instead of failing → FAIL.
	if addr >= 0x780 && addr <= 0x7FF {
		return beRead(m.b[:], addr-0x80, sz)
	}

	// TMS9914A HP-IB controller at offset 0x600..0x60F (8 registers,
	// 2-byte stride). Byte reads route to the chip; reads outside that
	// window fall through to the backing-store value.
	if addr >= 0x600 && addr <= 0x60F && sz == bus.Byte {
		return uint32(m.HPIB.ReadByte(addr - 0x600))
	}

	if m.hpibChipSelected(addr, sz) {
		return uint32(m.HPIBChip.ReadReg(addr - 0x120))
	}

	// HP-IB parallel interface status register at 0x120. The firmware writes
	// command/mode bytes here (0x3F = init, 0xE6/0xE7 = start transmit) and
	// reads bit 0 as "transmitter busy" — the real IC clears bit 0 when the
	// transmitter is ready to accept the next byte. We model this as always-
	// ready (bit 0 = 0) so the firmware's transmit path proceeds immediately:
	// reads return the last written value with bit 0 forced clear.
	if addr == 0x120 && sz == bus.Byte {
		return uint32(m.b[0x120]) &^ 0x01
	}

	// HP-IB data path via the front-panel μC ports (Rev L Empirically
	// derived from the IRQ4 handler at PC 0x2642+):
	//   $f160 (read) — HP-IB status byte. Bit 0 = "I/O active", bit 1
	//                  = "data byte available" — the firmware checks
	//                  these before reading $f140.
	//   $f140 (read) — HP-IB data byte. Returns the next byte the chip
	//                  has queued; reading consumes it.
	// We route both through the TMS9914A's input buffer so the
	// SendHPIB/Push API can feed bytes via the chip and the firmware
	// will receive them via this hardware path (which is how the
	// 8593A wires up HP-IB inside the box).
	if sz == bus.Byte {
		// The f160 diagnostic override (cmd/caldump status sweep) wins.
		if addr == 0x160 && m.f160OverrideOn {
			return uint32(m.f160Override)
		}
		// Delegate the option-board register range (0x120–0x160) to the
		// GPIBController model when the HP-IB option is installed.
		if m.GPIB != nil && m.GPIB.Installed && addr >= 0x120 && addr <= 0x160 {
			if v, ok := m.GPIB.ReadReg(addr); ok {
				return v
			}
		} else {
			// Bare-instrument fallback (option NOT installed): the original
			// TMS9914A-backed receive path used by the chip-level receive
			// tests — 0x160 reports data-pending, 0x140 pops the input buffer.
			switch addr {
			case 0x160:
				if m.HPIB.PendingInput() > 0 {
					return 0x03
				}
				return 0
			case 0x140:
				return uint32(m.HPIB.ReadByte(0xE))
			}
		}
	}

	// Hard-override: SCI status byte is always "ready" regardless of what the
	// firmware may have written — the real hardware asserts this asynchronously.
	// Sweep-status register bit 12 is always asserted so display-update loops
	// that synchronise on the sweep clock do not stall indefinitely.
	switch sz {
	case bus.Byte:
		if addr == sciStatusOffset {
			return sciStatusReady
		}
	case bus.Word:
		// Word read that covers 0x5FD: override only the low byte (0x5FD
		// position) so all ready bits are visible to word-width polls too.
		if addr == 0x5FC {
			return (v & 0xFF00) | sciStatusReady
		}
		// Sweep-status register: OR in the "ready" bit regardless of the stored
		// value so every firmware polling pattern returns immediately. Flag the
		// read when it comes from a sweep-wait code region — the signal the analog
		// sweep driver gates injection on (ConsumeSweepRegionPoll).
		if addr == sweepStatusOffset {
			if m.PCFunc != nil {
				if pc := m.PCFunc(); (pc >= measRegionLo && pc <= measRegionHi) ||
					(pc >= opWaitLo && pc <= opWaitHi) {
					m.sweepRegionPoll = true
				}
			}
			return v | sweepStatusReady
		}
		// Display data port (0x5FE): return the chip's block-read word. The
		// POST display-RAM self-test (ROM 0xD6B2) fills a region via the
		// 0x5800 command then reads it back here word-by-word to verify it —
		// see hd63484.Chip.ReadData. Before any block fill this returns 0
		// (the firmware reads the data port nowhere else at runtime).
		if addr == 0x5FE && m.Display != nil {
			return uint32(m.Display.ReadData())
		}
		// Indirect analog-bus data port: dispatch via analogBus, which holds
		// the most-recent select written to 0xFFF75C and returns a different
		// quantity per select (status / ADC / register-file). See analogbus.go.
		if addr == indirectDataOffset {
			return uint32(m.abus.readData())
		}
		// A16→A7 analog-interface I/O-bus data port: dispatch via a7IOBus,
		// which returns the addressed A7 register (selected by the word last
		// written to 0xFFF728). See a7iobus.go.
		if addr == a7DataOffset {
			return uint32(m.a7bus.readData())
		}
		// Detector ADC at 0xFFF200: when a sweep is active, the IRQ6 capture
		// handler reads the detected video level for the current sweep point.
		if addr == 0x200 && m.SweepActive {
			return uint32(m.readSweepADC())
		}
		// A16 system-ID hardware-strap registers — fcn.2E74 reads these at
		// boot to populate RAM[0xFFBF26+] which fcn.1A3E0 then turns into
		// IDNUM (model number). See systemid.go for the full chain and the
		// NEEDS-FURTHER-INVESTIGATION notes on option bits beyond the model.
		switch addr {
		case 0x73C:
			return uint32(m.SystemID[0])
		case 0x73E:
			return uint32(m.SystemID[1])
		case 0x77C:
			return uint32(m.SystemID[2])
		case 0x77E:
			return uint32(m.SystemID[3])
		case 0x752:
			return uint32(m.FastADC.readData())
		case 0x758:
			return uint32(m.Card.readData())
		case 0x764:
			return uint32(m.TG.readData())
		}
	}

	return v
}

func (m *HP8593AMMIO) Write(addr uint32, sz bus.Size, val uint32) {
	if int(addr)+int(sz) > len(m.b) {
		return
	}
	if addr >= 0x5FC && addr <= 0x5FE {
		m.guardDisplayPort(addr, sz, true)
	}
	beWrite(m.b[:], addr, sz, val)

	// A16 write-address latch: capture the low address-bit index of every
	// f700-register-block write so the POST address-decoder test (ROM 0x4AA0)
	// reads it back at 0x320000. See the addrLatch field + A16AddrLatch.
	if addr >= 0x700 && addr <= 0x77F {
		m.addrLatch = uint16((addr & 0x7F) >> 1)
	}

	// After any write to the SCI command register (0x5FC), immediately
	// re-assert the "ready" bit so that the next status poll sees it.
	// (On real hardware this happens asynchronously after the command completes;
	// the emulator completes every command instantly.)
	if addr <= sciStatusOffset && addr+uint32(sz) > sciStatusOffset {
		m.b[sciStatusOffset] |= byte(sciStatusReady)
	}

	// Forward SCI command (0x5FC) and data-FIFO (0x5FE) word writes to the
	// display decoder. The firmware always writes these as 16-bit words.
	if m.Display != nil && sz == bus.Word {
		switch addr {
		case 0x5FC:
			m.Display.WriteCmd(uint16(val))
		case 0x5FE:
			m.Display.WriteData(uint16(val))
		}
	}

	// Analog-bus dispatch: 0xFFF75C latches the select; 0xFFF75E is the
	// data port whose write semantics depend on the current select. See
	// analogbus.go for the per-select model.
	if sz == bus.Word {
		switch addr {
		case 0x75C:
			m.abus.writeSelect(uint16(val))
		case indirectDataOffset:
			m.abus.writeData(uint16(val))
		case a7SelectOffset:
			m.a7bus.writeSelect(uint16(val))
		case a7DataOffset:
			m.a7bus.writeData(uint16(val))
		}
	}

	if sz == bus.Word {
		m.writeAnalogControl(addr, uint16(val))
	}

	// TMS9914A HP-IB controller writes (byte-only).
	if addr >= 0x600 && addr <= 0x60F && sz == bus.Byte {
		m.HPIB.WriteByte(addr-0x600, byte(val))
	}

	if m.hpibChipSelected(addr, sz) {
		m.HPIBChip.WriteReg(addr-0x120, byte(val))
	}

	// Option-board register writes (0x120–0x160): the firmware writes outgoing
	// HP-IB response bytes to the data ports (0x120 in the IRQ output-drain at
	// ROM 0x2340, 0x122 in the alt path) plus command/clear strobes. Delegate
	// to the GPIBController, which captures the genuine response stream.
	if m.GPIB != nil && m.GPIB.Installed && sz == bus.Byte && addr >= 0x120 && addr <= 0x160 {
		if m.GPIB.WriteReg(addr, byte(val)) {
			if (addr == 0x120 || addr == 0x122) && m.HPIBTx != nil {
				m.HPIBTx(byte(val)) // legacy hook (diagnostics)
			}
		}
	}
}

// beRead / beWrite are copies of the bus-internal helpers so the device
// package does not import them from bus (which would create a cycle through
// the generated cgo stub).
func beRead(b []byte, addr uint32, sz bus.Size) uint32 {
	switch sz {
	case bus.Byte:
		return uint32(b[addr])
	case bus.Word:
		return uint32(b[addr])<<8 | uint32(b[addr+1])
	default:
		return uint32(b[addr])<<24 | uint32(b[addr+1])<<16 |
			uint32(b[addr+2])<<8 | uint32(b[addr+3])
	}
}

func beWrite(b []byte, addr uint32, sz bus.Size, val uint32) {
	switch sz {
	case bus.Byte:
		b[addr] = byte(val)
	case bus.Word:
		b[addr] = byte(val >> 8)
		b[addr+1] = byte(val)
	default:
		b[addr] = byte(val >> 24)
		b[addr+1] = byte(val >> 16)
		b[addr+2] = byte(val >> 8)
		b[addr+3] = byte(val)
	}
}
