package device

import "math"

// regRamp is the DAC that sets the sweep ramp's speed, and bits 6 and 9 of
// 0xFFF716 its range. A speed of 0 holds the ramp where it is. The firmware works
// the setting out from the sweep time at ROM 0x9304.
const regRamp = 0x70A

// rampSeconds returns DAC setting times sweep time for a full ramp in each range.
// They are the values that the firmware assumes before CAL FREQ measures them.
func rampSeconds(sweep int) float64 {
	switch sweep & rampRange {
	case rampRange: // under 0.3 s
		return 51.9
	case 0: // from 6 s
		return 20725
	}
	return 1032
}

// Signals on the A7 board's monitor line, in bits 11-13 of 0xFFF716.
const (
	monitorFMSpan   = 2
	monitorMainSpan = 3
	monitorRamp     = 4
)

// monitorHeight returns how high the signal on the monitor line shows. The ramp
// goes from -10 V at the bottom of the screen to +10 V at the top. The outputs of
// the span dividers fall instead, by more the wider the span.
func (m *HP8593AMMIO) monitorHeight(point int) float64 {
	const middle = 0.5
	s, sweep := m.Sweep, m.reg(regSweep)
	full := float64(m.reg(regRamp)) * s.SweepTime() / rampSeconds(sweep)
	ramp := full*float64(point)/float64(s.Points-1) - middle
	t := m.tuning()
	mainRange, fmRange := t.SpanRange>>2&3, t.SpanRange&3
	divided := func(steps int) float64 {
		return middle - ramp*float64(t.SpanDAC)/4096*math.Pow10(steps-3)
	}
	switch sweep >> 11 & 7 {
	case monitorRamp:
		return middle + ramp
	case monitorMainSpan:
		if mainRange != 0 {
			return divided(mainRange)
		}
	case monitorFMSpan:
		if mainRange == 0 {
			return divided(fmRange)
		}
	}
	return middle
}
