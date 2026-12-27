package device

import (
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/bus"
)

func TestFrontPanelKeys(t *testing.T) {
	m := NewHP8593AMMIO()
	scan := func(rows uint32) uint32 {
		m.Write(frontPanelOffset, bus.Word, rows)
		return m.Read(frontPanelOffset, bus.Word) & 0xFF
	}
	if got := scan(0x00); got != 0xFF {
		t.Errorf("no key pressed: columns %#02x, want 0xFF", got)
	}
	for k := PanelKey(0); k < NumPanelKeys; k++ {
		m.Panel.Press(k)
		col := ^(uint32(1) << (k % 8)) & 0xFF
		if got := scan(0x00); got != col {
			t.Errorf("key %d, all rows: columns %#02x, want %#02x", k, got, col)
		}
		for row := PanelKey(0); row < 8; row++ {
			want := uint32(0xFF)
			if row == k/8 {
				want = col
			}
			if got := scan(^(uint32(1) << row) & 0xFF); got != want {
				t.Errorf("key %d, row %d: columns %#02x, want %#02x", k, row, got, want)
			}
		}
		m.Panel.Release(k)
	}
	if got := scan(0x00); got != 0xFF {
		t.Errorf("after release: columns %#02x, want 0xFF", got)
	}
}

func TestFrontPanelKnob(t *testing.T) {
	m := NewHP8593AMMIO()
	status := func() uint32 { return m.Read(sweepStatusOffset, bus.Word) & 0xC000 }
	for _, c := range []struct {
		steps int
		want  uint32
	}{{2, 0xC000}, {-2, 0x4000}} {
		m.Panel.Turn(c.steps)
		for i := 0; i < 2; i++ {
			if got := status(); got != c.want {
				t.Errorf("%d steps: status %#04x, want %#04x", c.steps, got, c.want)
			}
			m.Write(frontPanelOffset, bus.Word, 0x00FE) // a key scan keeps the step
			if got := status(); got != c.want {
				t.Errorf("%d steps, after a key scan: status %#04x, want %#04x", c.steps, got, c.want)
			}
			m.Write(frontPanelOffset, bus.Word, knobClear)
		}
		if got := status(); got != 0 {
			t.Errorf("%d steps counted: status %#04x, want 0", c.steps, got)
		}
	}
}
