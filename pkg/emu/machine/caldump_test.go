package machine_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/bus"
	"github.com/windhooked/HP859X_SA/pkg/emu/machine"
	"github.com/windhooked/HP859X_SA/pkg/emu/romloader"
)

// syntheticCalDump builds a made-up two-band dump in CAL DUMP order.
func syntheticCalDump() []string {
	v := strings.Split("300000000,130000000,52000000,21000000,2E-04,2E-06,1200000000,"+
		"1.5,1.25,4.5,7E-02,6E-04,-3,120,2,50,3000,-30000,2500,1.5,2E-07,.4", ",")
	run := func(n int, f func(i int) string) {
		for i := 0; i < n; i++ {
			v = append(v, f(i))
		}
	}
	centi := func(i int) string { return strconv.FormatFloat(float64(i-8)/100, 'f', 2, 64) }
	run(16, func(i int) string { return strconv.Itoa(100 + i) })
	run(32, centi)
	run(32, func(i int) string { return strconv.Itoa(200 - i) })
	run(18+129, centi)
	v = append(v, "100000000", "2500000000", "600000000")
	run(5, centi)
	v = append(v, "3000000000", "6000000000", "600000000")
	run(6, centi)
	return append(v, "-2", "1200")
}

func TestLoadCalDump(t *testing.T) {
	t.Run("980615", func(t *testing.T) { testLoadCalDump(t, eepromDir(t), 0xFFBEF7) })
	t.Run("940822", func(t *testing.T) { testLoadCalDump(t, olderDir(t), 0xFFBF01) })
}

// local is the address of the byte whose lowest bit is set in local control.
func testLoadCalDump(t *testing.T, dir string, local uint32) {
	if testing.Short() {
		t.Skip("boots to the operating loop")
	}
	rom, err := romloader.LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	m, err := machine.New8593A(rom)
	if err != nil {
		t.Fatal(err)
	}
	m.CPU.Reset()
	m.BootToOperatingWithSweep(100_000_000)

	want := syntheticCalDump()
	if err := m.LoadCalDump(strings.Join(want, ",")); err != nil {
		t.Fatal(err)
	}
	if m.Bus.Read(local, bus.Byte)&1 == 0 {
		t.Error("instrument was left in remote mode")
	}

	check := func(when string) {
		t.Helper()
		reply, eoi := m.HPIBQuery("CAL DUMP;", 200_000_000)
		got := strings.Split(strings.TrimSpace(string(reply)), ",")
		if !eoi || len(got) != len(want) {
			t.Fatalf("%s: CAL DUMP returned %d values (EOI %v), want %d", when, len(got), eoi, len(want))
		}
		for i := range want {
			g, err := strconv.ParseFloat(got[i], 64)
			w, _ := strconv.ParseFloat(want[i], 64)
			if d := g - w; err != nil || d > 1e-6*abs(w) || d < -1e-6*abs(w) {
				t.Errorf("%s: value %d = %s, want %s", when, i+1, got[i], want[i])
			}
		}
	}
	check("after loading")

	// The hardware has the best mixer bias of the unit that was dumped.
	m.HPIBWrite("CF 5GZ;SP 10MZ;", 200_000_000)
	m.HPIBQuery("CF?;", 200_000_000)
	if s := m.MMIO.Sweep; !s.Tune.HighBand || s.MixerLossDB != 0 {
		t.Errorf("at 5 GHz: high band %v, %.2f dB lost to the mixer bias", s.Tune.HighBand, s.MixerLossDB)
	}

	m.CPU.Reset()
	m.BootToOperatingWithSweep(100_000_000)
	check("after a reboot")
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

func TestLoadCalDumpRejectsBadData(t *testing.T) {
	m := newMachine(t)
	good := syntheticCalDump()
	edit := func(i int, s string) string {
		v := append([]string(nil), good...)
		v[i] = s
		return strings.Join(v, ",")
	}
	for name, dump := range map[string]string{
		"empty":          "",
		"not a number":   edit(3, "abc"),
		"short header":   strings.Join(good[:100], ","),
		"no bands":       strings.Join(good[:249], ","),
		"short band":     strings.Join(good[:254], ","),
		"byte too big":   edit(22, "256"),
		"zero band step": edit(251, "0"),
		"huge band":      edit(250, "9000000000000"),
	} {
		if err := m.LoadCalDump(dump); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
