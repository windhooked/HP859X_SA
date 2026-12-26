package hd63484

import "image"

// RenderFrame returns the visible raster stretched to the CRT's 4:3 shape
// (DisplayWidth×DisplayHeight).
func (c *Chip) RenderFrame() *image.RGBA {
	src := c.RenderScanout()
	b := src.Bounds()
	img := image.NewRGBA(image.Rect(0, 0, DisplayWidth, DisplayHeight))
	for y := 0; y < DisplayHeight; y++ {
		for x := 0; x < DisplayWidth; x++ {
			img.SetRGBA(x, y, src.RGBAAt(x*b.Dx()/DisplayWidth, y*b.Dy()/DisplayHeight))
		}
	}
	return img
}
