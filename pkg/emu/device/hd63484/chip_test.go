package hd63484

import (
	"strings"
	"testing"
)

// isLit reports whether VRAM has bit (x, y) set — equivalent to "the pixel
// at (x, y) would be rendered in fgColor". Checks VRAM directly to avoid
// the per-call full-frame render.
func isLit(c *Chip, x, y int) bool {
	return c.core.getDot(int16(x), int16(y)) != 0
}

// feedWords pushes a sequence of 16-bit words through the chip data port.
func feedWords(c *Chip, words ...uint16) {
	for _, w := range words {
		c.WriteData(w)
	}
}

// TestAMOVE — absolute move updates the pen position.
func TestAMOVE(t *testing.T) {
	c := New()
	feedWords(c, cmdAMOVE, 100, 200)
	if c.penX != 100 || c.penY != 200 {
		t.Errorf("pen = (%d,%d), want (100,200)", c.penX, c.penY)
	}
	if c.Moves != 1 {
		t.Errorf("Moves=%d, want 1", c.Moves)
	}
}

// TestRMOVE — relative move adds to current pen.
func TestRMOVE(t *testing.T) {
	c := New()
	feedWords(c, cmdAMOVE, 100, 100)
	feedWords(c, cmdRMOVE, 10, 20)
	if c.penX != 110 || c.penY != 120 {
		t.Errorf("pen = (%d,%d), want (110,120)", c.penX, c.penY)
	}
	if c.Moves != 2 {
		t.Errorf("Moves=%d, want 2", c.Moves)
	}
}

// TestUnknownCmd — under the faithfulness contract (strict.go) an unrecognised
// command opcode at command position must PANIC deterministically, never be
// silently tallied-and-skipped. (The old behaviour hid parser desyncs behind an
// UnknownCmds counter; the gate now surfaces them.)
func TestUnknownCmd(t *testing.T) {
	c := New()
	defer func() {
		r := recover()
		if r == nil {
			t.Fatalf("feeding unknown opcode 0x4003 did not panic; the faithfulness gate must surface it")
		}
		if msg, ok := r.(string); !ok || !strings.Contains(msg, "0x4003") {
			t.Fatalf("panic message %v does not describe the offending opcode 0x4003", r)
		}
	}()
	feedWords(c, 0x4003) // not a recognised command → must hit the faithfulness gate
}
