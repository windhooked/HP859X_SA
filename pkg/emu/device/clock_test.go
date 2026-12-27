package device

import (
	"testing"
	"time"

	"github.com/windhooked/HP859X_SA/pkg/emu/bus"
)

func TestClock(t *testing.T) {
	c := NewClock()
	c.SetTime(time.Date(2026, time.November, 21, 14, 37, 9, 0, time.UTC))
	// Second, minute, hour, day, month, year; units before tens.
	want := []uint32{9, 0, 7, 3, 4, 1, 1, 2, 1, 1, 6, 2}
	for i, w := range want {
		if got := c.Read(ClockBase+uint32(2*i+1), bus.Byte); got != w {
			t.Errorf("register %#02x = %d, want %d", 2*i+1, got, w)
		}
	}
	for _, v := range []uint32{0x04, 0x05, 0x07} {
		c.Write(ClockBase+clockStatusReg, bus.Byte, v)
		if got := c.Read(ClockBase+clockStatusReg, bus.Byte); got&0x02 != 0 {
			t.Errorf("busy after writing %#02x", v)
		}
	}
}
