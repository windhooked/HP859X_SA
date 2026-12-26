package hd63484

import (
	"image/color"
	"os"
)

// Display geometry. The boot table at ROM 0xA95E programs MWR1=64 words per line
// and SP1=256 lines; at 2 bits per pixel (CCR=0x0180) that is a 512×256 raster.
// The analog CRT shows it on a 4:3 tube, so RenderFrame stretches it to 512×384.
const (
	VisibleWidth  = 512
	VisibleHeight = 256
	DisplayWidth  = 512
	DisplayHeight = 384

	// PaintRowPixels and PaintHeight lay the whole 64 KB video RAM (U305/U306, two
	// 256-Kbit SRAMs per CLIP 5963-2591) out at 1 bit per pixel and 64 words per
	// line, for the memory-map diagnostics in debug.go.
	PaintRowPixels = 1024
	PaintHeight    = 512
	PaintRowBytes  = PaintRowPixels / 8

	// PatternRAMWords is the pattern RAM: 16 rows of 16 bits.
	PatternRAMWords = 16
)

// fgColor is the single "lit" colour of the monochrome CRT.
var fgColor = color.RGBA{R: 0xFF, G: 0xB0, B: 0x00, A: 0xFF}

// Status register bits (User's Manual §5.4), read at 0xFFF5FD.
const (
	StatusCER = 1 << 7 // command error
	StatusARD = 1 << 6 // area detect
	StatusCED = 1 << 5 // command end
	StatusLPD = 1 << 4 // light pen detect
	StatusRFF = 1 << 3 // read FIFO full
	StatusRFR = 1 << 2 // read FIFO ready: a word is waiting
	StatusWFR = 1 << 1 // write FIFO ready: room for a word
	StatusWFE = 1 << 0 // write FIFO empty
)

// readFIFOWords is the depth of the read FIFO.
const readFIFOWords = 8

// Chip models the HD63484 ACRTC. All drawing goes to one word-addressed frame
// buffer (core), and rendering is a pure read of it, so an image always shows
// exactly what the firmware has drawn.
type Chip struct {
	// addrReg is the address register, the last value written to 0xFFF5FC. Zero
	// selects the command FIFO; anything else selects a control register, and the
	// address advances by two per word.
	addrReg uint16

	omr uint16    // Operation Mode Register, AR 0x04
	dcr uint16    // Display Control Register, AR 0x06
	sp  [3]uint16 // split screen heights SP0/SP1/SP2, AR 0x8C/0x8A/0x8E

	// core holds the frame buffer, the pointers into it and its geometry.
	core acrtc

	// ctrlRegs is the whole AR-addressed register file, for read-back.
	ctrlRegs [256]uint16

	// Drawing processor state: the parameter registers (registers.go), pattern
	// RAM, current pointer and the command word being executed, whose low byte
	// carries the AREA, COL and OPM modes.
	regs       [32]uint16
	pattern    [PatternRAMWords]uint16
	penX, penY int
	cr         uint16

	// readQ is the read FIFO, filled by RD and RPR.
	readQ []uint16

	dec decoder

	// regwatch.go: env-gated reporting of control registers we don't model.
	regDump  *os.File
	regPanic bool

	// glyphLog, set through HD63484_GLYPHLOG, records text; see glyph_logger.go.
	glyphLog *GlyphLogger

	// Diagnostics (exported so tests + cmd/* probes can introspect).
	DataWords      int            // total words fed to WriteData
	Moves          int            // AMOVE and RMOVE
	Lines          int            // line segments
	Rects          int            // ARCT/RRCT outlines
	FilledRects    int            // AFRCT/RFRCT
	Dots           int            // DOT
	Glyphs         int            // PTN cells
	AreaClears     int            // CLR and SCLR
	UnknownCmds    int            // commands the parser saw but doesn't model
	UnknownCmdHist map[uint16]int // histogram of unknown opcodes for RE

	// ClearLog, when set, is called with every CLR and SCLR.
	ClearLog func(ClearRec)

	// APLLColorHist, when set, counts polylines per CL1 value.
	APLLColorHist map[uint16]int

	// LineLog, when non-nil, records the endpoints of every drawLine call.
	// Trace-draw probes use it to distinguish the regular graticule grid
	// (long axis-aligned segments at fixed pitch) from an irregular data
	// trace (a dense run of short segments tracking sample values). Enable
	// with EnableLineLog(); drawLine appends while it is non-nil.
	LineLog []LineRec

	// DotLog, when non-nil, records the pen position of every DOT command —
	// used to locate a dot-drawn spectrum trace. Enable with EnableDotLog().
	DotLog []DotRec

	// OrgLog records the parameters of every ORG command, for cmd/crtdiag.
	OrgLog [][2]int

	// cmdRing is a fixed-size circular log of the last cmdRingCap command-FIFO
	// words fed to the parser (AR==0 path). Enabled with EnableCmdTrace(n); used
	// to capture the live HD63484 draw stream around an event (e.g. the CAL DISP;
	// cal-display render) for offline decoding without the full-frame firehose.
	cmdRing    []uint16
	cmdRingPos int
	cmdRingHas bool // ring has wrapped (all cmdRingCap slots valid)

	// cmdCap is a LINEAR capture armed on demand (StartCmdCapture): it records
	// every command word from the arm point until full. Use it to grab a one-shot
	// transition (e.g. the cal-display mode switch and its foreground clear) that
	// the steady-state ring would overwrite. Separate from cmdRing.
	cmdCap   []uint16
	cmdCapOn bool

	// ctrlCap records AR-addressed control-register writes (the addrReg≠0 path:
	// RAR/MWR/SAR display-window registers etc.) during an armed capture, as
	// (AR, value) pairs. The cal-data display may switch the displayed VRAM
	// window via these, which the command-FIFO capture (cmdCap) never sees.
	ctrlCap [][2]uint16
}

// LineRec is one captured line segment (see Chip.LineLog).
type LineRec struct{ X0, Y0, X1, Y1 int }

// EnableLineLog turns on per-line endpoint capture into Chip.LineLog.
func (c *Chip) EnableLineLog() { c.LineLog = make([]LineRec, 0, 4096) }

// DotRec is one captured DOT pen position (see Chip.DotLog).
type DotRec struct{ X, Y int }

// EnableDotLog turns on per-dot position capture into Chip.DotLog.
func (c *Chip) EnableDotLog() { c.DotLog = make([]DotRec, 0, 4096) }

// EnableCmdTrace arms the command-FIFO ring buffer to keep the last n words
// written to the chip's command stream (AR==0 path). Call CmdTrace() to read
// them back in chronological order. n<=0 disables.
func (c *Chip) EnableCmdTrace(n int) {
	if n <= 0 {
		c.cmdRing = nil
		return
	}
	c.cmdRing = make([]uint16, n)
	c.cmdRingPos = 0
	c.cmdRingHas = false
}

// recordCmd appends one command-FIFO word to the ring (called from WriteData).
func (c *Chip) recordCmd(w uint16) {
	if c.cmdCapOn && len(c.cmdCap) < cap(c.cmdCap) {
		c.cmdCap = append(c.cmdCap, w)
	}
	if c.cmdRing == nil {
		return
	}
	c.cmdRing[c.cmdRingPos] = w
	c.cmdRingPos++
	if c.cmdRingPos >= len(c.cmdRing) {
		c.cmdRingPos = 0
		c.cmdRingHas = true
	}
}

// StartCmdCapture arms a fresh LINEAR capture of up to max command words from
// now until full — use it to record a one-shot transition (arm just before the
// event). Read it back with CmdCapture().
func (c *Chip) StartCmdCapture(max int) {
	c.cmdCap = make([]uint16, 0, max)
	c.ctrlCap = make([][2]uint16, 0, 4096)
	c.cmdCapOn = true
}

// CmdCapture returns the words recorded since the last StartCmdCapture (nil if
// never armed).
func (c *Chip) CmdCapture() []uint16 { return c.cmdCap }

// CtrlCapture returns the AR-addressed control-register writes (AR,value pairs)
// recorded since the last StartCmdCapture.
func (c *Chip) CtrlCapture() [][2]uint16 { return c.ctrlCap }

// CmdTrace returns the captured command-FIFO words in chronological order
// (oldest first). Empty if EnableCmdTrace was never called.
func (c *Chip) CmdTrace() []uint16 {
	if c.cmdRing == nil {
		return nil
	}
	if !c.cmdRingHas {
		return append([]uint16(nil), c.cmdRing[:c.cmdRingPos]...)
	}
	out := make([]uint16, 0, len(c.cmdRing))
	out = append(out, c.cmdRing[c.cmdRingPos:]...)
	out = append(out, c.cmdRing[:c.cmdRingPos]...)
	return out
}

// CoreORG returns the decoded drawing origin (screen, word address) and MWR1.
func (c *Chip) CoreORG() (layer int, dpa uint32, mwr1 uint16) {
	return c.core.orgDN, c.core.orgDPA, c.core.mwr[1]
}

// WatchCoreWord arms the write-history diagnostic on one core word offset;
// every write to it is appended to log as (old, new, cmd-tag).
func (c *Chip) WatchCoreWord(off uint32, log *[][3]uint16) {
	c.core.watchWord = off
	c.core.watchLog = log
}

// CoreTagBit returns the command tag of pixel bit (0..15) in core word off —
// for diagnostics that classify lit content (tagGlyph=7 etc.).
func (c *Chip) CoreTagBit(off uint32, bit int) uint8 {
	return c.core.cmdTag[(off&acrtcRAMMask)<<4|uint32(bit&15)]
}

// CoreWord returns the frame buffer word at the given word offset.
func (c *Chip) CoreWord(off uint32) uint16 { return c.core.readword(off) }

// CoreBit reports whether the core pixel at (coreRow, px) is set (for probes).
func (c *Chip) CoreBit(coreRow, px int) bool { return c.coreBit(coreRow, px) }

// CoreLitWords counts the non-zero words in the frame buffer.
func (c *Chip) CoreLitWords() int {
	n := 0
	for _, w := range c.core.ram {
		if w != 0 {
			n++
		}
	}
	return n
}

// SAR returns Start Address Register n (20-bit word address), for probing the
// chip's display-area / split-screen layer bases.
func (c *Chip) SAR(n int) uint32 {
	if n < 0 || n >= len(c.core.sar) {
		return 0
	}
	return c.core.sar[n]
}

// New returns a chip ready for commands. Real power-on contents are undefined, so
// drawing starts out as solid lines in the brightest colour until the host
// programs the pattern and colour registers.
func New() *Chip {
	c := &Chip{UnknownCmdHist: make(map[uint16]int)}
	for i := range c.pattern {
		c.pattern[i] = 0xFFFF
	}
	c.regs[PRColor1] = 0xFFFF
	c.regs[PRPatEnd] = 0xF0F0
	c.regs[PRMask] = 0xFFFF
	c.core.mask = 0xFFFF
	c.core.setORG(0x4003, 0xa450) // the 8593's geometry, until programmed
	c.core.mwr[1] = 64
	c.core.sar[1] = 0xFFFFF
	c.glyphLog = newGlyphLoggerFromEnv()
	c.initRegWatch()
	return c
}

// WriteCmd handles a write to the chip's address register (offset 0 in its
// register file; 0x5FC in the 8593's MMIO). In the typical "select-register"
// access pattern the CPU writes a parameter-register number here, then
// reads/writes the data port. In FIFO/command mode the CPU writes commands
// directly into the data port and this register is used only for status
// inquiries — which matches what the 8593 firmware does (~2K writes, mostly
// 0x0000 to clear status / a few non-zero values for control commands).
func (c *Chip) WriteCmd(val uint16) {
	c.addrReg = val
}

// WriteData feeds one 16-bit word into the chip via the data port (0x5FE).
// Per the HD63484 Address-Register protocol, when addrReg selects a display-
// address control register (AR 0xC8..0xCF) the word is that register's value —
// capture it (auto-incrementing AR per the chip) and do NOT feed the command
// parser. Any other AR (including 0 = command-FIFO) feeds the parser, so drawing
// is unchanged. See parser.go for the FIFO state machine.
func (c *Chip) WriteData(w uint16) {
	c.DataWords++
	if c.addrReg != 0 {
		// Control-register access (AR≠0): the data word is the addressed
		// register's value, NOT a command-FIFO word. Decode it (writeControlReg
		// faithfully handles or strictly gates each register) and auto-increment
		// the AR per the chip. AR==0 is the command-FIFO entry → the parser.
		c.writeControlReg(c.addrReg, w)
		c.addrReg += 2 // HD63484 AR auto-increment (per 16-bit word)
		return
	}
	c.recordCmd(w)
	c.dec.feed(c, w)
}

// ReadStatus returns the status register. Commands complete at once, so the chip
// is always done and ready for more; only the read FIFO bits vary.
func (c *Chip) ReadStatus() uint8 {
	s := uint8(StatusCED | StatusWFR | StatusWFE)
	if len(c.readQ) > 0 {
		s |= StatusRFR
	}
	if len(c.readQ) >= readFIFOWords {
		s |= StatusRFF
	}
	return s
}

// ReadData takes the next word from the read FIFO, or 0 if it is empty.
func (c *Chip) ReadData() uint16 {
	if len(c.readQ) == 0 {
		return 0
	}
	w := c.readQ[0]
	c.readQ = c.readQ[1:]
	return w
}

// advanceRWP moves the active read/write pointer on by one word.
func (c *Chip) advanceRWP() {
	p := &c.core.rwp[c.core.rwpDN]
	*p = (*p + 1) & 0xfffff
}

// Counters / accessors used by tests + cmd/* probes.

func (c *Chip) PenX() int { return c.penX }
func (c *Chip) PenY() int { return c.penY }

// Reg returns parameter register n (0..31), or 0 if out of range. Read-only —
// for diagnostics that inspect the chip's display-control / partition setup.
func (c *Chip) Reg(n int) uint16 {
	if n < 0 || n >= len(c.regs) {
		return 0
	}
	return c.regs[n]
}

// OMR returns the Operation Mode Register (AR 0x04). GBM (bits 10-8) selects
// bits-per-pixel: 000=1bpp mono, 001=2bpp, 010=4bpp, etc.
func (c *Chip) OMR() uint16 { return c.omr }
