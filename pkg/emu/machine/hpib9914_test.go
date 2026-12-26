package machine_test

import "testing"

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
		{"", "EVNTCNT?;", "0\r\n"}, // needs an option card that is not fitted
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
		if string(got) != c.want || !eoi {
			t.Errorf("%s%s = %q (EOI %v), want %q", c.set, c.query, got, eoi, c.want)
		}
	}
}
