package radio

import (
	"fmt"
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/analog"
	"github.com/windhooked/HP859X_SA/pkg/emu/device"
	"github.com/windhooked/HP859X_SA/pkg/rtltcp"
	"github.com/windhooked/HP859X_SA/pkg/sdr"
)

// A pager message arrives whole at every speed, with the frequency a little off, from
// an antenna and, mirrored, from the analyzer's IF output.
func TestPager(t *testing.T) {
	const hz, at = 439.9e6, 439.9875e6
	pages := []Page{{1234567, "TEST 1: PUMP 3 PRESSURE LOW"}, {8, "b"}, {2000001, "A longer text, which needs more than one batch of sixteen words to send it."}}
	for _, c := range []struct {
		bitRate float64
		rate    int
		viaIF   bool
	}{
		{512, 240_000, false}, {1200, 240_000, true}, {2400, 240_000, false},
		{1200, 960_000, false}, {2400, 960_000, true}, {1200, 2_400_000, true},
	} {
		t.Run(fmt.Sprintf("%g bit per s at %d, IF output %v", c.bitRate, c.rate, c.viaIF), func(t *testing.T) {
			t.Parallel()
			every := 1.6 + 1000/c.bitRate
			r := New()
			r.Update(
				device.IFOutput{BandwidthHz: 3e6, NoiseDBm: -70, Tones: []device.IFTone{{InputHz: at, Hz: ifHz + hz - at, DBm: -20}}},
				[]Transmission{{Name: "test", Signal: analog.Signal{Hz: at, DBm: -60}, Burst: Pager(c.bitRate, every, pages...)}})
			set := rtltcp.Settings{FrequencyHz: hz, RateHz: c.rate}
			if c.viaIF {
				set.FrequencyHz = ifHz
			}
			p := sdr.NewPager(c.rate, at-hz+800)
			var got []sdr.Page
			iq := make([]byte, 2*c.rate/15)
			for range int(15 * 3 * every) {
				r.Samples(iq, set)
				if c.viaIF {
					sdr.Mirror(iq)
				}
				got = append(got, p.Add(sdr.Samples(iq))...)
			}
			if len(got) != len(pages) {
				t.Fatalf("%d messages: %+v", len(got), got)
			}
			for i, g := range got {
				if g != (sdr.Page{Address: pages[i].Address, Function: 3, BitRate: int(c.bitRate), Text: pages[i].Text}) {
					t.Errorf("%+v", g)
				}
			}
		})
	}
}
