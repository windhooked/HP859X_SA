package device

// FastADC models the fast time-domain ADC card (Option 101) at 0xFFF750
// (control) and 0xFFF752 (data): an 8-bit converter with a 16K sample memory.
// The driver is at ROM 0x2FFDA-0x30534. The firmware prefers the converter on
// the CPU board when that is fitted, and then only initialises this card.
//
// Control bits are active low. Clearing a load bit routes the next data write
// to that register.
type FastADC struct {
	// Video returns the detected video level, 0 to 0x3FF, t seconds after the
	// trigger. n numbers the sample within the sweep.
	Video func(t float64, n int) uint16

	ctl     uint16
	rate    uint16 // clock divider: the divisor is 256-rate, or 1 for 256
	end     uint16 // samples kept after the trigger, as 0x3FFE minus the count
	delay   uint16 // trigger delay, in units of four samples
	readPtr uint16
	trigPtr uint16 // address of the first sample after the trigger
}

const (
	fastADCClockHz = 20e6
	fastADCMask    = 0x3FFF // sample memory addresses
)

// Control words with the detector and trigger options, bits 2-4 and 15, set
// the way the firmware's base value has them.
const (
	fastADCOptions   = 0x801C
	fastADCLoadRate  = 0x6EE0
	fastADCLoadEnd   = 0x7C60
	fastADCLoadRead  = 0x7CA0
	fastADCLoadDelay = 0x3EE0
	fastADCReadTrig  = 0x77E0
	fastADCReadMem   = 0x78E0
	fastADCStart     = 0x5FC3
)

func (f *FastADC) writeControl(v uint16) { f.ctl = v }

func (f *FastADC) writeData(v uint16) {
	switch f.ctl &^ fastADCOptions {
	case fastADCLoadRate:
		f.rate = v
	case fastADCLoadEnd:
		f.end = v
	case fastADCLoadRead:
		f.readPtr = v & fastADCMask
	case fastADCLoadDelay:
		f.delay = v
	case fastADCStart:
		// The memory is a ring that fills until the trigger; where the trigger
		// lands is arbitrary, and the firmware reads it back.
		f.trigPtr = v & fastADCMask
	}
}

func (f *FastADC) readData() uint16 {
	switch f.ctl &^ fastADCOptions {
	case fastADCReadTrig:
		return f.trigPtr
	case fastADCReadMem:
		v := f.sample(f.readPtr)
		f.readPtr = (f.readPtr + 1) & fastADCMask
		return v
	}
	return 0
}

// SamplePeriod returns the time between samples, in seconds.
func (f *FastADC) SamplePeriod() float64 {
	n := 256 - int(f.rate&0x1FF)
	if n < 1 {
		n = 1
	}
	return float64(n) / fastADCClockHz
}

// sample converts the video at one memory address. Addresses before the
// trigger hold earlier samples.
func (f *FastADC) sample(addr uint16) uint16 {
	if f.Video == nil {
		return 0
	}
	n := int((addr - f.trigPtr) & fastADCMask)
	if n > int(0x3FFE-f.end&fastADCMask) {
		n -= fastADCMask + 1
	}
	n += int(f.delay) * 4
	return f.Video(float64(n)*f.SamplePeriod(), n) & 0x3FC // eight bits, D2-D9
}
