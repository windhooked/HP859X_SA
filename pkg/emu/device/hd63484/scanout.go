package hd63484

import (
	"image"
	"image/color"
)

// externalSkew is how many words the board's video pipeline discards at the start
// of each line. The ACRTC only issues addresses: latches and shift registers
// outside it delay the pixels, and the display enable is shifted to match
// (OMR=0xC588 sets the DISP skew field to 1). The start address has to make up
// for the words lost, which is why the firmware programs SAR1=-1 (0xFFFFF): the
// first word shown is then address 0, the start of a memory line, and the last is
// address 63. MAME has the same per-board setting (set_external_skew).
//
// Without it the picture sits 8 pixels too far right: the left labels lose their
// first letter and the 8th softkey character wraps to the left edge.
const externalSkew = 1

// scan calls visit for each pixel of the Base screen, SP1 lines of MWR1 words
// from SAR1, with its frame buffer word, bit position and colour value.
func (c *Chip) scan(visit func(x, y int, word uint32, bit int, value uint16)) (w, h int) {
	mwr, bpp := c.scanWidth(), c.core.getBpp()
	ppw := 16 / bpp
	w, h = mwr*ppw, c.scanLines()
	for y := 0; y < h; y++ {
		for i := 0; i < mwr; i++ {
			word := (c.core.sar[1] + externalSkew + uint32(y*mwr+i)) & acrtcRAMMask
			v := c.core.ram[word]
			if v == 0 {
				continue // all background
			}
			for b := 0; b < ppw; b++ {
				if p := v >> uint(b*bpp) & (1<<uint(bpp) - 1); p != 0 {
					visit(i*ppw+b, y, word, b*bpp, p)
				}
			}
		}
	}
	return w, h
}

func (c *Chip) scanWidth() int {
	if c.core.mwr[1] == 0 {
		return 64
	}
	return int(c.core.mwr[1])
}

func (c *Chip) scanLines() int {
	if c.sp[1] == 0 {
		return VisibleHeight
	}
	return int(c.sp[1])
}

// blankFrame returns an opaque black image for the Base screen plus extra lines.
func (c *Chip) blankFrame(extra int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, c.scanWidth()*16/c.core.getBpp(), c.scanLines()+extra))
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 0xFF
	}
	return img
}

// RenderScanout returns the raster the chip sends to the CRT, derived entirely
// from the display registers the firmware programs.
func (c *Chip) RenderScanout() *image.RGBA {
	img := c.blankFrame(0)
	c.scan(func(x, y int, _ uint32, _ int, _ uint16) { img.SetRGBA(x, y, fgColor) })
	return img
}

// RenderScanoutByCmd is RenderScanout with each pixel coloured by the class of
// command that lit it (cmdTagColors) and a legend strip below. It makes a
// rendering fault traceable to a command.
func (c *Chip) RenderScanoutByCmd() *image.RGBA {
	const legendH = 20
	img := c.blankFrame(legendH)
	c.scan(func(x, y int, word uint32, bit int, value uint16) {
		if value&1 == 0 {
			bit++ // lit in the upper plane only
		}
		col := cmdTagColors[c.core.cmdTag[word<<4|uint32(bit)]]
		if col == (color.RGBA{}) {
			col = fgColor
		}
		img.SetRGBA(x, y, col)
	})
	drawCmdLegend(img, c.scanLines())
	return img
}

// ScanoutUnion ORs the raster into dst (one byte per pixel, 1 = lit), reusing dst
// when it has the right size. Sampling several times per displayed frame does what
// the CRT's beam does: the gap that the firmware keeps erased just ahead of the
// trace moves on between samples and so does not show.
func (c *Chip) ScanoutUnion(dst []uint8) ([]uint8, int, int) {
	w, h := c.scanWidth()*16/c.core.getBpp(), c.scanLines()
	if len(dst) != w*h {
		dst = make([]uint8, w*h)
	}
	c.scan(func(x, y int, _ uint32, _ int, _ uint16) { dst[y*w+x] = 1 })
	return dst, w, h
}

// coreBit reports whether pixel px of frame buffer line coreRow is lit.
func (c *Chip) coreBit(coreRow, px int) bool {
	bpp := c.core.getBpp()
	ppw := 16 / bpp
	w := c.core.readword(uint32(coreRow*c.scanWidth() + px/ppw))
	return w>>uint(px%ppw*bpp)&(1<<uint(bpp)-1) != 0
}
