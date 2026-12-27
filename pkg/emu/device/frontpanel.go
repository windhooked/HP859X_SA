package device

const frontPanelOffset = 0x400

const (
	knobClear = 0x0100 // written to 0xFFF400: the step has been counted
	knobMoved = 0x4000 // read from 0xFFF300: the knob moved one step
	knobUp    = 0x8000 // read from 0xFFF300: clockwise
)

// FrontPanel models the keys and the knob on the front of the instrument. The
// firmware scans both in the 1 ms timer interrupt (ROM 0x3EFC-0x4086).
//
// The keys are an 8 by 8 matrix at 0xFFF400. Writing selects the rows whose bit
// in the low byte is 0; reading gives the columns, where 0 is a pressed key in a
// selected row. The firmware takes a key after 30 equal scans, and the next one
// only when all keys are up.
//
// The knob reports one step at a time in bits 14 and 15 of 0xFFF300, until the
// firmware writes bit 8 of 0xFFF400.
type FrontPanel struct {
	rows uint8    // as last written, 0 selects
	down [8]uint8 // pressed keys in each row
	knob int      // steps not yet reported, clockwise positive
}

// PanelKey is a key on the front panel: its row in the matrix times 8, plus its
// column. The firmware runs its key record 8000 + PanelKey.
type PanelKey uint8

const (
	KeyConfig PanelKey = iota // also LOCAL
	KeySave
	KeyRecall
	KeyGHz // +dBm, dB
	KeyMHz // -dBm, sec
	KeyKHz // mV, ms
	KeyHz  // µV, µs, ENTER
	KeyPreset

	KeyMode
	KeyTrig
	KeyDisplay
	Key9
	Key6
	Key3
	KeyBackspace // also the minus sign
	KeyStepUp

	KeyPeakSearch
	KeyBW
	KeyTrace
	Key8
	Key5
	Key2
	KeyPoint
	KeyStepDown

	KeyMarkerFunction
	KeyAutoCouple
	KeyMarkerTo
	Key7
	Key4
	Key1
	Key0
	KeyWindowNext

	KeySweep
	KeySoft1
	KeySoft2
	KeySoft3
	KeySoft4
	KeySoft5
	KeySoft6
	KeyMarker

	KeyAuxCtrl
	KeyMeasUser
	KeyCal
	KeyCopy
	KeySingleSweep
	KeyFrequency
	KeySpan
	KeyAmplitude

	KeyWindowOn
	KeyWindowZoom

	NumPanelKeys = 50
)

// Press holds a key down until Release.
func (p *FrontPanel) Press(k PanelKey) {
	if k < NumPanelKeys {
		p.down[k/8] |= 1 << (k % 8)
	}
}

// Release lets a key go.
func (p *FrontPanel) Release(k PanelKey) {
	if k < NumPanelKeys {
		p.down[k/8] &^= 1 << (k % 8)
	}
}

// Turn moves the knob by a number of steps, clockwise if positive.
func (p *FrontPanel) Turn(steps int) { p.knob += steps }

// Turning returns the steps that the firmware has not counted yet.
func (p *FrontPanel) Turning() int { return p.knob }

func (p *FrontPanel) write(v uint16) {
	p.rows = uint8(v)
	if v&knobClear == 0 {
		return
	}
	switch {
	case p.knob > 0:
		p.knob--
	case p.knob < 0:
		p.knob++
	}
}

func (p *FrontPanel) columns() uint16 {
	var down uint8
	for row, keys := range p.down {
		if p.rows&(1<<row) == 0 {
			down |= keys
		}
	}
	return uint16(^down)
}

func (p *FrontPanel) knobStatus() uint32 {
	switch {
	case p.knob > 0:
		return knobMoved | knobUp
	case p.knob < 0:
		return knobMoved
	}
	return 0
}
