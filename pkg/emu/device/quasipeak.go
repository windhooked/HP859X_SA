package device

import "math"

// QuasiPeakCard models the quasi-peak detector (Option 103) at 0xFFF760 (data)
// and 0xFFF762 (register select, active low). The driver is at ROM
// 0x30E00-0x30FC4. The card's demodulator and audio registers are latched but
// have no effect.
type QuasiPeakCard struct {
	sel  uint16
	regs [5]uint16
	v    float64 // detector capacitor voltage
}

const (
	qpControl = 0
	qpTiming  = 2

	qpPathMask     = 0x1C
	qpPathDetector = 0x0C
	qpGain         = 0x1000 // ten times the voltage
	qpBandA        = 0x2000 // 200 Hz bandwidth
	qpBandB        = 0x4000 // 9 kHz bandwidth
)

func (c *QuasiPeakCard) writeSelect(v uint16) { c.sel = v }

func (c *QuasiPeakCard) writeData(v uint16) {
	if i := activeLowIndex(c.sel, len(c.regs)); i >= 0 {
		c.regs[i] = v
	}
}

// On reports whether the video passes through the quasi-peak detector.
func (c *QuasiPeakCard) On() bool { return c.regs[qpControl]&qpPathMask == qpPathDetector }

// TimeConstants returns the CISPR 16 charge and discharge times for the
// selected band, in seconds.
func (c *QuasiPeakCard) TimeConstants() (charge, discharge float64) {
	switch {
	case c.regs[qpTiming]&qpBandA != 0:
		return 45e-3, 500e-3
	case c.regs[qpTiming]&qpBandB != 0:
		return 1e-3, 160e-3
	}
	return 1e-3, 550e-3
}

// reset discharges the detector.
func (c *QuasiPeakCard) reset() { c.v = 0 }

// Detect applies an input level for dt seconds and returns the detected level,
// both in dBm.
func (c *QuasiPeakCard) Detect(dBm, dt float64) float64 {
	in := math.Pow(10, dBm/20)
	charge, tau := c.TimeConstants()
	if in > c.v {
		tau = charge
	}
	c.v += (in - c.v) * (1 - math.Exp(-dt/tau))
	out := 20 * math.Log10(math.Max(c.v, 1e-15))
	if c.regs[qpTiming]&qpGain != 0 {
		out += 20
	}
	return out
}
