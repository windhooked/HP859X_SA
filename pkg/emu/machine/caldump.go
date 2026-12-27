package machine

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/windhooked/HP859X_SA/pkg/emu/bus"
	"github.com/windhooked/HP859X_SA/pkg/emu/device"
)

// Calibration storage, as the firmware's CAL FETCH (ROM 0x434E6) lays it out in
// battery-backed memory, and the working copy each block is loaded into. The
// addresses in this file are those of firmware 980615. Both memories have the same
// layout in 940822, at another place: see stored and working.
var calBlocks = []struct{ ram, nv, size uint32 }{
	{0xFF9EB6, 0x2FC016, 0x168},
	{0xFFA096, 0x2FC91A, 0x102},
	{0xFFA198, 0x2FCA1C, 0x102},
	{0xFFA29A, 0x2FCB1E, 0x020},
	{calBandInfo, calBandInfoNV, 0x078},
}

// stored translates an address in the battery-backed memory.
func (f *firmware) stored(addr uint32) uint32 {
	return addr - firmwares[0].battery + f.battery
}

// working translates an address in the working copy.
func (f *firmware) working(addr uint32) uint32 {
	return addr - firmwares[0].calibration + f.calibration
}

const (
	calSum1       = 0x2FC1FE // checksum of 0x2FC016-0x2FC17D
	calSum2       = 0x2FCB3E // checksum of 0x2FC91A-0x2FCB3D
	calStatus     = 0x2FC010 // saved calibration status word
	calBandCount  = 0x2FCB40 // number of flatness bands
	calBands      = 0x2FCBBA // flatness tables (models with more than one band)
	calBandInfo   = 0xFFA01E // eight-byte record per band; word 2, the mixer bias, is dumped
	calBandInfoNV = 0x2FCB42 // the same, stored
	calBandLimit  = 0x2FD508 // trace buffer, which follows the tables

	calMaxBands = 5
)

// calField is a run of values in CAL DUMP order (ROM 0x4DB18).
type calField struct {
	addr   uint32
	count  int
	stride uint32
	kind   calKind
}

type calKind int

const (
	calLong  calKind = iota // 32-bit integer
	calFloat                // 24-bit mantissa, 8-bit exponent
	calWord                 // 16-bit integer
	calByte                 // unsigned byte
	calCenti                // 16-bit integer in hundredths
)

var calHeader = []calField{
	{0xFF9EBC, 1, 4, calLong},
	{0xFF9F5C, 1, 4, calLong},
	{0xFF9EC0, 2, 4, calLong},
	{0xFF9F3C, 2, 4, calFloat},
	{0xFF9F54, 1, 4, calLong},
	{0xFF9F48, 1, 4, calFloat},
	{0xFF9F58, 1, 4, calFloat},
	{0xFF9F4C, 1, 4, calFloat},
	{0xFF9F44, 1, 4, calFloat},
	{0xFF9F50, 1, 4, calFloat},
	{0xFF9EBA, 1, 2, calWord},
	{0xFF9EB6, 2, 2, calWord},
	{0xFF9FA0, 1, 2, calWord},
	{0xFF9FD0, 3, 2, calWord},
	{0xFF9FC4, 3, 4, calFloat},
	{0xFF9EC8, 16, 1, calByte},
	{0xFFA29A, 16, 2, calCenti},
	{0xFF9ED8, 16, 2, calCenti},
	{0xFF9EF8, 16, 2, calByte},
	{0xFF9EF9, 16, 2, calByte},
	{0xFF9F18, 10, 2, calCenti},
	{0xFF9F2C, 8, 2, calCenti},
	{0xFFA096, 129, 2, calCenti},
}

// calBand is one flatness-correction table.
type calBand struct {
	start, stop, step int64 // Hz
	points            []int16
}

type calWrite struct {
	addr uint32
	size bus.Size
	val  uint32
}

// calDump is a parsed CAL DUMP reply.
type calDump struct {
	header []calWrite
	bands  []calBand
	info   []int16 // one value per band, present when there is more than one
}

// LoadCalDump restores calibration data captured from an instrument with
// CAL DUMP. It writes the values to battery-backed memory, on top of the
// defaults for anything CAL DUMP does not report, and has the firmware load
// them with CAL FETCH. The emulated hardware becomes the instrument the data
// describes, so that the corrections are right. The machine must have booted. The data survives a reset
// of the CPU.
func (m *Machine) LoadCalDump(text string) error {
	d, err := parseCalDump(text)
	if err != nil {
		return err
	}

	// Start from the working copy, which holds the defaults after boot.
	image := map[uint32]byte{}
	for _, b := range calBlocks {
		for i := uint32(0); i < b.size; i++ {
			image[b.ram+i] = byte(m.Bus.Read(m.fw.working(b.ram+i), bus.Byte))
		}
	}
	put := func(w calWrite) {
		for i := uint32(0); i < uint32(w.size); i++ {
			image[w.addr+i] = byte(w.val >> (8 * (uint32(w.size) - 1 - i)))
		}
	}
	for _, w := range d.header {
		put(w)
	}
	for i, v := range d.info {
		put(calWrite{calBandInfo + uint32(i)*8 + 4, bus.Word, uint32(uint16(v))})
	}
	put(calWrite{0xFF9FB4, bus.Word, uint32(len(d.bands))})

	for _, b := range calBlocks {
		for i := uint32(0); i < b.size; i++ {
			m.Bus.Write(m.fw.stored(b.nv+i), bus.Byte, uint32(image[b.ram+i]))
		}
	}
	m.Bus.Write(m.fw.stored(calBandCount), bus.Word, uint32(len(d.bands)))
	at := m.fw.stored(calBands)
	for _, b := range d.bands {
		for _, f := range []int64{b.start, b.stop, b.step} {
			hi, lo := calBCD(f)
			m.Bus.Write(at, bus.Long, hi)
			m.Bus.Write(at+4, bus.Long, lo)
			at += 8
		}
		for _, p := range b.points {
			m.Bus.Write(at, bus.Word, uint32(uint16(p)))
			at += 2
		}
	}
	m.Bus.Write(m.fw.stored(calStatus), bus.Word, 0)
	m.Bus.Write(m.fw.stored(calSum1), bus.Word, m.wordSum(m.fw.stored(0x2FC016), m.fw.stored(0x2FC17E)))
	m.Bus.Write(m.fw.stored(calSum2), bus.Word, m.wordSum(m.fw.stored(0x2FC91A), m.fw.stored(0x2FCB3E)))

	m.MMIO.SetUnit(calUnit(image, d.bands))

	const budget = 60_000_000
	if !m.HPIBWrite("CAL FETCH;", budget) {
		return fmt.Errorf("instrument did not accept CAL FETCH")
	}
	// A following query is answered only once the fetch has finished.
	if _, ok := m.HPIBQuery("ID?;", budget); !ok {
		return fmt.Errorf("instrument did not finish CAL FETCH")
	}
	if s := m.Bus.Read(m.fw.calFetchStatus, bus.Word); s != 0 {
		return fmt.Errorf("firmware rejected the calibration data (status %#04x)", s)
	}
	if !m.HPIBLocal(budget) {
		return fmt.Errorf("instrument did not return to local control")
	}
	return nil
}

// Calibration values that describe the hardware, in the working copy.
const (
	calLOOffset = 0xFF9F5C // calLong, hertz
	calLOSlope  = 0xFF9F44 // calFloat, and those below
	calFMGainHi = 0xFF9F48
	calFMGainLo = 0xFF9F4C
	calMainSpan = 0xFF9F40
	calFMSpanHi = 0xFF9F3C
	calFMSpanLo = 0xFF9F50

	calGainDAC = 0xFF9ECD // calByte per band, third converter gain

	calPeakOffset = 0xFF9EBA // calWord, in 1/8000 of the screen height

	// Gain errors, all calCenti.
	calFilterErrors   = 0xFF9ED8 // per bandwidth
	calStepGainErrors = 0xFF9F18
	calAttenErrors    = 0xFF9F2C // input attenuator
	calCalAttenErrors = 0xFFA29A
	calBandErrors     = 0xFFA2A4
	calLogErrors      = 0xFFA096
	calLogErrorCount  = 129

	// Bandwidth DAC settings, two bytes per bandwidth: LC filter, then crystal.
	calBandwidths   = 0xFF9EF8
	calFirstCrystal = 6 // 1, 3, 10 and 30 kHz
	calFirstLC      = 10
	calPoles        = 0xFF9F68 // POLE0 to POLE3
	calNotch        = 0xFF9F65 // of the 200 Hz filter
	calDCLog        = 0xFF9FD6
	calDET          = 0xFF9FD7
	calNumFilters   = 16 // 0 is the 9 kHz EMI filter (crystal), 15 the 120 kHz one (LC)
)

// calUnit returns the instrument that calibration data describes. Values that no
// instrument could have leave the default in place.
func calUnit(image map[uint32]byte, bands []calBand) device.Unit {
	long := func(a uint32) uint32 {
		return uint32(image[a])<<24 | uint32(image[a+1])<<16 | uint32(image[a+2])<<8 | uint32(image[a+3])
	}
	word := func(a uint32) float64 { return float64(int16(uint16(image[a])<<8 | uint16(image[a+1]))) }
	centi := func(table uint32, i int) float64 { return word(table+2*uint32(i)) / 100 }
	unit := device.DefaultUnit()
	set := func(v *float64, got float64) {
		if got > *v/2 && got < *v*2 {
			*v = got
		}
	}
	t := &unit.Tuning
	set(&t.OffsetHz, float64(int32(long(calLOOffset))))
	set(&t.CountsPerHz, calFloatValue(long(calLOSlope)))
	set(&t.FMGain[0], calFloatValue(long(calFMGainLo)))
	set(&t.FMGain[1], calFloatValue(long(calFMGainHi)))
	set(&t.MainSpanPerHz, calFloatValue(long(calMainSpan)))
	set(&t.FMSpanPerHz[0], calFloatValue(long(calFMSpanLo)))
	set(&t.FMSpanPerHz[1], calFloatValue(long(calFMSpanHi)))
	for i := range unit.GainDAC {
		if dac := int(image[calGainDAC+uint32(i)]); dac > device.GainDACLow {
			unit.GainDAC[i] = dac
		}
	}

	for i := 1; i < len(unit.MixerBias); i++ {
		if dac := int(word(calBandInfo + uint32(i)*8 + 4)); dac >= 0 && dac <= 0xFFF {
			unit.MixerBias[i] = dac
		}
	}

	b := &unit.Bandwidths
	for i := range b.Crystal {
		narrowestLast := uint32(calFirstCrystal + len(b.Crystal) - 1 - i)
		b.Crystal[i].DAC = int(image[calBandwidths+2*narrowestLast+1])
	}
	for i := range b.LC {
		b.LC[i].DAC = int(image[calBandwidths+2*uint32(calFirstLC+i)])
	}
	low := func(a uint32) int { return int(image[a+1]) } // of a word
	nb := &unit.NarrowBand
	for i := range nb.Filters {
		n := uint32(1 + i)
		nb.Filters[i] = device.NarrowBandFilter{
			Gain:   low(calFilterErrors + 2*n),
			Pole2Q: int(image[calBandwidths+2*n]),
			Pole3Q: low(calBandwidths + 2*n),
		}
	}
	for i := range nb.Poles {
		nb.Poles[i] = int(image[calPoles+uint32(i)])
	}
	nb.Notch, nb.DCLog, nb.DET = int(image[calNotch]), int(image[calDCLog]), int(image[calDET])

	defaults := device.DefaultBandwidths()
	rising := func(points []device.FilterPoint) bool {
		for i := 1; i < len(points); i++ {
			if points[i].DAC <= points[i-1].DAC {
				return false
			}
		}
		return true
	}
	if !rising(b.Crystal) {
		b.Crystal = defaults.Crystal
	}
	if !rising(b.LC) {
		b.LC = defaults.LC
	}

	g := &unit.Gain
	fill := func(errors []float64, table uint32) {
		for i := range errors {
			errors[i] = centi(table, i)
		}
	}
	fill(g.Attenuator[:], calAttenErrors)
	fill(g.StepGain[:], calStepGainErrors)
	fill(g.CalAtten[:], calCalAttenErrors)
	fill(g.Band[:], calBandErrors)
	unit.LogDB = make([]float64, calLogErrorCount)
	fill(unit.LogDB, calLogErrors)
	g.LC, g.Crystal = map[int]float64{}, map[int]float64{}
	for i := range calNumFilters {
		lc, crystal := int(image[calBandwidths+2*uint32(i)]), int(image[calBandwidths+2*uint32(i)+1])
		switch {
		case i >= calFirstLC:
			g.LC[lc] = centi(calFilterErrors, i)
		case i == 0 || i >= calFirstCrystal:
			g.Crystal[crystal] = centi(calFilterErrors, i)
		}
	}
	g.NarrowBand = centi(calFilterErrors, calFirstCrystal)

	unit.PeakOffset = -word(calPeakOffset) / 8000
	for _, band := range bands {
		t := device.FlatnessTable{StartHz: float64(band.start), StepHz: float64(band.step)}
		for _, p := range band.points {
			t.LossDB = append(t.LossDB, float64(p)/100)
		}
		unit.Flatness = append(unit.Flatness, t)
	}
	return unit
}

// calFloatValue decodes a calFloat: a signed 24-bit fraction and an exponent.
func calFloatValue(v uint32) float64 {
	return math.Ldexp(float64(int32(v)>>8)/(1<<23), int(int8(v)))
}

// wordSum is the firmware's calibration checksum (ROM 0x6B1C).
func (m *Machine) wordSum(from, to uint32) uint32 {
	var s uint16
	for a := from; a < to; a += 2 {
		s += uint16(m.Bus.Read(a, bus.Word))
	}
	return uint32(s)
}

func parseCalDump(text string) (*calDump, error) {
	var tok []string
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line == "" || line[0] == '#' {
			continue
		}
		for _, f := range strings.Split(line, ",") {
			if f = strings.TrimSpace(f); f != "" {
				tok = append(tok, f)
			}
		}
	}
	v := make([]float64, len(tok))
	for i, t := range tok {
		x, err := strconv.ParseFloat(t, 64)
		if err != nil {
			return nil, fmt.Errorf("value %d: %q is not a number", i+1, t)
		}
		v[i] = x
	}

	d := &calDump{}
	n := 0
	for _, f := range calHeader {
		for i := 0; i < f.count; i++ {
			if n >= len(v) {
				return nil, fmt.Errorf("calibration dump is truncated after %d values", n)
			}
			w, err := f.kind.encode(v[n])
			if err != nil {
				return nil, fmt.Errorf("value %d: %w", n+1, err)
			}
			w.addr = f.addr + uint32(i)*f.stride
			d.header = append(d.header, w)
			n++
		}
	}

	v = v[n:]
	size := uint32(calBands)
	for len(v) > 0 && (len(d.bands) < 2 || len(v) != len(d.bands)) {
		if len(d.bands) == calMaxBands || len(v) < 3 {
			return nil, fmt.Errorf("unexpected data after flatness band %d", len(d.bands))
		}
		b := calBand{start: int64(v[0]), stop: int64(v[1]), step: int64(v[2])}
		if b.start < 0 || b.step <= 0 || b.stop < b.start {
			return nil, fmt.Errorf("flatness band %d has an invalid range", len(d.bands)+1)
		}
		count := (b.stop-b.start)/b.step + 1
		if count > int64(len(v)-3) {
			return nil, fmt.Errorf("flatness band %d is truncated", len(d.bands)+1)
		}
		for _, x := range v[3 : 3+count] {
			w, err := calCenti.encode(x)
			if err != nil {
				return nil, fmt.Errorf("flatness band %d: %w", len(d.bands)+1, err)
			}
			b.points = append(b.points, int16(w.val))
		}
		size += 24 + 2*uint32(count)
		d.bands = append(d.bands, b)
		v = v[3+count:]
	}
	if len(d.bands) == 0 {
		return nil, fmt.Errorf("calibration dump has no flatness bands")
	}
	if size > calBandLimit {
		return nil, fmt.Errorf("flatness tables are too large")
	}
	for _, x := range v {
		w, err := calWord.encode(x)
		if err != nil {
			return nil, err
		}
		d.info = append(d.info, int16(w.val))
	}
	return d, nil
}

func (k calKind) encode(x float64) (calWrite, error) {
	integer := func(x, lo, hi float64, sz bus.Size) (calWrite, error) {
		if r := math.Round(x); r >= lo && r <= hi {
			return calWrite{size: sz, val: uint32(int64(r)) & uint32(1<<(8*uint(sz))-1)}, nil
		}
		return calWrite{}, fmt.Errorf("%v is out of range", x)
	}
	switch k {
	case calLong:
		return integer(x, math.MinInt32, math.MaxInt32, bus.Long)
	case calWord:
		return integer(x, math.MinInt16, math.MaxInt16, bus.Word)
	case calCenti:
		return integer(x*100, math.MinInt16, math.MaxInt16, bus.Word)
	case calByte:
		return integer(x, 0, math.MaxUint8, bus.Byte)
	default:
		return calWrite{size: bus.Long, val: calFloatBits(x)}, nil
	}
}

// calFloatBits encodes the firmware's 32-bit float: a signed 24-bit fraction
// followed by a signed 8-bit power of two.
func calFloatBits(x float64) uint32 {
	if x == 0 {
		return 0x00000081
	}
	frac, exp := math.Frexp(x)
	mant := int32(math.Round(frac * (1 << 23)))
	if mant == 1<<23 {
		mant, exp = mant/2, exp+1
	}
	return uint32(mant)<<8 | uint32(uint8(int8(exp)))
}

// calBCD encodes a frequency as the firmware's 16-digit decimal.
func calBCD(v int64) (hi, lo uint32) {
	var b uint64
	for i := 0; i < 16; i++ {
		b |= uint64(v%10) << (4 * i)
		v /= 10
	}
	return uint32(b >> 32), uint32(b)
}
