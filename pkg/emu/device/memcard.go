package device

// MemoryCard is a RAM card for the card reader (Option 003).
type MemoryCard struct {
	Data           []byte
	WriteProtected bool
}

// NewMemoryCard returns a blank card. Size is in bytes and must be a power of
// two, because the reader finds a card's size from where its addresses wrap.
func NewMemoryCard(size int) *MemoryCard {
	if size <= 0 || size&(size-1) != 0 {
		panic("device: memory card size must be a power of two")
	}
	return &MemoryCard{Data: make([]byte, size)}
}

// CardReader models the memory card reader at 0xFFF758 (data) and 0xFFF75A
// (register select). The driver is at ROM 0x268AA-0x26A28.
type CardReader struct {
	card *MemoryCard
	sel  uint16
	addr uint32
}

// Card reader registers.
const (
	cardAddrLow  = 2
	cardAddrHigh = 3
	cardRead     = 4 // advances the address after each byte
	cardWrite    = 5 // advances the address after each byte
	cardStatus   = 8
)

// Card status bits, in the high byte of the status word.
const (
	cardStatusReady     = 0x01
	cardStatusProtected = 0x02
	cardStatusPresent   = 0x04
)

// Insert puts a card in the reader. A nil card empties it.
func (c *CardReader) Insert(card *MemoryCard) { c.card = card }

// Card returns the inserted card, or nil.
func (c *CardReader) Card() *MemoryCard { return c.card }

func (c *CardReader) writeSelect(v uint16) { c.sel = v }

func (c *CardReader) writeData(v uint16) {
	switch c.sel {
	case cardAddrHigh:
		c.addr = c.addr&0xFFFF | uint32(v)<<16
	case cardAddrLow:
		c.addr = c.addr&^0xFFFF | uint32(v)
	case cardWrite:
		if c.card != nil && !c.card.WriteProtected {
			c.card.Data[c.offset()] = byte(v)
		}
		c.addr++
	}
}

func (c *CardReader) readData() uint16 {
	switch c.sel {
	case cardStatus:
		if c.card == nil {
			return 0
		}
		s := uint16(cardStatusPresent | cardStatusReady)
		if c.card.WriteProtected {
			s |= cardStatusProtected
		}
		return s << 8
	case cardRead:
		v := uint16(0xFF)
		if c.card != nil {
			v = uint16(c.card.Data[c.offset()])
		}
		c.addr++
		return v
	}
	return 0
}

func (c *CardReader) offset() uint32 { return c.addr & uint32(len(c.card.Data)-1) }
