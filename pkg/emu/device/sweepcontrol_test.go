package device

import (
	"math"
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/bus"
)

func TestSweepStatusFollowsTheTrigger(t *testing.T) {
	m := NewHP8593AMMIO()
	occurred := false
	m.Triggered = func() bool { return occurred }
	status := func() uint32 { return m.Read(sweepStatusOffset, bus.Word) }

	if status() != sweepReading {
		t.Errorf("idle: status %#x", status())
	}
	m.Write(converterOffset, bus.Word, converterInterrupt)
	m.Write(sweepStatusOffset, bus.Word, sweepRun)
	if status()&sweepTriggered != 0 || m.ReadingsInterrupt() {
		t.Error("the sweep started before its trigger")
	}
	occurred = true
	if status()&sweepTriggered == 0 || !m.ReadingsInterrupt() {
		t.Error("the trigger did not start the sweep")
	}
	m.Write(converterOffset, bus.Word, 0)
	if m.ReadingsInterrupt() {
		t.Error("readings interrupt while the firmware has them turned off")
	}
	m.Write(converterOffset, bus.Word, converterInterrupt)
	m.Write(sweepStatusOffset, bus.Word, 0x0004) // stop
	if status()&sweepTriggered != 0 || m.ReadingsInterrupt() {
		t.Error("the sweep goes on after a stop")
	}
}

func TestReadingPeriod(t *testing.T) {
	m := NewHP8593AMMIO()
	set := func(n uint32) {
		m.Write(0x001, bus.Byte, n&0xFF)
		m.Write(0x001, bus.Byte, n>>8)
	}
	near := func(want float64) {
		t.Helper()
		if got := m.ReadingPeriod(); math.Abs(got-want) > 0.005*want {
			t.Errorf("period %.3g s, want %.3g", got, want)
		}
	}
	m.Write(0x007, bus.Byte, 0x36) // counter 0, low byte then high, square wave
	set(369)
	near(20e-3 / 401)
	set(460) // without a new control word, as ROM 0x171F6 does
	near(1.0 / 401 / 40)
	set(0)
	near(65536 / readingClockHz)
}
