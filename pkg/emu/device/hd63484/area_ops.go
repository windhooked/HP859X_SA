package hd63484

// execClear runs CLR (0x5800) and SCLR (0x5C00): it fills the (|ax|+1)×(|ay|+1)
// word block at the read/write pointer, going right and up. SCLR combines the
// data with the frame buffer through the logical operation in the command's low
// two bits, changing only the bits set in the mask register.
//
// Neither command looks at the area registers. The 8593 depends on that: the
// area stays set to the graph while text outside it is erased with SCLR.
func (c *Chip) execClear(cr, pattern uint16, ax, ay int16) {
	if c.ClearLog != nil {
		c.ClearLog(ClearRec{RWP: c.core.rwp[c.core.rwpDN], Data: pattern, Mask: c.core.mask, W: int(ax), H: int(ay)})
	}
	c.core.clrExec(cr, pattern, ax, ay)
	c.AreaClears++
}

// ClearRec describes one CLR or SCLR. W and H are the command's parameters: one
// less than the block's size in words and lines.
type ClearRec struct {
	RWP        uint32
	Data, Mask uint16
	W, H       int
}
