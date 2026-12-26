package hd63484

// draw.go is the drawing processor: every graphic command ends in plot, which
// applies the chip's documented pixel pipeline (User's Manual §6.6 and §6.8,
// MAME hd63484_device::set_dot):
//
//	pattern RAM bit  →  colour register (COL)  →  area check (AREA)
//	                 →  logical operation with the frame buffer (OPM)
//
// Nothing here is specific to the 8593. In particular a "line style" is only a
// pattern RAM row scanned between PSX and PEX, and a "solid" line is one whose
// two colour registers are equal.

// Attribute fields in the low byte of every graphic command word.
func (c *Chip) opm() uint16  { return c.cr & 7 }
func (c *Chip) col() uint16  { return c.cr >> 3 & 3 }
func (c *Chip) area() uint16 { return c.cr >> 5 & 7 }

// patternAxis is one axis of the pattern RAM control registers (Pr05-Pr07).
type patternAxis struct {
	start, end   int // PSX/PSY, PEX/PEY
	ptr, zoomCnt int // PPX/PPY, PZCX/PZCY: where the scan currently stands
	zoom         int // PZX/PZY: each bit is used zoom+1 times
}

func (c *Chip) patternX() patternAxis { return c.patternAxis(0) }
func (c *Chip) patternY() patternAxis { return c.patternAxis(8) }

func (c *Chip) patternAxis(shift uint) patternAxis {
	f := func(reg uint16, s uint) int { return int(c.regs[reg] >> (s + shift) & 0xf) }
	return patternAxis{
		start: f(PRPatStart, 4), end: f(PRPatEnd, 4),
		ptr: f(PRPatPointer, 4), zoomCnt: f(PRPatPointer, 0),
		zoom: f(PRPatEnd, 0),
	}
}

// at returns the axis moved n pixels further along its scan: each bit is held
// for zoom+1 pixels and after end the scan resumes at start.
func (p patternAxis) at(n int) patternAxis {
	size := p.end - p.start + 1
	if size < 1 {
		size += 16 // the 4-bit counter wraps through 15
	}
	period := size * (p.zoom + 1)
	t := ((p.ptr-p.start)*(p.zoom+1) + p.zoomCnt + n) % period
	if t < 0 {
		t += period
	}
	p.ptr = (p.start + t/(p.zoom+1)) & 0xf
	p.zoomCnt = t % (p.zoom + 1)
	return p
}

// advancePatternX moves the X pattern pointer on by n pixels. The firmware
// relies on this: it reads Pr05 back after each piece of a trace and restores it
// before the next one, so that a dashed trace stays continuous (ROM 0xCC18).
func (c *Chip) advancePatternX(n int) {
	p := c.patternX().at(n)
	c.regs[PRPatPointer] = c.regs[PRPatPointer]&0xff00 | uint16(p.ptr<<4|p.zoomCnt)
}

// outsideArea reports whether the AREA mode suppresses drawing at (x, y). Modes
// 010/011 draw only inside the area rectangle and 110/111 only outside it; 001
// and 101 additionally end the command at the boundary, which leaves the same
// pixels for any figure that does not re-enter.
func (c *Chip) outsideArea(x, y int) bool {
	mode := c.area()
	if mode&3 == 0 {
		return false
	}
	r := func(n int) int { return int(int16(c.regs[n])) }
	inside := x >= r(PRAreaXMin) && x <= r(PRAreaXMax) && y >= r(PRAreaYMin) && y <= r(PRAreaYMax)
	return inside == (mode&4 != 0)
}

// plot draws one pixel using pattern RAM bit (px, py).
func (c *Chip) plot(x, y, px, py int) {
	if c.outsideArea(x, y) {
		return
	}
	one := c.pattern[py&0xf]>>(uint(px)&0xf)&1 != 0
	reg := uint16(PRColor0)
	if one {
		reg = PRColor1
	}
	switch c.col() {
	case 1: // zero bits leave the frame buffer alone
		if !one {
			return
		}
	case 2: // one bits leave the frame buffer alone
		if one {
			return
		}
	case 3:
		c.unimplementedf("colour mode 11 (pattern RAM direct), command %#04x", c.cr)
	}
	color := c.colorField(c.regs[reg], x, y)
	old := c.core.getDot(int16(x), int16(y))
	res := color
	switch c.opm() {
	case 1:
		res = old | color
	case 2:
		res = old & color
	case 3:
		res = old ^ color
	case 4:
		if old != c.colorField(c.regs[PRColorCmp], x, y) {
			return
		}
	case 5:
		if old == c.colorField(c.regs[PRColorCmp], x, y) {
			return
		}
	case 6:
		if old >= color {
			return
		}
	case 7:
		if old <= color {
			return
		}
	}
	c.core.setDot(int16(x), int16(y), res)
}

// colorField extracts the field of colour register value cl that belongs to the
// pixel (x, y): colour registers are a word wide and line up with the frame
// buffer word, so at 2 bits per pixel 0x5555 is colour 01 at every position.
func (c *Chip) colorField(cl uint16, x, y int) uint16 {
	_, bitPos := c.core.calcOffset(int16(x), int16(y))
	return cl >> bitPos & (1<<uint(c.core.getBpp()) - 1)
}

// drawLine draws from (x0,y0) towards (x1,y1). The end point itself is not
// drawn (manual: "a dot is not drawn at Pe"), so that joined segments do not
// touch a pixel twice; the firmware follows a figure with DOT to close it.
func (c *Chip) drawLine(x0, y0, x1, y1 int) {
	if c.LineLog != nil {
		c.LineLog = append(c.LineLog, LineRec{x0, y0, x1, y1})
	}
	dx, sx := abs(x1-x0), sign(x1-x0)
	dy, sy := abs(y1-y0), sign(y1-y0)
	pat, row := c.patternX(), c.patternY().ptr
	n := max(dx, dy)
	steep := dy >= dx
	major, minor := dx, dy
	if steep {
		major, minor = dy, dx
	}
	delta := 2*minor - major
	for i := 0; i < n; i++ {
		c.plot(x0, y0, pat.at(i).ptr, row)
		if delta >= 0 {
			if steep {
				x0 += sx
			} else {
				y0 += sy
			}
			delta -= 2 * major
		}
		if steep {
			y0 += sy
		} else {
			x0 += sx
		}
		delta += 2 * minor
	}
	c.advancePatternX(n)
}

// drawDot plots the pixel at the current pointer.
func (c *Chip) drawDot() { c.plot(c.penX, c.penY, c.patternX().ptr, c.patternY().ptr) }

// drawRect draws the outline from (x0,y0) to the opposite corner (x1,y1),
// horizontal edge first.
func (c *Chip) drawRect(x0, y0, x1, y1 int) {
	c.drawLine(x0, y0, x1, y0)
	c.drawLine(x1, y0, x1, y1)
	c.drawLine(x1, y1, x0, y1)
	c.drawLine(x0, y1, x0, y0)
}

// drawFilledRect tiles the pattern over the rectangle, both corners included.
func (c *Chip) drawFilledRect(x0, y0, x1, y1 int) {
	px, py := c.patternX(), c.patternY()
	sx, sy := 1, 1
	if x1 < x0 {
		sx = -1
	}
	if y1 < y0 {
		sy = -1
	}
	for j := 0; j <= abs(y1-y0); j++ {
		for i := 0; i <= abs(x1-x0); i++ {
			c.plot(x0+i*sx, y0+j*sy, px.at(i).ptr, py.at(j).ptr)
		}
	}
}

// directions are the eight 45° steps selected by the SD field of PTN.
var directions = [8][2]int{{1, 0}, {1, 1}, {0, 1}, {-1, 1}, {-1, 0}, {-1, -1}, {0, -1}, {1, -1}}

// drawPattern is PTN: it draws an (SZx+1)×(SZy+1) cell of the pattern at the
// current pointer. SD turns the scan in 45° steps and SL slants it. Afterwards
// the pointer stands where the next cell in the row direction would start.
func (c *Chip) drawPattern(sz uint16) {
	w, h := int(sz&0xff)+1, int(sz>>8)+1
	sd := int(c.cr >> 8 & 7)
	turn := 2
	if c.cr&0x0800 != 0 {
		turn = 1
	}
	step, row := directions[sd], directions[(sd+turn)&7]
	px, py := c.patternX(), c.patternY()
	for j := 0; j < h; j++ {
		for i := 0; i < w; i++ {
			c.plot(c.penX+j*row[0]+i*step[0], c.penY+j*row[1]+i*step[1], px.at(i).ptr, py.at(j).ptr)
		}
	}
	c.penX += h * row[0]
	c.penY += h * row[1]
	c.Glyphs++
}

// drawCircle draws a circle with the midpoint algorithm.
func (c *Chip) drawCircle(cx, cy, radius int) {
	radius = abs(radius)
	pat, row := c.patternX(), c.patternY().ptr
	x, y, err, n := radius, 0, 0, 0
	for x >= y {
		for _, p := range [8][2]int{{x, y}, {-x, y}, {x, -y}, {-x, -y}, {y, x}, {-y, x}, {y, -x}, {-y, -x}} {
			c.plot(cx+p[0], cy+p[1], pat.at(n).ptr, row)
		}
		n++
		y++
		if err <= 0 {
			err += 2*y + 1
		}
		if err > 0 {
			x--
			err -= 2*x + 1
		}
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func sign(v int) int {
	switch {
	case v < 0:
		return -1
	case v > 0:
		return 1
	}
	return 0
}
