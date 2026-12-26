package device

import "math"

// PulseTrain is a repetitive logic signal: high for Width seconds from the
// start of each Period.
type PulseTrain struct {
	Period, Width float64
}

// GateCard models the time gate (Option 105) at 0xFFF76C (data) and 0xFFF76E
// (register select, active low). It passes the video to the detector only while
// the gate is open. The driver is at ROM 0x2FB64-0x2FEC6.
type GateCard struct {
	// Input is the signal on the GATE TRIGGER INPUT connector. Nil means
	// nothing is connected, which reads as low.
	Input *PulseTrain

	sel     uint16
	control uint16
	delay   uint16 // microseconds
	length  uint16 // microseconds
}

const (
	gateBypass   = 0x01 // gate off: video always passes
	gateLevel    = 0x02 // follow the input level instead of its edges
	gateNegative = 0x20 // use the falling edge or the low level
)

func newGateCard() *GateCard { return &GateCard{sel: 0xF, control: gateBypass} }

func (g *GateCard) writeSelect(v uint16) { g.sel = v }

func (g *GateCard) writeData(v uint16) {
	switch g.sel & 0xF {
	case 0xE:
		g.control = v
	case 0xD:
		g.delay = v
	case 0xB:
		g.length = v
	}
}

// On reports whether gating is enabled.
func (g *GateCard) On() bool { return g.control&gateBypass == 0 }

// Delay and Length return the programmed gate timing in seconds.
func (g *GateCard) Delay() float64  { return float64(g.delay) * 1e-6 }
func (g *GateCard) Length() float64 { return float64(g.length) * 1e-6 }

// OpenDuring reports whether the gate is open at any time from t0 to t1, in
// seconds from a rising edge of the input.
func (g *GateCard) OpenDuring(t0, t1 float64) bool {
	if !g.On() {
		return true
	}
	negative := g.control&gateNegative != 0
	level := g.control&gateLevel != 0
	in := g.Input
	if in == nil || in.Period <= 0 {
		return level && negative
	}
	// Each period the gate opens at start for length.
	start, length := 0.0, in.Width
	if negative {
		start, length = in.Width, in.Period-in.Width
	}
	if !level {
		start, length = start+g.Delay(), g.Length()
	}
	if length <= 0 {
		return false
	}
	// The last opening that begins by t1 is the one that can still be open.
	k := math.Floor((t1 - start) / in.Period)
	return start+k*in.Period+length > t0
}
