package machine_test

import (
	"bytes"
	"math"
	"path/filepath"
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/romloader"
)

// olderDir is the ROM directory of firmware 94.08.22, which the real 8593E has.
func olderDir(t *testing.T) string {
	return filepath.Join(eepromDir(t), "Firmwares", "extracted", "Rev. H 94.08.22")
}

// olderBench is newBench with firmware 94.08.22.
func olderBench(t *testing.T) bench {
	t.Helper()
	if testing.Short() {
		t.Skip("boots to the operating loop")
	}
	rom, err := romloader.LoadDir(olderDir(t))
	if err != nil {
		t.Fatal(err)
	}
	return bootBench(t, rom, nil)
}

// Firmware 94.08.22 keeps its variables elsewhere, so it needs its own addresses
// to boot, sweep and answer.
func TestOlderFirmware(t *testing.T) {
	b := olderBench(t)
	if got := b.query("REV?;"); got != "940822" {
		t.Errorf("REV? = %s", got)
	}

	// The calibrator at 300 MHz, in the low band and at the edge of a wide span
	// that is swept in several segments.
	b.send("IP;SNGLS;")
	trace := b.sweep("CF 300MZ;SP 10MZ;")
	if at := highest(trace); at != 200 || math.Abs(trace[at]+20) > 0.5 {
		t.Errorf("calibrator: %.2f dBm at point %d, want -20 at 200", trace[at], at)
	}
	trace = b.sweep("FA 200MZ;FB 10.2GZ;")
	if at := highest(trace); at != 4 || math.Abs(trace[at]+20) > 1 {
		t.Errorf("wide span: %.2f dBm at point %d, want -20 at 4", trace[at], at)
	}

	// Reading memory over HP-IB, as pkg/859x/backup859x.py does.
	rom, err := romloader.LoadDir(olderDir(t))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := b.HPIBQuery("HD;MBRD 0,4096;", 200_000_000)
	if want := append([]byte{'#', 'A', 0x10, 0}, rom[:4096]...); !ok || !bytes.Equal(got, want) {
		t.Errorf("MBRD: %d bytes (EOI %v) that differ from the ROM", len(got), ok)
	}
}
