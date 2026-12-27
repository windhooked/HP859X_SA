package device

// NarrowBandCard models the narrow resolution bandwidth filters (Option 130) at
// 0xFFF740. The driver is at ROM 0x20DEA-0x212D2. Bits 13-15 of each word are
// control lines; the low byte is data for the register numbered in bits 8-11.
type NarrowBandCard struct {
	lines uint16
	ctl   uint8
	dacs  [16]uint8 // filter alignment
}

const (
	nbwBypassLine = 0x2000
	nbwPathMask   = 0xC000 // both set bypasses the card
	nbwIdle       = 6
	nbwControl    = 7
	nbwFilterMask = 0x78
	nbwGainMask   = 0x03 // in 10 dB steps
)

// Filter select codes, in bits 3-6 of the control register.
var nbwFilters = map[uint8]float64{0x00: 10, 0x10: 30, 0x60: 100, 0x68: 200, 0x70: 300}

func (n *NarrowBandCard) write(v uint16) {
	n.lines = v
	switch reg := v >> 8 & 0xF; reg {
	case nbwIdle:
	case nbwControl:
		n.ctl = uint8(v)
	default:
		n.dacs[reg] = uint8(v)
	}
}

// RBW returns the resolution bandwidth in hertz while the card is in the signal
// path. ok is false when it is bypassed.
func (n *NarrowBandCard) RBW() (hz float64, ok bool) {
	path := n.lines & nbwPathMask
	if path == 0 || path == nbwPathMask || n.lines&nbwBypassLine != 0 {
		return 0, false
	}
	hz, ok = nbwFilters[n.ctl&nbwFilterMask]
	return hz, ok
}

// GainDB returns the gain of the card while it is in the signal path.
func (n *NarrowBandCard) GainDB() float64 {
	if _, ok := n.RBW(); !ok {
		return 0
	}
	return float64(n.ctl&nbwGainMask) * 10
}
