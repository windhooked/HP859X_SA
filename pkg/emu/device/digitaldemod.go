package device

// demodDSP models the digital demodulator card (Option 151) as a fast
// converter. It digitizes sweeps that the 68000 cannot follow: zero span below
// 20 ms, and any sweep with the negative peak detector. The firmware talks to
// the card's signal processor through the port at 0xFFF75C/0xFFF75E (see
// analogBus) with 24-bit words: the number of parameters, the parameters, then a
// function code. Demodulation itself is not modeled.
type demodDSP struct {
	// Video returns the detected video level, 0 to 0x3FF.
	Video func(FastSample) uint16

	params []uint32
	want   int // parameters still to come
	data   int // words of a table still to come

	period   float64 // seconds between samples
	detector FastDetector
	next     int // number of the next sample to read; 0 is the first after the trigger
	left     int // samples left to read
	total    int // samples in the read-out
}

// FastSample is one conversion of a fast time-domain converter.
type FastSample struct {
	N        int     // number within the sweep segment; negative before the trigger
	Total    int     // number of samples in the segment
	Time     float64 // start, in seconds after the trigger
	Period   float64 // time to the next sample, in seconds
	Detector FastDetector
}

// FastDetector says which level within its period a sample holds.
type FastDetector uint8

const (
	DetectSample   FastDetector = iota // the level at the start
	DetectPositive                     // the highest
	DetectNegative                     // the lowest
)

// Function codes. Codes start at 0x20; smaller words are parameter counts.
const (
	demodDSPFirstCode = 0x20
	demodDSPWrite     = 0x20 // the first parameter counts the words that follow
	demodDSPSetup     = 0x91 // -, period in 0.1 µs, -, detector, -, -, -
	demodDSPSelect    = 0x94 // number of samples, number of the first one
	demodDSPRead      = 0x95 // the samples follow
	demodDSPTable     = 0xAF // demodDSPTableLen words follow

	demodDSPTableLen   = 120
	demodDSPPeriodUnit = 100e-9
	demodDSPMid        = 0x200 // samples are signed, 10 bits
)

// receive takes one word from the firmware.
func (d *demodDSP) receive(w uint32) {
	switch {
	case d.data > 0:
		d.data--
		return
	case d.want > 0:
		d.want--
		d.params = append(d.params, w)
		return
	case w < demodDSPFirstCode:
		d.want = int(w)
		d.params = d.params[:0]
		return
	}
	d.left = 0
	switch p := d.params; {
	case w == demodDSPWrite && len(p) > 0:
		d.data = int(p[0])
	case w == demodDSPTable:
		d.data = demodDSPTableLen
	case w == demodDSPSetup && len(p) == 7:
		d.period = float64(p[1]) * demodDSPPeriodUnit
		d.detector = FastDetector(p[3])
	case w == demodDSPRead && len(p) == 2:
		d.left, d.total = int(p[0]), int(p[0])
		d.next = int(int32(p[1]<<8) >> 8)
	}
	if w != demodDSPSelect {
		d.params = d.params[:0]
	}
}

// read returns the next sample, or false if none was asked for.
func (d *demodDSP) read() (uint16, bool) {
	if d.left == 0 || d.Video == nil {
		return 0, false
	}
	n := d.next
	d.next++
	d.left--
	v := d.Video(FastSample{N: n, Total: d.total, Time: float64(n) * d.period, Period: d.period, Detector: d.detector})
	return v - demodDSPMid, true
}
