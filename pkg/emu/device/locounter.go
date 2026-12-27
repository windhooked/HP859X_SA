package device

import "math"

// loCounter models the counter-lock circuit: a sampler mixes the first LO with a
// harmonic of a programmable oscillator, and an 8254 timer counts the difference
// frequency. The firmware corrects its tuning from the count (ROM 0x23E56), and
// reads it at ROM 0x227F2-0x22B8A.
//
// The timer is behind A7 registers 2 (write) and 3 (read), addressed by bits
// 13-14 of the select word. Counter 0 times the gate, which a write to register 4
// starts. Counters 1 and 2 are cascaded and count down.
type loCounter struct {
	timer8254
	residue uint16 // pulses left over in the prescaler, 0-15
}

// timer8254 is the register side of an Intel 8254 timer.
type timer8254 struct {
	counters [3]timerChannel
}

type timerChannel struct {
	mode     uint8
	reload   uint16
	count    uint16
	notReady bool // null count: no count has been loaded from the reload value
	highByte bool // the next byte is the high one
	latched  bool // the next read returns the status byte
}

const (
	timerControl  = 3 // address of the control word
	timerReadBack = 0xC0
	timerNoStatus = 0x10
	timerNull     = 0x40
	timerOut      = 0x80
)

func (c *timer8254) write(addr int, v uint8) {
	if addr != timerControl {
		ch := &c.counters[addr]
		if ch.highByte {
			ch.reload = ch.reload&0x00FF | uint16(v)<<8
		} else {
			ch.reload = ch.reload&0xFF00 | uint16(v)
		}
		ch.highByte = !ch.highByte
		ch.notReady = true
		return
	}
	if v&timerReadBack == timerReadBack {
		for i := range c.counters {
			if v&timerNoStatus == 0 && v>>(i+1)&1 != 0 {
				c.counters[i].latched = true
			}
		}
		return
	}
	c.counters[v>>6] = timerChannel{mode: v & 0x3F, notReady: true}
}

func (c *timer8254) read(addr int) uint8 {
	if addr == timerControl {
		return 0
	}
	ch := &c.counters[addr]
	if ch.latched {
		ch.latched = false
		status := timerOut | ch.mode
		if ch.notReady {
			status |= timerNull
		}
		return status
	}
	ch.highByte = !ch.highByte
	if ch.highByte {
		return uint8(ch.count)
	}
	return uint8(ch.count >> 8)
}

// The gate lasts one period of gateHz for each count.
const gateHz = 7.5e6 / 256

// What a prescaler divides the counted signal by. In fine mode every pulse is
// counted, the low four bits separately.
const (
	fineCount      = 0
	ifPrescale     = 4
	coarsePrescale = 10
)

// gate counts a signal of hz for as long as counter 0 is set to.
func (c *loCounter) gate(hz, prescale float64) {
	gate := &c.counters[0]
	gate.notReady = false
	pulses := hz * float64(gate.reload) / gateHz
	c.residue = 0
	var n uint32
	if prescale == fineCount {
		total := uint32(math.Round(pulses))
		n, c.residue = total>>4, uint16(total&0xF)
	} else {
		n = uint32(math.Round(pulses / prescale))
	}
	if n == 0 {
		return
	}
	// The first pulse loads a counter; each one after that counts down.
	low, high := &c.counters[1], &c.counters[2]
	low.notReady = false
	low.count = low.reload - uint16(n-1)
	if wraps := (n - 1) >> 16; wraps > 0 {
		high.notReady = false
		high.count = high.reload - uint16(wraps-1)
	}
}

// Sampling oscillator: 300 MHz less 150 kHz for each count of the divider chain.
const (
	samplerTopHz   = 300e6
	samplerStepHz  = 150e3
	samplerModulus = 3
)

// samplerIFHz returns the difference between the LO and the nearest harmonic of
// the sampling oscillator, which the divider chain sets.
func samplerIFHz(loHz float64, remainder, quotient uint16) float64 {
	osc := samplerTopHz - samplerStepHz*(float64(quotient)*samplerModulus+float64(remainder))
	return math.Abs(math.Remainder(loHz, osc))
}
