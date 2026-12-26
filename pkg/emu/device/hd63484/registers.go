package hd63484

// Drawing parameter registers (User's Manual §5.10), written with WPR and read
// with RPR. Slots the drawing engine does not use are stored so that they read
// back.
const (
	PRColor0     = 0x00 // CL0: colour for pattern bits that are 0
	PRColor1     = 0x01 // CL1: colour for pattern bits that are 1
	PRColorCmp   = 0x02 // CCMP: colour compared by OPM 100 and 101
	PREdgeColor  = 0x03 // EDG: boundary colour for PAINT
	PRMask       = 0x04 // MASK: bits SCLR, SCPY, MOD and DMOD may change
	PRPatPointer = 0x05 // PRC: PPY, PZCY, PPX, PZCX
	PRPatStart   = 0x06 // PRC: PSY, PSX
	PRPatEnd     = 0x07 // PRC: PEY, PZY, PEX, PZX
	PRAreaXMin   = 0x08 // ADR
	PRAreaYMin   = 0x09
	PRAreaXMax   = 0x0A
	PRAreaYMax   = 0x0B
	PRRWPHigh    = 0x0C // RWP: screen number and address bits 19-12
	PRRWPLow     = 0x0D // RWP: address bits 11-0 in the top 12 bits
	PRPointerX   = 0x12 // CP: current pointer, read only
	PRPointerY   = 0x13
)

// writeRegister is WPR.
func (c *Chip) writeRegister(reg, value uint16) {
	c.regs[reg&0x1F] = value
	switch reg {
	case PRMask:
		c.core.mask = value
	case PRRWPHigh:
		c.core.rwpDN = int(value >> 14)
		p := &c.core.rwp[c.core.rwpDN]
		*p = *p&0x00fff | uint32(value&0x00ff)<<12
	case PRRWPLow:
		p := &c.core.rwp[c.core.rwpDN]
		*p = *p&0xff000 | uint32(value)>>4
	}
}

// readRegister is RPR. The pointers move as commands execute, so they are
// rebuilt from the live state.
func (c *Chip) readRegister(reg uint16) uint16 {
	rwp := c.core.rwp[c.core.rwpDN]
	switch reg {
	case PRRWPHigh:
		return uint16(c.core.rwpDN)<<14 | uint16(rwp>>12)
	case PRRWPLow:
		return uint16(rwp << 4)
	case PRPointerX:
		return uint16(c.penX)
	case PRPointerY:
		return uint16(c.penY)
	}
	return c.regs[reg&0x1F]
}
