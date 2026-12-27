package hd63484

import "fmt"

// Faithfulness contract for the HD63484 driver
// ─────────────────────────────────────────────
// The display driver must NOT silently ignore any command or register access.
// Anything it does not faithfully model reaches unimplementedf and PANICS
// deterministically (same input → same panic message), so unmodelled behaviour
// is surfaced immediately instead of being hidden behind a stub.
//
// The only escape is the EXPLICIT ALLOWLIST below: accesses we genuinely cannot
// model faithfully — hardware outside the chip we don't simulate, or behaviours
// with no observable effect on the 8593's 1-bit monochrome display — are listed
// here with a justification and handled as a documented, deterministic stub.
// Adding to the allowlist is a deliberate, reviewable decision; it is never a
// silent drop. Everything not implemented and not allowlisted panics.
//
// Keys are stable identifiers: "cmd:<MNEMONIC>" for command opcodes,
// "ar:<0xNN>" for Address-Register control registers, "wpr:<0xNN>" for
// parameter registers, "mmio:<0xNNN>" for MMIO display ports.

// allowedUnmodeled maps an access key → the justification for permitting it as a
// deterministic stub instead of panicking. Reviewed; grows only by explicit decision.
// probeNoPanic, when true, downgrades the command-position faithfulness panic
// to a tallied record so a probe run can capture the full stream. TEMP.
var probeNoPanic = false

// SetProbeNoPanic toggles the command-position faithfulness panic for diagnostic
// probes that drive command execution (which may emit display opcodes we don't
// yet model). When true, unmodelled command-position opcodes are tallied/dropped
// instead of panicking, so a probe can run a full HP-IB command end-to-end. Do
// NOT use in production paths — the panic is the faithfulness contract.
func SetProbeNoPanic(v bool) { probeNoPanic = v }

var allowedUnmodeled = map[string]string{
	// ── AR control registers (store-only value latches) ───────────────────────
	// The 8593 drives a 1-bit monochrome CRT; our drawing engine renders a single
	// foreground colour and derives geometry from MWR1/VWW. The registers
	// below are latched in ctrlRegs (so reads are faithful) but their side-effects
	// have no observable effect on that monochrome output, so they are not acted on.
	"ar:0x02": "CCR operation/control: graphic-bit-mode (bpp) + logical-operation fields. We render a fixed foreground colour; bit-depth/raster-op have no observable effect on the monochrome 8593 output.",
	"ar:0x04": "OMR operation mode: display-enable/sync source. We unconditionally render the framebuffer; the enable/sync-source bits don't change the pixels.",
	"ar:0x06": "DCR display control: layer/split configuration. The 8593 uses a single base layer (DCR=0xC000); split-screen/overlay layering is not used.",
	"ar:0x82": "HSR horizontal sync: H-sync pulse width / timing. Pure CRT raster timing; our render samples by row/col and is timing-independent.",
	"ar:0x84": "HDR horizontal display: H front/back porch timing. CRT raster timing only; no effect on sampled pixels.",
	"ar:0x86": "VSR vertical sync: V-sync timing. CRT raster timing only; no effect on sampled pixels.",
	"ar:0x88": "VDR vertical display: V porch timing. CRT raster timing only; no effect on sampled pixels.",
	"ar:0x8a": "Vertical display-line count register (=0x0100=256 displayed lines). Display height is derived from VWW/MWR1 in render.go; latched here for read-back fidelity.",
	"ar:0x92": "HWR horizontal window: split-screen H window. Single-layer display; windowing not used.",
	"ar:0x94": "VWR-A vertical window (split layer A start). Single-layer display; split windows not used.",
	"ar:0x96": "VWR-B vertical window width (VWW=displayed lines). Geometry is derived directly from MWR1/VWW in render.go; latched here for read-back fidelity.",
	"ar:0x98": "GCR0 graphic cursor: cursor X. The 8593 firmware draws its own UI; the hardware graphic cursor is not displayed.",
	"ar:0x9a": "GCR1 graphic cursor: cursor Y. Hardware graphic cursor not displayed.",
	"ar:0x9c": "GCR2 graphic cursor: cursor definition. Hardware graphic cursor not displayed.",
	"ar:0xe0": "BCUR1 block-cursor start. Hardware block cursor not displayed on the 8593 UI.",
	"ar:0xe2": "BCUR2 block-cursor end. Hardware block cursor not displayed.",
	"ar:0xe8": "CDR cursor definition register. Hardware cursor not displayed.",
	"ar:0xea": "ZFR zoom factor (=0, no zoom). Our render applies no hardware zoom; the firmware always programs ZFR=0.",
}

// allowed reports whether key is on the explicit allowlist (a permitted,
// documented stub). Callers that are allowed proceed with their deterministic
// stub behaviour; callers that are not must panic via unimplementedf.
func allowed(key string) bool {
	_, ok := allowedUnmodeled[key]
	return ok
}

// unimplementedf panics with a deterministic, fully-described message. This is
// the faithfulness gate: reaching it means the driver hit a command or register
// access it neither models nor allowlists. The panic is intentional — it must be
// resolved by faithfully implementing the access or adding it to allowedUnmodeled
// with a justification, never by re-silencing it.
func (c *Chip) unimplementedf(format string, args ...interface{}) {
	panic("hd63484 faithfulness gate — unimplemented: " + fmt.Sprintf(format, args...))
}

// gate is the common path for a recognised-but-not-faithfully-modelled access:
// if key is allowlisted it returns true (proceed with the documented stub),
// otherwise it panics with the descriptive message.
func (c *Chip) gate(key, format string, args ...interface{}) bool {
	if allowed(key) {
		return true
	}
	c.unimplementedf(format, args...)
	return false
}

// ccrAbort (ABT) drops the command in progress and empties the FIFOs.
const ccrAbort = 0x8000

// writeControlReg decodes an AR-addressed control-register write (AR≠0). The
// registers whose effect we model (the display-address set, AR 0xC8..0xCE) have
// explicit handlers; every other control register is store-only and must be on
// the strict allowlist (ar:0xNN) with a justification — otherwise it panics, so
// no control-register access is ever silently mis-parsed as a draw command.
func (c *Chip) writeControlReg(ar, value uint16) {
	c.ctrlRegs[ar&0xFF] = value
	if c.cmdCapOn && len(c.ctrlCap) < cap(c.ctrlCap) {
		c.ctrlCap = append(c.ctrlCap, [2]uint16{ar, value})
	}
	c.regWatch(ar, value) // surface registers we don't fully model (regwatch.go)
	// Control-register file, ported from MAME hd63484.cpp video_registers_w. The
	// Memory-Width and Start-Address registers are banked: bank = (ar & 0x18) >> 3
	// (0xC2→0, 0xCA→1, 0xD2→2, 0xDA→3 for MWR; 0xC4/0xC6→0 … 0xDC/0xDE→3 for SAR).
	switch ar {
	case 0x02: // Control register / IRQ (CCR): GBM (bits 10-8) sets bits/pixel.
		// The 8593 boot display-init programs CCR=0x0180 → GBM=1 → 2 BITS PER
		// PIXEL, 8 px/word (the manual's colour-register replication rule then
		// makes CL 0x5555 = solid colour 01 [text/graticule plane], 0xAAAA =
		// colour 10 [trace plane], 0xFFFF = colour 11). Feeding it to the core
		// switches all pixel addressing (calcOffset/setDot) to 2bpp.
		c.core.ccr = value
		if value&ccrAbort != 0 {
			// The firmware does this when a device clear stops it in mid-command.
			c.dec = decoder{}
			c.readQ = nil
		}
	case 0x04: // Operation Mode Register
		c.omr = value
	case 0x06: // Display Control Register
		c.dcr = value
	case 0x82, 0x84, 0x86, 0x88, 0x92, 0x94, 0x96: // sync / display / window — stored only
	case 0x8A: // Split Screen Width 1
		c.sp[1] = value & 0x0fff
	case 0x8C: // Split Screen Width 0
		c.sp[0] = value & 0x0fff
	case 0x8E: // Split Screen Width 2
		c.sp[2] = value & 0x0fff
	case 0xC2, 0xCA, 0xD2, 0xDA: // Memory Width Registers (pitch, words/line)
		bank := (ar & 0x18) >> 3
		c.core.mwr[bank] = value & 0x0fff
	case 0xC4, 0xCC, 0xD4, 0xDC: // Start Address Register, high (bits 16-19)
		bank := (ar & 0x18) >> 3
		c.core.sar[bank] = uint32(value&0x000f)<<16 | c.core.sar[bank]&0xffff
	case 0xC6, 0xCE, 0xD6, 0xDE: // Start Address Register, low (bits 0-15)
		bank := (ar & 0x18) >> 3
		c.core.sar[bank] = uint32(value) | c.core.sar[bank]&0xf0000
	case 0xC0, 0xC8, 0xD0, 0xD8: // Raster Address Registers (RAR0-3) — latch
	default:
		// Remaining AR registers (cursors, light pen, zoom, etc.) — stored in
		// ctrlRegs above; no display side-effect modelled. Permitted as a faithful
		// latch under the strict gate.
		c.gate(fmt.Sprintf("ar:0x%02x", ar),
			"control-register write AR=%#04x value=%#04x (latched, side-effect not modelled)", ar, value)
	}
}
