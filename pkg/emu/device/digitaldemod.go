package device

import (
	"cmp"
	"slices"
)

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

	replies  []uint32       // words waiting, other than samples
	table    bool           // they are the calibration table
	measured []demodCalStep // calibration in progress
}

// demodCalStep is one step of the converter's calibration at the end of CAL AMP.
type demodCalStep struct {
	ref     uint32 // reference level, in hundredths of a dB
	setting uint32 // second parameter, a gain setting
	level   uint32 // what the converter read, 0 to 0x3FF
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
	demodDSPLevel     = 0xA7 // the level now follows
	demodDSPCalStep   = 0xAC // reference level, gain setting, step number; three words follow
	demodDSPCalResult = 0xAE // demodDSPTableLen words follow, with the table flag set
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
	d.left, d.replies, d.table = 0, nil, false
	switch p := d.params; {
	case w == demodDSPWrite && len(p) > 0:
		d.data = int(p[0])
	case w == demodDSPTable:
		d.data = demodDSPTableLen
	case w == demodDSPSetup && len(p) == 7:
		d.period = float64(p[1]) * demodDSPPeriodUnit
		d.detector = FastDetector(p[3])
	case w == demodDSPLevel:
		d.replies = []uint32{d.level() - demodDSPMid}
	case w == demodDSPCalStep && len(p) == 3:
		if p[2] == 0 {
			d.measured = nil
		}
		d.measured = append(d.measured, demodCalStep{p[0], p[1], d.level()})
		d.replies = make([]uint32, 3) // the last one would be 3 to have the step repeated
	case w == demodDSPCalResult:
		d.replies, d.table = d.calTable(), true
	case w == demodDSPRead && len(p) == 2:
		d.left, d.total = int(p[0]), int(p[0])
		d.next = int(int32(p[1]<<8) >> 8)
	}
	if w != demodDSPSelect {
		d.params = d.params[:0]
	}
}

// level returns the video level now, 0 to 0x3FF.
func (d *demodDSP) level() uint32 {
	if d.Video == nil {
		return 0
	}
	return uint32(d.Video(FastSample{Period: demodDSPPeriodUnit}))
}

// calTable returns the converter's corrections, which the firmware keeps and sends
// back with demodDSPTable. There are six columns with a row for each reference
// level, lowest first. Only the limits that the firmware puts on them are known
// (ROM 0x5E3E2): any number, the reference level, any number, 0-0xFF, 0-0x3FF, and
// a code from 0x80 to 0x83. This converter needs no correction.
func (d *demodDSP) calTable() []uint32 {
	const (
		rows    = demodDSPTableLen / 6
		centred = 0x80
		steady  = 0x80
	)
	steps := slices.Clone(d.measured)
	slices.SortStableFunc(steps, func(a, b demodCalStep) int { return cmp.Compare(int32(a.ref<<8), int32(b.ref<<8)) })
	table := make([]uint32, demodDSPTableLen)
	for i, s := range steps[:min(len(steps), rows)] {
		for column, v := range []uint32{0, s.ref, s.setting, centred, s.level, steady} {
			table[column*rows+i] = v
		}
	}
	return table
}

// tableWaiting reports whether the calibration table is still to be read. It is a
// flag in the port's status.
func (d *demodDSP) tableWaiting() bool { return d.table && len(d.replies) > 0 }

// high returns bits 16-23 of the word waiting.
func (d *demodDSP) high() uint16 {
	if len(d.replies) == 0 {
		return 0
	}
	return uint16(d.replies[0] >> 16 & 0xFF)
}

// read returns the next word, or false if none was asked for.
func (d *demodDSP) read() (uint16, bool) {
	if len(d.replies) > 0 {
		v := d.replies[0]
		d.replies = d.replies[1:]
		return uint16(v), true
	}
	if d.left == 0 || d.Video == nil {
		return 0, false
	}
	n := d.next
	d.next++
	d.left--
	v := d.Video(FastSample{N: n, Total: d.total, Time: float64(n) * d.period, Period: d.period, Detector: d.detector})
	return v - demodDSPMid, true
}
