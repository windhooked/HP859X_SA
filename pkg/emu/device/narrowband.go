package device

import "math"

// NarrowBandCard models the narrow resolution bandwidth filters (Option 130) at
// 0xFFF740. The driver is at ROM 0x20DEA-0x212D2. Bits 13-15 of each word are
// control lines; the low byte is data for the register numbered in bits 8-11.
type NarrowBandCard struct {
	lines uint16
	ctl   uint8
	dacs  [16]uint8 // alignment DACs, by register
	trims NarrowBandTrims
}

const (
	nbwBypassLine = 0x2000
	nbwPathMask   = 0xC000 // both set bypasses the card
	nbwIdle       = 6
	nbwControl    = 7
	nbwNotCal     = 0x80 // clear to connect the card's own oscillator, to align the poles
	nbwFilterMask = 0x78
	nbwGainMask   = 0x03 // in 10 dB steps
)

// nbwPoles are the DACs that tune the four poles, POLE0 to POLE3.
var nbwPoles = [4]int{0, 8, 1, nbwPole3}

// The other alignment DACs (names at ROM 0x212D4). CAL FREQ sets the poles and CAL
// AMP the rest.
const (
	nbwPole3  = 2 // in the 200 Hz filter, place of the notch
	nbwDet    = 4
	nbwPole2Q = 9    // width
	nbwPole3Q = 0xA  // width; in the 200 Hz filter, depth of the notch
	nbwGain   = 0xB  // gain
	nbwDCLog  = 0xC  // log amplifier offset
	nbwCentre = 0x80 // where the firmware starts from
)

// NarrowBandTrims holds the DAC settings that align the card.
type NarrowBandTrims struct {
	Filters    [nbwFilterCount]NarrowBandFilter // in the firmware's order: see nbwFilterCodes
	Poles      [4]int                           // POLE0 to POLE3 that tune the poles to the centre
	Notch      int                              // POLE3 that centres the notch of the 200 Hz filter
	DET, DCLog int
}

// NarrowBandFilter holds the settings for one filter.
type NarrowBandFilter struct{ Gain, Pole2Q, Pole3Q int }

// DefaultNarrowBandTrims are the settings the firmware uses before calibration
// (ROM 0x42CD2, 0x42CF2).
func DefaultNarrowBandTrims() NarrowBandTrims {
	const c = nbwCentre
	return NarrowBandTrims{
		Filters: [nbwFilterCount]NarrowBandFilter{{80, c, c}, {152, c, c}, {128, c, c}, {88, c, c}, {100, c, c}},
		Poles:   [4]int{c, c, c, c},
		Notch:   c, DET: c, DCLog: c,
	}
}

const (
	nbwFilterCount = 5
	nbwNotched     = 0 // the 200 Hz filter, flat-topped for EMI tests
)

// nbwFilterCodes are the filter select codes, in bits 3-6 of the control register.
var nbwFilterCodes = [nbwFilterCount]struct {
	code uint8
	hz   float64
}{{0x68, 200}, {0x00, 10}, {0x10, 30}, {0x60, 100}, {0x70, 300}}

// How far the DACs reach, per step. The steps that CAL AMP takes (ROM 0x471CE,
// 0x4743E, 0x47EEA, 0x46EBA) settle with these.
const (
	nbwGainStepDB  = 0.2
	nbwWidthStep   = 0.001 // share of the bandwidth
	nbwPoleStepHz  = 0.5
	nbwDCLogStepDB = 0.1

	// nbwDetSpan is the detector's offset with DET at 0, as a share of the
	// voltage at the top of the screen. CAL AMP sets DET where a signal 75 dB down
	// reads 6 dB above this offset and what is left of the signal with GAIN at 0.
	nbwDetSpan = 57.5e-6
)

// The codes, in place of a filter's, that choose the poles the card's own oscillator
// goes through (ROM 0x2112A): CALA and CALB. CALBOTH is 0.
const (
	nbwCalFirst = 0x40
	nbwCalLast  = 0x20
	nbwCalHz    = 10 // width with all four poles
)

// The 200 Hz filter is four poles with a notch that flattens the top: 200 Hz
// wide 6 dB down, and 420 Hz 20 dB down, which is what CAL AMP aims for.
const (
	notchedPoleHz  = 131
	notchWidthHz   = 25
	notchDepthDB   = 2.51
	notchedPeakDB  = 2.11 // loss at the highest point
	notchedPoleDBs = 40   // per decade, far from the centre
)

func newNarrowBandCard() *NarrowBandCard {
	n := &NarrowBandCard{trims: DefaultNarrowBandTrims()}
	for i := range n.dacs {
		n.dacs[i] = nbwCentre
	}
	return n
}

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

// filter returns the index of the filter in the signal path. ok is false when the
// card is bypassed.
func (n *NarrowBandCard) filter() (i int, ok bool) {
	path := n.lines & nbwPathMask
	if path == 0 || path == nbwPathMask || n.lines&nbwBypassLine != 0 {
		return 0, false
	}
	for i, f := range nbwFilterCodes {
		if n.ctl&nbwFilterMask == f.code {
			return i, true
		}
	}
	return 0, false
}

// off returns how far a DAC is above the setting that aligns the card.
func (n *NarrowBandCard) off(reg, aligned int) float64 { return float64(int(n.dacs[reg]) - aligned) }

// RBW returns the resolution bandwidth in hertz while the card is in the signal
// path. ok is false when it is bypassed.
func (n *NarrowBandCard) RBW() (hz float64, ok bool) {
	i, ok := n.filter()
	if !ok {
		return 0, false
	}
	f := &n.trims.Filters[i]
	steps := n.off(nbwPole2Q, f.Pole2Q)
	if i != nbwNotched {
		steps += n.off(nbwPole3Q, f.Pole3Q)
	}
	return nbwFilterCodes[i].hz * math.Exp(nbwWidthStep*steps), true
}

// shape returns the response of the filter in the signal path, in dB, or nil if
// it is the usual one.
func (n *NarrowBandCard) shape() func(offsetHz, rbw float64) float64 {
	if i, ok := n.filter(); !ok || i != nbwNotched {
		return nil
	}
	centre := -nbwPoleStepHz * n.off(nbwPole3, n.trims.Notch)
	depth := notchDepthDB * float64(n.dacs[nbwPole3Q]) / float64(max(n.trims.Filters[nbwNotched].Pole3Q, 1))
	return func(offsetHz, rbw float64) float64 {
		x := offsetHz / notchedPoleHz * nbwFilterCodes[nbwNotched].hz / rbw
		y := (offsetHz - centre) / notchWidthHz
		return notchedPeakDB - notchedPoleDBs*math.Log10(1+x*x) - depth*math.Exp(-y*y/2)
	}
}

// calibrating reports whether the card's own oscillator is connected.
func (n *NarrowBandCard) calibrating() bool {
	path := n.lines & nbwPathMask
	return path != 0 && path != nbwPathMask && n.lines&nbwBypassLine == 0 && n.ctl&nbwNotCal == 0
}

// calLossDB returns what the card's own oscillator loses in poles that are not tuned
// to it.
func (n *NarrowBandCard) calLossDB() float64 {
	poles := [...]int{0, 1, 2, 3}
	switch n.ctl & nbwFilterMask {
	case nbwCalFirst:
		return n.poleLossDB(nbwCalHz, poles[:2])
	case nbwCalLast:
		return n.poleLossDB(nbwCalHz, poles[2:])
	}
	return n.poleLossDB(nbwCalHz, poles[:])
}

// poleLossDB returns the loss at the centre of a filter of the given width from
// poles that are off tune.
func (n *NarrowBandCard) poleLossDB(hz float64, poles []int) (loss float64) {
	// Four equal poles in a row are 0.435 times as wide as each one.
	half := hz / 2 / 0.435
	for _, i := range poles {
		x := nbwPoleStepHz * n.off(nbwPoles[i], n.trims.Poles[i]) / half
		loss += 10 * math.Log10(1+x*x)
	}
	return loss
}

// GainDB returns the gain of the card while it is in the signal path.
func (n *NarrowBandCard) GainDB() float64 {
	i, ok := n.filter()
	if !ok {
		return 0
	}
	poles := []int{0, 1, 2, 3}
	if i == nbwNotched {
		poles = poles[:3]
	}
	return float64(n.ctl&nbwGainMask)*10 + nbwGainStepDB*n.off(nbwGain, n.trims.Filters[i].Gain) -
		n.poleLossDB(nbwFilterCodes[i].hz, poles)
}

// detector returns the errors of the card's detector: a voltage, as a share of
// that at the top of the screen, and a shift of the log amplifier's reading in dB.
func (n *NarrowBandCard) detector() (offset, shiftDB float64) {
	if _, ok := n.filter(); !ok {
		return 0, 0
	}
	return -nbwDetSpan * n.off(nbwDet, n.trims.DET) / nbwCentre, nbwDCLogStepDB * n.off(nbwDCLog, n.trims.DCLog)
}
