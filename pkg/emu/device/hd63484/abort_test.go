package hd63484

import "testing"

// A device clear stops the firmware in the middle of a command. It then sets the
// abort bit, after which the chip must take the next word as a command.
func TestAbortDropsHalfACommand(t *testing.T) {
	c := New()
	c.WriteCmd(0)
	c.WriteData(cmdWPTN) // announces 10 words of pattern, of which none follow
	c.WriteData(10)
	c.readQ = append(c.readQ, 1)
	c.WriteCmd(0x02)
	c.WriteData(0x8100)
	c.WriteCmd(0x02)
	c.WriteData(0x0180)
	if len(c.readQ) != 0 {
		t.Error("the read FIFO is not empty")
	}
	c.WriteCmd(0)
	c.WriteData(cmdWPRBase | 0x0C)
	c.WriteData(0x4003)
	if got := c.readRegister(0x0C); got != 0x4003 {
		t.Errorf("parameter register is %#x after an abort", got)
	}
}
