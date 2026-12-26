package device

import "math"

// TVSignal is a composite video signal at the TV trigger card's input.
type TVSignal struct {
	PAL      bool // 625 lines at 50 fields/s; otherwise 525 lines at 59.94
	Positive bool // positive-going modulation, as TVSYNC POS selects
}

func (s *TVSignal) timing() (linePeriod, fieldPeriod float64) {
	if s.PAL {
		return 64e-6, 312.5 * 64e-6
	}
	const line = 1.001 / 15750
	return line, 262.5 * line
}

// TVTriggerCard models the TV trigger (Option 102) at 0xFFF754 (data) and
// 0xFFF756 (register select, active low). It holds off the sweep until the
// selected line. The driver is at ROM 0x309C0-0x30B36. The card's FM
// demodulator and audio registers are latched but have no effect.
type TVTriggerCard struct {
	// Signal is the demodulated TV signal. Nil means none is received, and an
	// armed trigger then never fires.
	Signal *TVSignal

	sel     uint16
	regs    [5]uint16
	armed   bool
	elapsed float64 // seconds since arming
	phase   float64 // time within the current frame
}

// TV trigger registers, numbered by the select bit that is low.
const (
	tvControl = 0
	tvLine    = 2
)

const (
	tvModeMask  = 0xF000
	tvModeOff   = 0xA000
	tvModeArmed = 0x7000 // the firmware writes 0x1000, 0x5000, then this for each sweep
	tvFieldMask = 0x0C00
	tvFieldEven = 0x0400
	tvFieldOdd  = 0x0800
	tvNegative  = 0x0080
)

// TV standards, in bits 12-13 of the control register.
const (
	tvNTSC = iota
	tvPALM
	tvPAL
	tvSECAML
)

// tvLineOffset is what the firmware adds to the line number for each standard.
var tvLineOffset = [4]int{tvNTSC: 0, tvPALM: 3, tvPAL: 2, tvSECAML: 2}

func activeLowIndex(sel uint16, n int) int {
	for i := 0; i < n; i++ {
		if sel&(1<<i) == 0 {
			return i
		}
	}
	return -1
}

func (c *TVTriggerCard) writeSelect(v uint16) { c.sel = v }

func (c *TVTriggerCard) writeData(v uint16) {
	i := activeLowIndex(c.sel, len(c.regs))
	if i < 0 {
		return
	}
	c.regs[i] = v
	if i == tvLine {
		arm := v&tvModeMask == tvModeArmed
		if arm && !c.armed {
			c.elapsed = 0
		}
		c.armed = arm
	}
}

func (c *TVTriggerCard) standard() int { return int(c.regs[tvControl] >> 12 & 3) }

// PAL reports whether the card is set for 625-line video.
func (c *TVTriggerCard) PAL() bool { return c.standard() >= tvPAL }

// Line returns the selected line number.
func (c *TVTriggerCard) Line() int {
	return int(c.regs[tvLine]&0x3FF) - 1 - tvLineOffset[c.standard()]
}

// Advance moves the video signal on by dt seconds.
func (c *TVTriggerCard) Advance(dt float64) {
	if c.armed {
		c.elapsed += dt
	}
	c.phase += dt
	if c.Signal != nil {
		_, field := c.Signal.timing()
		c.phase = math.Mod(c.phase, 2*field)
	}
}

// Waiting reports whether the card is on and holding off the sweep.
func (c *TVTriggerCard) Waiting() bool {
	return c.on() && !(c.armed && c.passedLine())
}

func (c *TVTriggerCard) on() bool {
	mode := c.regs[tvLine] & tvModeMask
	return mode != 0 && mode != tvModeOff
}

// passedLine reports whether the selected line has begun since arming.
func (c *TVTriggerCard) passedLine() bool {
	s := c.Signal
	if s == nil || s.PAL != c.PAL() || s.Positive == (c.regs[tvControl]&tvNegative != 0) {
		return false // no sync
	}
	line, field := s.timing()
	at := float64(c.Line()) * line
	period := field
	switch c.regs[tvLine] & tvFieldMask {
	case tvFieldOdd:
		period = 2 * field
	case tvFieldEven:
		period = 2 * field
		at += field
	}
	since := math.Mod(c.phase-at, period)
	if since < 0 {
		since += period
	}
	return since <= c.elapsed
}
