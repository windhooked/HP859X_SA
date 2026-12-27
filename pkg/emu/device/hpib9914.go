package device

// HPIB9914 models the instrument's TMS9914A IEEE-488 controller together with
// the bus controller (the "PC") on the other end of the cable. The chip sits at
// 0xFFF120-0xFFF12E, eight registers at a 2-byte stride:
//
//	off  read                      write
//	0x0  interrupt status 0        interrupt mask 0
//	0x2  interrupt status 1        interrupt mask 1
//	0x4  address status            -
//	0x6  bus status                auxiliary command
//	0x8  -                         address
//	0xA  -                         serial poll
//	0xC  command pass-through      parallel poll
//	0xE  data in                   data out
//
// The map and the bit meanings are the firmware's own: its service routine at
// ROM 0x1D58 reads status at 0xFFF120/122, takes input from and sends output to
// 0xFFF12E, and issues auxiliary commands through 0xFFF126 (release-DAC 0x01,
// release-RFD 0x02, send-EOI 0x08; reset sequence at ROM 0x2C40).
//
// The model covers the device side of a one-controller bus: addressing, data
// in and out with EOI, device clear, remote/local, and the two handshake
// holdoffs the firmware relies on. Serial and parallel poll are not modelled.
type HPIB9914 struct {
	imr0, imr1 byte
	is0, is1   byte
	addr       byte
	dataIn     byte
	cmdIn      byte
	ren        bool
	remote     bool
	atn        bool
	listen     bool
	talk       bool

	reset      bool // software reset held
	holdAll    bool // hold RFD after every data byte
	holdEnd    bool // hold RFD after a byte that carries END
	rfdHeld    bool // waiting for release-RFD
	dacHeld    bool // waiting for release-DAC
	inFull     bool // dataIn not read yet
	sendEOI    bool // next byte out carries EOI
	boSignaled bool // byte-out already raised for the current empty output register

	queue   []busByte
	reading bool // controller is accepting data from the instrument
	rx      []byte
	rxDone  bool
}

// busByte is one byte the bus controller sources.
type busByte struct {
	b    byte
	atn  bool // interface command rather than data
	eoi  bool
	read bool // after this command, drop ATN and accept data
}

// Interrupt status 0 bits.
const (
	hpibINT0 = 1 << 7 // any unmasked status-0 event
	hpibINT1 = 1 << 6 // any unmasked status-1 event
	hpibBI   = 1 << 5 // byte in
	hpibBO   = 1 << 4 // byte out
	hpibEND  = 1 << 3 // EOI arrived with the byte
	hpibRLC  = 1 << 1 // remote/local change
	hpibMAC  = 1 << 0 // my address changed
)

// Interrupt status 1 bits.
const (
	hpibGET  = 1 << 7 // group execute trigger
	hpibDCAS = 1 << 3 // device clear
	hpibMA   = 1 << 2 // my address received
	hpibIFC  = 1 << 0 // interface clear
)

// Interface command bytes (sent with ATN true).
const (
	busGTL = 0x01
	busSDC = 0x04
	busGET = 0x08
	busDCL = 0x14
	busMLA = 0x20
	busUNL = 0x3F
	busMTA = 0x40
	busUNT = 0x5F
)

// NewHPIB9914 returns an idle, unaddressed chip.
func NewHPIB9914() *HPIB9914 { return &HPIB9914{} }

// Write queues a complete message for the instrument: address it to listen,
// send the bytes, and assert EOI on the last one.
func (h *HPIB9914) Write(msg []byte) {
	h.ren = true
	h.reading = false
	h.command(busUNT, busUNL, busMLA|h.addr)
	for i, b := range msg {
		h.queue = append(h.queue, busByte{b: b, eoi: i == len(msg)-1})
	}
	h.advance()
}

// StartRead addresses the instrument to talk and accepts data until EOI.
func (h *HPIB9914) StartRead() {
	h.rx, h.rxDone = nil, false
	h.command(busUNT, busUNL, busMTA|h.addr)
	h.queue[len(h.queue)-1].read = true
	h.advance()
}

// Clear sends a selected device clear.
func (h *HPIB9914) Clear() {
	h.command(busUNT, busUNL, busMLA|h.addr, busSDC)
	h.advance()
}

// GoToLocal returns the instrument to front-panel control.
func (h *HPIB9914) GoToLocal() {
	h.command(busUNT, busUNL, busMLA|h.addr, busGTL, busUNL)
	h.advance()
}

// Address is the instrument's bus address, once the firmware has set it.
func (h *HPIB9914) Address() byte { return h.addr }

// Abort gives up on a message or a read and releases the bus.
func (h *HPIB9914) Abort() {
	h.queue = nil
	h.command(busUNT, busUNL)
	h.advance()
}

// Received returns the bytes read since StartRead and whether EOI ended them.
func (h *HPIB9914) Received() ([]byte, bool) { return h.rx, h.rxDone }

// Pending reports how many controller bytes the instrument has not accepted.
func (h *HPIB9914) Pending() int { return len(h.queue) }

// IRQ reports the state of the chip's interrupt output.
func (h *HPIB9914) IRQ() bool {
	return !h.reset && (h.is0&h.imr0&0x3F != 0 || h.is1&h.imr1 != 0)
}

func (h *HPIB9914) command(bs ...byte) {
	for _, b := range bs {
		h.queue = append(h.queue, busByte{b: b, atn: true})
	}
}

// advance runs the bus until the instrument has to act.
func (h *HPIB9914) advance() {
	for !h.reset && !h.dacHeld && len(h.queue) > 0 {
		next := h.queue[0]
		if !next.atn && h.listen && (h.rfdHeld || h.inFull) {
			break
		}
		h.queue = h.queue[1:]
		h.atn = next.atn
		if next.atn {
			h.reading = false
			h.interfaceCommand(next.b)
			if next.read {
				h.reading, h.atn = true, false
				h.boSignaled = false
			}
			continue
		}
		if h.listen {
			h.acceptData(next)
		}
	}
	// Active talker with an empty output register: ask for a byte.
	if !h.reset && !h.dacHeld && h.reading && h.talk && !h.boSignaled {
		h.is0 |= hpibBO
		h.boSignaled = true
	}
}

func (h *HPIB9914) acceptData(d busByte) {
	h.dataIn, h.inFull = d.b, true
	h.is0 |= hpibBI
	if d.eoi {
		h.is0 |= hpibEND
	}
	h.rfdHeld = h.holdAll || (h.holdEnd && d.eoi)
}

func (h *HPIB9914) interfaceCommand(b byte) {
	h.cmdIn = b
	switch {
	case b == busUNL:
		h.setAddressed(false, h.talk)
	case b == busUNT:
		h.setAddressed(h.listen, false)
	case b == busMLA|h.addr:
		h.setAddressed(true, false)
		if h.ren && !h.remote {
			h.remote = true
			h.is0 |= hpibRLC
		}
		h.raise1(hpibMA)
	case b == busMTA|h.addr:
		h.setAddressed(false, true)
		h.raise1(hpibMA)
	case b&0x60 == busMTA: // another device's talk address
		h.setAddressed(h.listen, false)
	case b == busDCL, b == busSDC && h.listen:
		h.raise1(hpibDCAS)
	case b == busGET && h.listen:
		h.raise1(hpibGET)
	case b == busGTL && h.listen && h.remote:
		h.remote = false
		h.is0 |= hpibRLC
	}
}

func (h *HPIB9914) setAddressed(listen, talk bool) {
	if h.listen != listen || h.talk != talk {
		h.listen, h.talk = listen, talk
		h.is0 |= hpibMAC
	}
}

// raise1 sets a status-1 event. An unmasked event also holds the command's
// handshake until the firmware releases it.
func (h *HPIB9914) raise1(bit byte) {
	h.is1 |= bit
	if h.imr1&bit != 0 {
		h.dacHeld = true
	}
}

// ReadReg handles a byte read at chip offset off (0x0-0xF).
func (h *HPIB9914) ReadReg(off uint32) byte {
	switch off {
	case 0x0:
		v := h.is0
		if h.is0&h.imr0&0x3F != 0 {
			v |= hpibINT0
		}
		if h.is1&h.imr1 != 0 {
			v |= hpibINT1
		}
		h.is0 = 0
		return v
	case 0x2:
		v := h.is1
		h.is1 = 0
		return v
	case 0x4:
		var v byte
		for _, f := range []struct {
			on  bool
			bit byte
		}{{h.remote, 0x80}, {h.atn, 0x20}, {h.listen, 0x04}, {h.talk, 0x02}} {
			if f.on {
				v |= f.bit
			}
		}
		return v
	case 0xC:
		return h.cmdIn
	case 0xE:
		h.inFull = false
		h.is0 &^= hpibBI
		v := h.dataIn
		h.advance()
		return v
	}
	return 0
}

// WriteReg handles a byte write at chip offset off (0x0-0xF).
func (h *HPIB9914) WriteReg(off uint32, v byte) {
	switch off {
	case 0x0:
		h.imr0 = v
	case 0x2:
		h.imr1 = v
	case 0x6:
		h.auxCommand(v)
	case 0x8:
		h.addr = v & 0x1F
	case 0xE:
		h.is0 &^= hpibBO
		if !h.reading || !h.talk {
			return
		}
		h.rx = append(h.rx, v)
		h.boSignaled = false
		if h.sendEOI {
			h.sendEOI, h.reading, h.rxDone = false, false, true
			h.atn = true
		}
	}
	h.advance()
}

func (h *HPIB9914) auxCommand(v byte) {
	set := v&0x80 != 0
	switch v & 0x1F {
	case 0x00: // software reset
		h.reset = set
		if set {
			h.is0, h.is1 = 0, 0
			h.listen, h.talk, h.remote = false, false, false
			h.rfdHeld, h.dacHeld, h.inFull = false, false, false
			h.sendEOI, h.boSignaled = false, false
		}
	case 0x01:
		h.dacHeld = false
	case 0x02:
		h.rfdHeld = false
	case 0x03:
		h.holdAll = set
	case 0x04:
		h.holdEnd = set
	case 0x07: // return to local
		if h.remote {
			h.remote = false
			h.is0 |= hpibRLC
		}
	case 0x08:
		h.sendEOI = true
	}
}
