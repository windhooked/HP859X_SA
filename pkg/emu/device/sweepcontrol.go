package device

// Sweep hardware, as the firmware uses it for each sweep:
//
//  1. It writes "run" to 0xFFF300 and waits for the trigger (ROM 0x188B6).
//  2. Then it selects the IRQ6 handler, restarts the reading timer, starts the
//     ramp and lets the readings interrupt (ROM 0x18A8C, 0x171F6).
//  3. When the trace is full, the handler turns the interrupts off and writes
//     "stop" (ROM 0x40C2).
const (
	sweepStatusOffset = 0x300

	sweepRun       = 0x0008 // written: arm the trigger; clear to stop
	sweepTriggered = 0x0800 // read: triggered, sweep in progress
	sweepReading   = 0x1000 // read: a reading is ready

	converterOffset    = 0x200
	converterInterrupt = 0x2000 // written: each reading raises IRQ6
)

// readingClockHz drives the timer that starts each reading. The firmware's
// divisors fit it within 0.4 % at every sweep time.
const readingClockHz = 7.3728e6

// SweepTriggered reports whether the firmware has asked for a sweep and its
// trigger has occurred.
func (m *HP8593AMMIO) SweepTriggered() bool {
	return m.sweepControl&sweepRun != 0 && (m.Triggered == nil || m.Triggered())
}

// ReadingsInterrupt reports whether readings raise IRQ6 now.
func (m *HP8593AMMIO) ReadingsInterrupt() bool {
	return m.Sweep.adcInput&converterInterrupt != 0 && m.SweepTriggered()
}

// ReadingPeriod returns the time between readings, in seconds.
func (m *HP8593AMMIO) ReadingPeriod() float64 {
	n := int(m.readingTimer.counters[0].reload)
	if n == 0 {
		n = 1 << 16
	}
	return float64(n) / readingClockHz
}

// sweepStatus returns the word at 0xFFF300, which also carries the front-panel
// knob. The converter always has a reading.
func (m *HP8593AMMIO) sweepStatus() uint32 {
	v := uint32(m.sweepControl)&^(knobMoved|knobUp) | sweepReading | m.Panel.knobStatus()
	if m.SweepTriggered() {
		v |= sweepTriggered
	}
	return v
}
