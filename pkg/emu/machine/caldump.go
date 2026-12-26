package machine

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/windhooked/HP859X_SA/pkg/emu/bus"
)

// Calibration storage, as the firmware's CAL FETCH (ROM 0x434E6) lays it out in
// battery-backed memory, and the working copy each block is loaded into.
var calBlocks = []struct{ ram, nv, size uint32 }{
	{0xFF9EB6, 0x2FC016, 0x168},
	{0xFFA096, 0x2FC91A, 0x102},
	{0xFFA198, 0x2FCA1C, 0x102},
	{0xFFA29A, 0x2FCB1E, 0x020},
	{0xFFA01E, 0x2FCB42, 0x078},
}

const (
	calSum1      = 0x2FC1FE // checksum of 0x2FC016-0x2FC17D
	calSum2      = 0x2FCB3E // checksum of 0x2FC91A-0x2FCB3D
	calStatus    = 0x2FC010 // saved calibration status word
	calBandCount = 0x2FCB40 // number of flatness bands
	calBands     = 0x2FCBBA // flatness tables (models with more than one band)
	calBandInfo  = 0xFFA01E // eight-byte record per band; word 2 is dumped
	calBandLimit = 0x2FD508 // trace buffer, which follows the tables

	calFetchStatus = 0xFFB1FA // nonzero when CAL FETCH rejects the stored data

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
// them with CAL FETCH. The machine must have booted. The data survives a reset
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
			image[b.ram+i] = byte(m.Bus.Read(b.ram+i, bus.Byte))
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
			m.Bus.Write(b.nv+i, bus.Byte, uint32(image[b.ram+i]))
		}
	}
	m.Bus.Write(calBandCount, bus.Word, uint32(len(d.bands)))
	at := uint32(calBands)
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
	m.Bus.Write(calStatus, bus.Word, 0)
	m.Bus.Write(calSum1, bus.Word, m.wordSum(0x2FC016, 0x2FC17E))
	m.Bus.Write(calSum2, bus.Word, m.wordSum(0x2FC91A, 0x2FCB3E))

	const budget = 60_000_000
	if !m.HPIBWrite("CAL FETCH;", budget) {
		return fmt.Errorf("instrument did not accept CAL FETCH")
	}
	// A following query is answered only once the fetch has finished.
	if _, ok := m.HPIBQuery("ID?;", budget); !ok {
		return fmt.Errorf("instrument did not finish CAL FETCH")
	}
	if s := m.Bus.Read(calFetchStatus, bus.Word); s != 0 {
		return fmt.Errorf("firmware rejected the calibration data (status %#04x)", s)
	}
	if !m.HPIBLocal(budget) {
		return fmt.Errorf("instrument did not return to local control")
	}
	return nil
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
