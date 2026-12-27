package machine_test

import (
	"math"
	"strconv"
	"strings"
	"testing"
)

// TestHPIBQueryRoundTrip boots the firmware and talks to it as a bus controller:
// every reply is produced by the firmware's own parser and formatters.
func TestHPIBQueryRoundTrip(t *testing.T) {
	if testing.Short() {
		t.Skip("boots to the operating loop")
	}
	m := newMachine(t)
	m.CPU.Reset()
	m.BootToOperatingWithSweep(100_000_000)

	const budget = 120_000_000
	for _, c := range []struct{ set, query, want string }{
		{"", "ID?;", "HP8593E\r\n"},
		{"", "EVNTCNT?;", ""}, // the card is not fitted, so the firmware's value is arbitrary
		{"", "REV?;", "980615\r\n"},
		{"", "CF?;", "1450000000\r\n"},
		{"CF 300MZ;", "CF?;", "300000000\r\n"},
		{"SP 10MZ;", "SP?;", "10000000\r\n"},
		{"RL -10DM;", "RL?;", "-10.00\r\n"},
	} {
		if c.set != "" && !m.HPIBWrite(c.set, budget) {
			t.Fatalf("%s: instrument did not accept the message", c.set)
		}
		got, eoi := m.HPIBQuery(c.query, budget)
		if c.want != "" && string(got) != c.want || len(got) == 0 || !eoi {
			t.Errorf("%s%s = %q (EOI %v), want %q", c.set, c.query, got, eoi, c.want)
		}
	}
}

// TestHPIBTraceReadout reads trace A over the bus and compares its highest point
// with the firmware's own peak marker.
func TestHPIBTraceReadout(t *testing.T) {
	if testing.Short() {
		t.Skip("boots to the operating loop")
	}
	m := newMachine(t)
	m.CPU.Reset()
	m.BootToOperatingWithSweep(100_000_000)

	const budget = 120_000_000
	m.HPIBWrite("CF 300MZ;SP 10MZ;SNGLS;TS;TDF P;", budget)
	m.RunHPIB(20_000_000, nil) // let the sweep finish
	number := func(s string) float64 {
		v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	ask := func(q string) string {
		reply, eoi := m.HPIBQuery(q, budget)
		if !eoi {
			t.Fatalf("%s did not end: %q", q, reply)
		}
		return string(reply)
	}
	points := strings.Split(ask("TRA?;"), ",")
	if len(points) != 401 {
		t.Fatalf("got %d points, want 401", len(points))
	}
	top, at := math.Inf(-1), 0
	for i, p := range points {
		if v := number(p); v > top {
			top, at = v, i
		}
	}
	m.HPIBWrite("MKPK HI;", budget)
	if level := number(ask("MKA?;")); level != top {
		t.Errorf("the trace peaks at %v dBm, the marker reads %v", top, level)
	}
	if at != 200 {
		t.Errorf("the 300 MHz calibrator is at point %d of a sweep centred on it", at)
	}
	freq := 295e6 + float64(at)*10e6/400
	if marker := number(ask("MKF?;")); math.Abs(marker-freq) > 10e3 { // MKF? is rounded to 10 kHz
		t.Errorf("the trace peaks at %v Hz, the marker reads %v", freq, marker)
	}
}
