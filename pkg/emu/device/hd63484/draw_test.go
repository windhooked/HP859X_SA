package hd63484

import (
	"image/color"
	"testing"
)

// newChip2bpp returns a chip set up as the 8593 uses it: 2 bits per pixel, where
// colour 1 is text and graticule and colour 2 is the trace.
func newChip2bpp() *Chip {
	c := New()
	writeControl(c, 0x02, 0x0180)
	return c
}

func writeControl(c *Chip, ar, v uint16) {
	c.WriteCmd(ar)
	c.WriteData(v)
	c.WriteCmd(0)
}

// wpr writes parameter registers given as register, value pairs.
func wpr(c *Chip, pairs ...uint16) {
	for i := 0; i < len(pairs); i += 2 {
		feedWords(c, cmdWPRBase|pairs[i], pairs[i+1])
	}
}

// s16 converts a signed coordinate to a command word.
func s16(v int) uint16 { return uint16(int16(v)) }

// row renders the colours of n pixels from (x, y) as digits.
func row(c *Chip, x, y, n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = '0' + byte(c.core.getDot(int16(x+i), int16(y)))
	}
	return string(b)
}

func wantRow(t *testing.T, c *Chip, x, y int, want string) {
	t.Helper()
	if got := row(c, x, y, len(want)); got != want {
		t.Errorf("pixels from (%d,%d) = %s, want %s", x, y, got, want)
	}
}

func TestLineExcludesEndPoint(t *testing.T) {
	c := New()
	feedWords(c, cmdAMOVE, 10, 10, cmdALINE, 14, 10)
	wantRow(t, c, 9, 10, "0111100")
	feedWords(c, cmdDOT) // how a host closes the figure
	wantRow(t, c, 9, 10, "0111110")
	if c.penX != 14 || c.penY != 10 {
		t.Errorf("pointer = (%d,%d), want (14,10)", c.penX, c.penY)
	}
}

func TestLineDirections(t *testing.T) {
	for _, d := range [][2]int{{6, 0}, {-6, 0}, {0, 6}, {0, -6}, {6, 6}, {-6, 6}, {6, 3}, {3, 6}, {-3, -6}, {-6, -3}} {
		c := New()
		feedWords(c, cmdAMOVE, 50, 50, cmdRLINE, s16(d[0]), s16(d[1]))
		n := 0
		for y := 40; y <= 60; y++ {
			for x := 40; x <= 60; x++ {
				if isLit(c, x, y) {
					n++
				}
			}
		}
		if n != 6 || !isLit(c, 50, 50) || isLit(c, 50+d[0], 50+d[1]) {
			t.Errorf("line by %v: %d pixels lit, want 6 from the start and none at the end", d, n)
		}
	}
}

// The graticule's vertical lines: pattern 0001 with PEX=4 is one dot in five.
func TestLinePatternRepeatsAtPatternEnd(t *testing.T) {
	c := newChip2bpp()
	wpr(c, PRColor0, 0, PRColor1, 0x5555, PRPatPointer, 0, PRPatStart, 0, PRPatEnd, 0x0040)
	feedWords(c, cmdWPTN, 1, 0x0001, cmdAMOVE, 0, 0, 0x8801, 12, 0)
	wantRow(t, c, 0, 0, "1000010000100")
}

func TestLinePatternStartAndZoom(t *testing.T) {
	c := newChip2bpp()
	// Bits 2..3 (value 01) with each bit used three times.
	wpr(c, PRColor0, 0, PRColor1, 0x5555, PRPatPointer, 0x0020, PRPatStart, 0x0020, PRPatEnd, 0x0032)
	feedWords(c, cmdWPTN, 1, 0x0004, cmdAMOVE, 0, 0, 0x8801, 12, 0)
	wantRow(t, c, 0, 0, "1110001110000")
}

// Equal colour registers make a line solid whatever the pattern. The 8593 draws
// its box and hp logo that way.
func TestLineSolidWhenColoursEqual(t *testing.T) {
	c := newChip2bpp()
	wpr(c, PRColor0, 0x5555, PRColor1, 0x5555)
	feedWords(c, cmdWPTN, 1, 0xCCCC, cmdAMOVE, 0, 0, 0x8800, 8, 0)
	wantRow(t, c, 0, 0, "111111110")
}

// Drawing with colour 0 and REPLACE erases.
func TestLineInColourZeroErases(t *testing.T) {
	c := newChip2bpp()
	wpr(c, PRColor0, 0xFFFF, PRColor1, 0xFFFF)
	feedWords(c, cmdAMOVE, 0, 0, 0x8800, 8, 0)
	wpr(c, PRColor0, 0, PRColor1, 0)
	feedWords(c, cmdAMOVE, 2, 0, 0x8800, 6, 0)
	wantRow(t, c, 0, 0, "330000330")
}

// A dashed trace drawn in pieces stays continuous because the pattern pointer
// carries over, and reads back through RPR so that several traces can alternate.
func TestPatternPointerCarriesOver(t *testing.T) {
	c := newChip2bpp()
	wpr(c, PRColor0, 0, PRColor1, 0x5555, PRPatPointer, 0, PRPatStart, 0, PRPatEnd, 0x0070)
	feedWords(c, cmdWPTN, 1, 0x000F, cmdAMOVE, 0, 0, 0x9801, 2, 3, 0, 6, 0)
	feedWords(c, cmdRPRBase|PRPatPointer)
	saved := c.ReadData()
	if saved != 0x0060 {
		t.Fatalf("Pr05 = %#04x after 6 pixels, want 0x0060", saved)
	}
	wpr(c, PRPatPointer, 0x0010) // another trace in between
	wpr(c, PRPatPointer, saved)
	feedWords(c, 0x8801, 16, 0)
	wantRow(t, c, 0, 0, "11110000111100000")
}

func TestPolygonCloses(t *testing.T) {
	c := New()
	feedWords(c, cmdAMOVE, 0, 0, cmdRPLG, 3, 4, 0, 0, 4, s16(-4), 0)
	for _, p := range [][2]int{{0, 0}, {4, 0}, {4, 4}, {0, 4}, {0, 2}} {
		if !isLit(c, p[0], p[1]) {
			t.Errorf("(%d,%d) not lit", p[0], p[1])
		}
	}
	if c.penX != 0 || c.penY != 0 {
		t.Errorf("pointer = (%d,%d), want the start", c.penX, c.penY)
	}
}

func TestRectangles(t *testing.T) {
	c := New()
	feedWords(c, cmdAMOVE, 10, 10, cmdARCT, 13, 12)
	wantRow(t, c, 9, 12, "011110")
	wantRow(t, c, 9, 11, "010010")
	wantRow(t, c, 9, 10, "011110")
	feedWords(c, cmdAMOVE, 33, 32, cmdRFRCT, s16(-3), s16(-2))
	for y := 30; y <= 32; y++ {
		wantRow(t, c, 29, y, "011110")
	}
	if c.Rects != 1 || c.FilledRects != 1 {
		t.Errorf("counted %d outlines and %d filled, want 1 and 1", c.Rects, c.FilledRects)
	}
}

func TestCircle(t *testing.T) {
	c := New()
	feedWords(c, cmdAMOVE, 50, 50, cmdCRCL, 10)
	for _, p := range [][2]int{{60, 50}, {40, 50}, {50, 60}, {50, 40}} {
		if !isLit(c, p[0], p[1]) {
			t.Errorf("(%d,%d) not lit", p[0], p[1])
		}
	}
	if isLit(c, 50, 50) {
		t.Error("the centre is lit")
	}
}

func TestOperationModes(t *testing.T) {
	// The frame buffer holds colours 0 1 2 3; each mode then draws colour 2 over it.
	// Modes 4-7 replace where the old colour is equal to 1, not equal to 1, lower
	// than 2 and higher than 2.
	for opm, want := range []string{"2222", "2323", "0022", "2301", "0223", "2122", "2223", "0122"} {
		c := newChip2bpp()
		for x := range 4 {
			c.core.setDot(int16(x), 0, uint16(x))
		}
		wpr(c, PRColor1, 0xAAAA, PRColorCmp, 0x5555)
		feedWords(c, cmdAMOVE, 0, 0, cmdALIN0|uint16(opm), 4, 0)
		if got := row(c, 0, 0, 4); got != want {
			t.Errorf("OPM %d: %s, want %s", opm, got, want)
		}
	}
}

func TestColourModes(t *testing.T) {
	for col, want := range []string{"1212", "1313", "3232"} {
		c := newChip2bpp()
		wpr(c, PRColor0, 0xFFFF, PRColor1, 0xFFFF)
		feedWords(c, cmdAMOVE, 0, 0, 0x8800, 4, 0)
		wpr(c, PRColor0, 0xAAAA, PRColor1, 0x5555, PRPatPointer, 0)
		feedWords(c, cmdWPTN, 1, 0x5555, cmdAMOVE, 0, 0, cmdALIN0|uint16(col)<<3, 4, 0)
		if got := row(c, 0, 0, 4); got != want {
			t.Errorf("COL %d: %s, want %s", col, got, want)
		}
	}
}

func TestAreaModes(t *testing.T) {
	inside, outside, all := "0011100", "1100011", "1111111"
	for area, want := range []string{all, inside, inside, inside, all, outside, outside, outside} {
		if area == 1 || area == 5 {
			continue // these end the command at the boundary
		}
		c := New()
		wpr(c, PRAreaXMin, 2, PRAreaYMin, 0, PRAreaXMax, 4, PRAreaYMax, 9)
		feedWords(c, cmdAMOVE, 0, 5, cmdALIN0|uint16(area)<<5, 7, 5)
		if got := row(c, 0, 5, 7); got != want {
			t.Errorf("AREA %d: %s, want %s", area, got, want)
		}
	}
}

// Text is a 10-row pattern: the first two rows are descenders, not colours.
func TestGlyphHasTenRows(t *testing.T) {
	c := newChip2bpp()
	wpr(c, PRColor0, 0, PRColor1, 0x5555, PRPatPointer, 0, PRPatStart, 0, PRPatEnd, 0x9070)
	c.core.setDot(23, 34, 2) // trace under the cell
	c.core.setDot(28, 34, 2) // and beside it
	feedWords(c, cmdAMOVE, 20, 30, cmdWPTN, glyphWPTNCount,
		0x001C, 0x0020, 0x003C, 0x0022, 0x0022, 0x0022, 0x0022, 0, 0, 0, cmdPTN, 0x0907)
	for i, want := range []string{"00111000", "00000100", "00111100", "01000100", "010001002"} {
		wantRow(t, c, 20, 30+i, want)
	}
	if c.Glyphs != 1 || c.penX != 20 || c.penY != 40 {
		t.Errorf("%d cells, pointer (%d,%d), want 1 and (20,40)", c.Glyphs, c.penX, c.penY)
	}
}

func TestPatternDirections(t *testing.T) {
	// A 2×3 cell of an all-ones pattern: where its far corner and the pointer end up.
	for _, tc := range []struct{ dir, cornerX, cornerY, penX, penY int }{
		{0x0, 1, 2, 0, 3},
		{0x2, -2, 1, -3, 0},
		{0x4, -1, -2, 0, -3},
		{0x6, 2, -1, 3, 0},
		{0x8, 3, 2, 3, 3}, // slanted
	} {
		c := New()
		feedWords(c, cmdAMOVE, 50, 50, cmdPTN|uint16(tc.dir)<<8, 0x0201)
		if !isLit(c, 50, 50) || !isLit(c, 50+tc.cornerX, 50+tc.cornerY) {
			t.Errorf("direction %x: cell corners not lit", tc.dir)
		}
		if c.penX != 50+tc.penX || c.penY != 50+tc.penY {
			t.Errorf("direction %x: pointer moved by (%d,%d), want (%d,%d)", tc.dir, c.penX-50, c.penY-50, tc.penX, tc.penY)
		}
	}
}

func TestPatternRAMStartRow(t *testing.T) {
	c := New()
	feedWords(c, cmdWPTN|0xE, 3, 1, 2, 3)
	if c.pattern[14] != 1 || c.pattern[15] != 2 || c.pattern[0] != 3 {
		t.Errorf("rows 14, 15, 0 = %v, want 1 2 3", []uint16{c.pattern[14], c.pattern[15], c.pattern[0]})
	}
}

// SCLR AND keeps one bit-plane, works under the mask, and ignores the area
// registers: text outside the graph is erased while the area is set to the graph.
func TestSCLRErasesOnePlane(t *testing.T) {
	c := newChip2bpp()
	wpr(c, PRColor1, 0xFFFF)
	feedWords(c, cmdAMOVE, s16(-40), 5, 0x8800, s16(-16), 5)
	wpr(c, PRAreaXMin, 0, PRAreaYMin, 0, PRAreaXMax, 400, PRAreaYMax, 209)
	off, _ := c.core.calcOffset(-40, 5)
	rwp := func() { wpr(c, PRRWPHigh, 0x4000|uint16(off>>12), PRRWPLow, uint16(off<<4)) }
	rwp()
	feedWords(c, cmdSCLR|2, 0xAAAA, 0, 0) // erase text in the first word
	wantRow(t, c, -40, 5, "2222222233333333")
	off++
	rwp()
	wpr(c, PRMask, 0x000F) // only the first two pixels
	feedWords(c, cmdSCLR|2, 0x5555, 0, 0)
	wantRow(t, c, -40, 5, "222222221133333333333333")
}

func TestCLRFillsAndReportsRecord(t *testing.T) {
	c := New()
	var got []ClearRec
	c.ClearLog = func(r ClearRec) { got = append(got, r) }
	wpr(c, PRRWPHigh, 0x4000, PRRWPLow, 0x0800) // word 0x80, line 2
	feedWords(c, cmdCLR, 0x1234, 1, 1)
	for _, w := range []uint32{0x80, 0x81, 0x40, 0x41} {
		if v := c.core.readword(w); v != 0x1234 {
			t.Errorf("word %#x = %#04x, want 0x1234", w, v)
		}
	}
	if want := (ClearRec{RWP: 0x80, Data: 0x1234, Mask: 0xFFFF, W: 1, H: 1}); len(got) != 1 || got[0] != want {
		t.Errorf("logged %+v, want %+v", got, want)
	}
	feedWords(c, cmdRPRBase|PRRWPHigh, cmdRPRBase|PRRWPLow)
	if hi, lo := c.ReadData(), c.ReadData(); hi != 0x4000 || lo != 0 {
		t.Errorf("pointer reads %#04x %#04x, want 0x4000 0x0000", hi, lo)
	}
}

func TestReadFIFOStatus(t *testing.T) {
	c := New()
	if s := c.ReadStatus(); s != StatusCED|StatusWFR|StatusWFE {
		t.Errorf("idle status = %#02x", s)
	}
	if v := c.ReadData(); v != 0 {
		t.Errorf("empty FIFO reads %#04x", v)
	}
	feedWords(c, cmdAMOVE, 7, s16(-3), cmdRPRBase|PRPointerX, cmdRPRBase|PRPointerY)
	if c.ReadStatus()&StatusRFR == 0 {
		t.Error("read FIFO ready not set with words waiting")
	}
	if x, y := c.ReadData(), c.ReadData(); x != 7 || y != s16(-3) {
		t.Errorf("pointer reads (%#04x,%#04x), want (7,-3)", x, y)
	}
	for range readFIFOWords {
		feedWords(c, cmdRD)
	}
	if c.ReadStatus()&StatusRFF == 0 {
		t.Error("read FIFO full not set with 8 words waiting")
	}
}

// The first word of each line is lost in the board's video pipeline, so SAR1=-1
// shows memory from address 0.
func TestScanoutStartsAfterSkew(t *testing.T) {
	c := newChip2bpp()
	writeControl(c, 0x8A, 0x0100)
	writeControl(c, 0xCC, 0x000F)
	writeControl(c, 0xCE, 0xFFFF)
	c.core.curCmd = tagPoly
	c.core.writeword(0, 0x0002)            // line 0, first pixel, trace plane
	c.core.writeword(63, 0x4000)           // line 0, last pixel
	c.core.writeword(64, 0x0001)           // line 1, first pixel
	c.core.writeword(256*64, 0xFFFF)       // below the screen
	c.core.writeword(acrtcRAMMask, 0xFFFF) // address -1
	img := c.RenderScanout()
	if b := img.Bounds(); b.Dx() != 512 || b.Dy() != 256 {
		t.Fatalf("raster is %v, want 512×256", b)
	}
	lit := map[[2]int]bool{{0, 0}: true, {511, 0}: true, {0, 1}: true}
	union, w, _ := c.ScanoutUnion(nil)
	for y := range 256 {
		for x := range 512 {
			want := lit[[2]int{x, y}]
			if got := img.RGBAAt(x, y) == fgColor; got != want {
				t.Errorf("(%d,%d) lit = %v, want %v", x, y, got, want)
			}
			if got := union[y*w+x] == 1; got != want {
				t.Errorf("union (%d,%d) lit = %v, want %v", x, y, got, want)
			}
		}
	}
	if got := c.RenderScanoutByCmd().RGBAAt(0, 0); got != cmdTagColors[tagPoly] {
		t.Errorf("by-command colour = %v, want %v", got, cmdTagColors[tagPoly])
	}
	if b := c.RenderFrame().Bounds(); b.Dx() != DisplayWidth || b.Dy() != DisplayHeight {
		t.Errorf("frame is %v", b)
	}
	if got := c.RenderFrame().RGBAAt(5, 5); got != (color.RGBA{A: 0xFF}) {
		t.Errorf("background = %v, want opaque black", got)
	}
}

func TestColourModeDirectPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("colour mode 11 is not modelled and must not pass silently")
		}
	}()
	feedWords(New(), cmdAMOVE, 0, 0, 0x8818, 4, 0)
}
