package device

import "os"

// A7ReadHist / A7WriteHist are diagnostic histograms of A7-register accesses:
// reg -> {count, last-select-or-?, last-value}. Populated only when the A7_LOG
// env var is set. Used to recover the A7 register map (which registers are the
// YTO/span tuning DACs — 12-bit ramping values — vs control/status).
var A7ReadHist = map[int][3]int{}
var A7WriteHist = map[int][3]int{} // reg -> {count, minVal, maxVal}

var a7LogOn = os.Getenv("A7_LOG") != ""

// a7IOBus models the A16→A7 "I/O bus": the indirect register pair at
// 0xFFF728 (select) and 0xFFF72A (data) through which the A16 processor board
// programs the A7 analog-interface assembly and reads its status back.
//
// Subsystem (see docs/A7_ANALOG_IO_BUS.md, derived from service guide
// 08590-90316 Ch.5/9/14 + firmware driver 0x223CC–0x22660): the A7 board
// produces the analog control signals for most of the analyzer — YTO/LO tune
// DACs, band switching, the sweep ramp, the reference-level DAC, the bandwidth
// companding DACs, and the A12/A14 cal-attenuator + step-gain switching — and
// returns status plus the A25 Counterlock LO/IF frequency-counter readings.
// This is a SEPARATE interface from the 0xFFF75C/75E analog-control hybrid
// (analogBus), which is the on-A16 ADC-input mux + 12-bit ADC. 75C/75E reads
// digitised video/reference; 728/72A controls A7 and reads its status.
//
// Host protocol (firmware fcn.22532 write / fcn.223be nibble-DAC loader /
// fcn.22646 read): write a SELECT word to 0xFFF728, then read or write the
// addressed register via 0xFFF72A. The select word is composed as
//
//	(reg_addr << 8 & 0x0FFF) | (shadow $AD7C & 0xF000)
//
// so the addressed A7 register is bits [11:8] (16 registers) and the top
// nibble [15:12] carries control/mode bits the firmware keeps in the RAM
// shadow at 0x00AD7C. Wide DACs are loaded one 4-bit nibble at a time (the low
// 4 bits of successive writes); multi-byte readbacks re-read one selected
// register.
//
// Model: a 16-entry register file indexed by the select's [11:8] field. A
// write to 0xFFF72A stores into the selected register; a read returns what was
// last stored there. This replaces the previous behaviour where 0xFFF728/72A
// fell through to the flat MMIO byte buffer (so every read returned the single
// last word written to address 0x72A regardless of which register was
// selected — wrong, and the source of the constant 0x72E2 the post-boot
// measurement loop kept reading). Per-register latches match how the firmware
// programs-then-reads-back individual A7 control points.
//
// REGISTER SEMANTICS (★ 2026-07-12 map, docs/A7_ANALOG_IO_BUS.md — disasm-derived):
//
//	reg 0  W  YTO serial DAC chain — fcn.223b6 writes 8 nibbles (sub-index in
//	          data bits [7:4], nibble in [3:0]): groups 2+3+3 = an 8-bit value
//	          then two 12-bit values, LS-nibble first. Assembled below.
//	reg 2  W  8254 timer that counts the first LO; see loCounter.
//	reg 3  R  the same timer.
//	reg 4  W  starts a count.
//	reg 5  W  10 MHz TIMEBASE reference DAC (8-bit; cal NVRAM 0x2FC037).
//	reg 6  W  analog control/mode latch (band/lock-strobe/span-mode bits).
//	reg 7  R  status: lock bits, oven, hardware variant (b213.4: ÷3 vs ÷40
//	          chain split) and the counter's remainder. See a7RefLocked.
//
// NOTE the YTO coil DACs are NOT here: FM/fine/coarse are direct word ports
// 0xFFF700/702/704 (shadows B1A4/B1A6/B1A8) — see HP8593AMMIO.YTOCoilDACs.
type a7IOBus struct {
	// Most-recent select word written to 0xFFF728. Bits [11:8] = register
	// address; bits [15:12] = control/mode (from the firmware's $AD7C shadow).
	sel uint16

	// 16-entry register file indexed by (sel >> 8) & 0x0F. Holds the last word
	// written via 0xFFF72A for each A7 register; reads return the stored value.
	regs [16]uint16

	// chain holds the assembled reg-0 YTO serial DAC chain: [0] = the 8-bit
	// first group (nibbles 0–1), [1] = the 12-bit second group (nibbles 2–4),
	// [2] = the 12-bit third group (nibbles 5–7). For a reg-0 tune transaction
	// the firmware loads [remainder, quotient, 0x32] of the AD60 value split
	// by the variant divisor (÷3 or ÷40) — see fcn.223b6.
	chain [3]uint16

	// counter is the frequency counter behind registers 2 to 4. loHz returns the
	// first LO's frequency now, and ifHz that of the signal in the last IF.
	counter    loCounter
	loHz, ifHz func() float64

	// settleStrobes counts reg-2 ← 0xE2 writes (the settle strobe the firmware
	// issues before polling the reg-3 gate). Diagnostic/test telemetry.
	settleStrobes int
}

// reg returns the currently-addressed A7 register index (select bits [11:8]).
func (a *a7IOBus) reg() int { return int((a.sel >> 8) & 0x0F) }

// Bits 0-2 and 4 of register 6 select what the counter counts, and how (ROM
// 0x22BAA, 0x22BE0, 0x238CA). Every other setting counts the LO coarsely.
const (
	a7CountMask = 0x17
	a7FineCount = 0x11 // the LO, every pulse
	a7CountIF   = 0x07 // the signal in the 21.4 MHz IF
)

// Status bits in register 7. The firmware shows REF UNLOCK (ROM 0x22784) or SMPLR
// UNLCK (ROM 0x23DFC) when one is clear. Two more bits are 0 here: bit 2 says that
// the oven reference is fitted (ROM 0x227BA) and bit 3 selects the hardware variant.
const (
	a7RefLocked     = 1 << 0 // the third converter's oscillator follows the 10 MHz reference
	a7SamplerLocked = 1 << 1 // the sampling oscillator follows its divider chain
)

// timerAddr returns the counter address in the select word.
func (a *a7IOBus) timerAddr() int { return int(a.sel >> 13 & 3) }

// writeSelect latches the select word written to 0xFFF728.
func (a *a7IOBus) writeSelect(v uint16) { a.sel = v }

// writeData stores a word written to 0xFFF72A into the selected register.
// Reg 0 additionally assembles the nibble-chain protocol; reg 2 tracks the
// settle strobe. See the register-semantics comment on a7IOBus.
func (a *a7IOBus) writeData(v uint16) {
	a.regs[a.reg()] = v
	switch a.reg() {
	case 0:
		// YTO serial DAC chain nibble: data bits [7:4] = sub-index 0–7 (the
		// firmware's `addi.w #0x10` per nibble), bits [3:0] = the nibble,
		// LS-nibble first within each group (2+3+3 nibbles).
		idx := int(v>>4) & 0x07
		nib := v & 0x0F
		switch {
		case idx < 2: // group 0: 8-bit
			if idx == 0 {
				a.chain[0] = 0
			}
			a.chain[0] |= nib << (4 * idx)
		case idx < 5: // group 1: 12-bit
			if idx == 2 {
				a.chain[1] = 0
			}
			a.chain[1] |= nib << (4 * (idx - 2))
		default: // group 2: 12-bit
			if idx == 5 {
				a.chain[2] = 0
			}
			a.chain[2] |= nib << (4 * (idx - 5))
		}
	case 2:
		if v&0xFF == 0xE2 {
			a.settleStrobes++
		}
		a.counter.write(a.timerAddr(), uint8(v))
	case 4:
		a.count()
	}
	if a7LogOn {
		r := a.reg()
		h := A7WriteHist[r]
		if h[0] == 0 {
			h[1], h[2] = int(v), int(v)
		}
		if int(v) < h[1] {
			h[1] = int(v)
		}
		if int(v) > h[2] {
			h[2] = int(v)
		}
		h[0]++
		A7WriteHist[r] = h
	}
}

// count makes the count that register 6 selects.
func (a *a7IOBus) count() {
	mode := a.regs[6] & a7CountMask
	if mode == a7CountIF {
		if a.ifHz != nil {
			a.counter.gate(a.ifHz(), ifPrescale)
		}
		return
	}
	if a.loHz == nil {
		return
	}
	prescale := float64(coarsePrescale)
	if mode == a7FineCount {
		prescale = fineCount
	}
	a.counter.gate(samplerIFHz(a.loHz(), a.chain[0], a.chain[1]), prescale)
}

// readData returns the selected register's value: the counter for register 3, the
// status for register 7, with the prescaler's remainder in bits 4-7, and otherwise
// the last word written.
func (a *a7IOBus) readData() uint16 {
	if a7LogOn {
		v := A7ReadHist[a.reg()]
		A7ReadHist[a.reg()] = [3]int{v[0] + 1, int(a.sel), int(a.regs[a.reg()])}
	}
	switch a.reg() {
	case 3:
		return uint16(a.counter.read(a.timerAddr()))
	case 7:
		return a7RefLocked | a7SamplerLocked | a.counter.residue<<4
	default:
		return a.regs[a.reg()]
	}
}

// YTOChain returns the assembled reg-0 YTO serial DAC chain values: the 8-bit
// first group, then the two 12-bit groups (see the chain field). For a normal
// tune these are [AD60 % divisor, AD60 / divisor, 0x32] with divisor 3 or 40
// per the hardware-variant flag. Zero until the firmware first loads the chain.
func (a *a7IOBus) YTOChain() (g0, g1, g2 uint16) {
	return a.chain[0], a.chain[1], a.chain[2]
}

// TimebaseDAC returns the 8-bit 10 MHz timebase reference DAC value (A7 reg 5;
// firmware live shadow 0x9ED7, cal-NVRAM byte 0x2FC037). Zero until written.
func (a *a7IOBus) TimebaseDAC() uint8 { return uint8(a.regs[5]) }

// SettleStrobes returns how many reg-2 settle strobes (0xE2) the firmware has
// issued — each normally precedes a reg-3 settle-gate poll (fcn.227f2).
func (a *a7IOBus) SettleStrobes() int { return a.settleStrobes }
