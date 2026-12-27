package machine_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/bus"
)

// The service commands MRD, MRDB, RDDBL and MBRD read any memory address over
// HP-IB, and MWR and MWRB write to it.
func TestMemoryCommands(t *testing.T) {
	b := newBench(t, nil)
	memory := func(addr uint32, n int) []byte {
		data := make([]byte, n)
		for i := range data {
			data[i] = byte(b.Bus.Read(addr+uint32(i), bus.Byte))
		}
		return data
	}
	rom := memory(0x1000, 4)
	if got := b.number("MRD 4096;"); got != float64(int16(binary.BigEndian.Uint16(rom))) {
		t.Errorf("MRD: %.0f, memory holds % x", got, rom[:2])
	}
	if got := b.number("MRDB 4097;"); got != float64(rom[1]) {
		t.Errorf("MRDB: %.0f, memory holds %x", got, rom[1])
	}
	if got := b.number("RDDBL 4096;"); got != float64(int32(binary.BigEndian.Uint32(rom))) {
		t.Errorf("RDDBL: %.0f, memory holds % x", got, rom)
	}

	for _, addr := range []uint32{0x1001, 0x2FC000} { // ROM and calibration memory
		const length = 4000
		got, ok := b.HPIBQuery(fmt.Sprintf("MBRD %d,%d;", addr, length), 200_000_000)
		want := append([]byte{'#', 'A', length >> 8, length & 0xFF}, memory(addr, length)...)
		if !ok || !bytes.Equal(got, want) {
			t.Errorf("MBRD at %#x: %d bytes (EOI %v) that differ from memory", addr, len(got), ok)
		}
	}

	const spare = 0xFE0000 // free memory for downloaded programs
	b.send(fmt.Sprintf("MWR %d,4660;MWRB %d,86;", spare, spare+3))
	b.query("ERR?;")
	if got := memory(spare, 4); got[0] != 0x12 || got[1] != 0x34 || got[3] != 0x56 {
		t.Errorf("after writing: % x", got)
	}
}
