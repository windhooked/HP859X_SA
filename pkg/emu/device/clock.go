package device

import (
	"time"

	"github.com/windhooked/HP859X_SA/pkg/emu/bus"
)

// The clock chip is at 0xEF4000 (PAL select LRTC).
const (
	ClockBase = uint32(0xEF4000)
	ClockSize = uint32(0x000020)
)

const clockStatusReg = 0x1B

// defaultTime is the time at power-up, the Rev L build date. It is fixed so that
// screens are repeatable; SetTime changes it.
var defaultTime = time.Date(1998, time.June, 15, 12, 0, 0, 0, time.UTC)

// Clock models the battery-backed clock, an OKI MSM6242-class chip. Twelve
// registers at odd offsets 0x01 to 0x17 hold one BCD digit each, units before
// tens: second, minute, hour, day, month, year. The firmware reads them at ROM
// 0x59D2A and 0x59E2C, and sets bit 0 and then waits for bit 1 of register 0x1B
// to clear before it does (ROM 0x59998).
//
// The time does not advance.
type Clock struct {
	regs [ClockSize]byte
	now  time.Time
}

// NewClock returns a clock at the default time.
func NewClock() *Clock { return &Clock{now: defaultTime} }

// SetTime sets the time the clock reports.
func (c *Clock) SetTime(t time.Time) { c.now = t }

func (c *Clock) Read(addr uint32, sz bus.Size) uint32 {
	addr &= ClockSize - 1
	switch {
	case addr == clockStatusReg:
		return uint32(c.regs[addr]) &^ 0x02 // never busy
	case addr <= 0x17 && addr&1 == 1:
		t := c.now
		n := [6]int{t.Second(), t.Minute(), t.Hour(), t.Day(), int(t.Month()), t.Year() % 100}[addr>>2]
		if addr&2 != 0 {
			return uint32(n / 10)
		}
		return uint32(n % 10)
	}
	return uint32(c.regs[addr])
}

func (c *Clock) Write(addr uint32, sz bus.Size, val uint32) {
	c.regs[addr&(ClockSize-1)] = byte(val)
}
