package device

import (
	"math"
	"testing"
)

// countIF makes one count as the firmware does (ROM 0x22AFE).
func countIF(a *a7IOBus, gate uint16, mode uint16) uint32 {
	write := func(reg, addr, v uint16) {
		a.writeSelect(addr<<13 | reg<<8)
		a.writeData(v)
	}
	read := func(addr uint16) uint16 {
		a.writeSelect(addr<<13 | 3<<8)
		return a.readData()
	}
	write(6, 0, mode)
	for i, c := range []struct{ control, reload uint16 }{{0x32, gate}, {0x74, 0}, {0xB4, 0xFFFF}} {
		write(2, timerControl, c.control)
		write(2, uint16(i), c.reload&0xFF)
		write(2, uint16(i), c.reload>>8)
	}
	write(4, 0, 0)
	var n [3]uint16
	for i := uint16(1); i <= 2; i++ {
		write(2, timerControl, 0xE0|2<<i)
		if read(i)&timerNull != 0 {
			continue
		}
		low := read(i) & 0xFF
		n[i] = -(low | read(i)<<8)
	}
	return uint32(n[2])<<16 + uint32(n[1]) + 1
}

func TestLOCounter(t *testing.T) {
	// 1971 in the divider chain is 295.65 MHz; its 14th harmonic is 82.3 MHz
	// below an LO of 4221.4 MHz.
	var a a7IOBus
	a.loHz = func() float64 { return 4221.4e6 }
	a.chain = [3]uint16{2, 9, 50}

	const gate = 0x7271 // long enough to carry into the third counter
	n := countIF(&a, gate, 0)
	if hz := float64(n) * 75e6 / (gate * 256); math.Abs(hz-82.3e6) > 20 {
		t.Errorf("normal count gives %.0f Hz, want 82300000", hz)
	}
	n = countIF(&a, 1000, a7FineCount)
	a.writeSelect(7 << 8)
	n = (n-1)*16 + 16 + uint32(a.readData()>>4&0xF)
	if hz := float64(n) * 7.5e6 / (1000 * 256); math.Abs(hz-82.3e6) > 30 {
		t.Errorf("fine count gives %.0f Hz, want 82300000", hz)
	}

	a.ifHz = func() float64 { return 21.4e6 }
	n = countIF(&a, gate, a7CountIF)
	if hz := float64(n) * 30e6 / (gate * 256); math.Abs(hz-21.4e6) > 10 {
		t.Errorf("IF count gives %.0f Hz, want 21400000", hz)
	}
}
