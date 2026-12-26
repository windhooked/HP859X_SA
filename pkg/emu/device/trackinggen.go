package device

// TrackingGenerator models the 2.9 GHz tracking generator (Option 010) at
// 0xFFF764 (data) and 0xFFF766 (register select). The driver is at ROM
// 0x24BC6-0x25766.
type TrackingGenerator struct {
	// Through connects RF OUT to the analyzer's input.
	Through bool
	// Unlevelled makes the card report a levelling fault.
	Unlevelled bool

	sel  uint16
	regs [8]uint16
}

// Tracking generator registers.
const (
	tgLevel   = 0
	tgControl = 5
	tgStatus  = 6

	tgOutputOn    = 0x80
	tgStatusFault = 0x01
)

// The level word holds attenuation in 8 dB steps in bits 12-14 and the level
// DAC in bits 0-11.
const (
	tgLevelZero   = 3200 // DAC value for -10 dBm, the firmware's default
	tgCountsPerDB = 267.6
)

func (g *TrackingGenerator) writeSelect(v uint16) { g.sel = v & 7 }

func (g *TrackingGenerator) writeData(v uint16) { g.regs[g.sel] = v }

func (g *TrackingGenerator) readData() uint16 {
	if g.sel == tgStatus && g.Unlevelled {
		return tgStatusFault
	}
	return 0
}

// On reports whether the output is switched on.
func (g *TrackingGenerator) On() bool { return g.regs[tgControl]&tgOutputOn != 0 }

// LevelDBm returns the output level.
func (g *TrackingGenerator) LevelDBm() float64 {
	w := g.regs[tgLevel]
	atten := float64(w>>12&7) * 8
	return -10 - atten + (float64(w&0xFFF)-tgLevelZero)/tgCountsPerDB
}
