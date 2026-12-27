package device

import (
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/bus"
)

// TestSCIStatus checks the display status byte at 0x5FD: always done and ready for
// a word, with bit 2 set only while the read FIFO holds one.
func TestSCIStatus(t *testing.T) {
	m := NewHP8593AMMIO()
	const idle = 0x23
	status := func(when string, want uint32) {
		t.Helper()
		if got := m.Read(sciStatusOffset, bus.Byte); got != want {
			t.Errorf("%s: status = %#02x, want %#02x", when, got, want)
		}
		if got := m.Read(0x5FC, bus.Word) & 0xFF; got != want {
			t.Errorf("%s: status in a word read = %#02x, want %#02x", when, got, want)
		}
	}
	status("fresh", idle)
	m.Write(0x5FC, bus.Word, 0x0000)
	m.Write(0x5FE, bus.Word, 0x0800) // WPR 0
	m.Write(0x5FE, bus.Word, 0x1234)
	status("after a command", idle)
	m.Write(0x5FE, bus.Word, 0x0C00) // RPR 0
	status("with a word to read", idle|0x04)
	if got := m.Read(0x5FE, bus.Word); got != 0x1234 {
		t.Errorf("RPR reads %#04x, want 0x1234", got)
	}
	status("after reading it", idle)
	m.Display = nil
	status("without a display", sciStatusReady)
}

// TestMMIOReadWriteRoundtrip checks that ordinary registers (not the SCI status
// override) can be written and read back correctly.
func TestMMIOReadWriteRoundtrip(t *testing.T) {
	m := NewHP8593AMMIO()

	// Timer control register at offset 0x007 (byte write).
	m.Write(0x007, bus.Byte, 0x82)
	if got := m.Read(0x007, bus.Byte); got != 0x82 {
		t.Errorf("PPI control = %#02x, want 0x82", got)
	}

	// TMS9914A HP-IB controller at offset 0x600..0x60F. Reads and writes
	// at the same chip-local address access DIFFERENT registers (read =
	// status / data, write = mask / data / auxiliary command), so a
	// write-then-read of 0xFF at 0x606 (= BSR read / ADR write on the
	// chip) returns the read-side register's value (BSR), NOT what we
	// wrote to ADR. The minimal model in tms9914a.go initialises both
	// to zero, so we expect 0 back.
	m.Write(0x606, bus.Byte, 0xFF)
	if got := m.Read(0x606, bus.Byte); got != 0x00 {
		t.Errorf("HP-IB reg 0x606 read after write = %#02x, want 0x00 (read-side BSR, not write-side ADR)",
			got)
	}
}
