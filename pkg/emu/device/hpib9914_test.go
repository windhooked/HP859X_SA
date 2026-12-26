package device

import "testing"

// newTestHPIB returns a chip programmed the way the firmware does it: hold off
// after every data byte, interrupt masks 0x3F/0xED, address 18.
func newTestHPIB() *HPIB9914 {
	h := NewHPIB9914()
	h.WriteReg(0x6, 0x80) // software reset on
	h.WriteReg(0x6, 0x83) // hold off on all data
	h.WriteReg(0x8, 18)
	h.WriteReg(0x0, 0x3F)
	h.WriteReg(0x2, 0xED)
	h.WriteReg(0x6, 0x00) // software reset off
	return h
}

func TestHPIB9914Listen(t *testing.T) {
	h := newTestHPIB()
	h.Write([]byte("A;"))
	if !h.IRQ() {
		t.Fatal("no interrupt on my-listen-address")
	}
	if s := h.ReadReg(0x0); s&hpibINT1 == 0 {
		t.Fatalf("status 0 = %#x, want INT1", s)
	}
	if s := h.ReadReg(0x2); s&hpibMA == 0 {
		t.Fatalf("status 1 = %#x, want MA", s)
	}
	if s := h.ReadReg(0x4); s != 0x80|0x20|0x04 {
		t.Fatalf("address status = %#x, want remote, ATN, listener", s)
	}
	if h.Pending() != 2 {
		t.Fatal("data moved before the address handshake was released")
	}

	h.WriteReg(0x6, 0x01) // release DAC
	if s := h.ReadReg(0x0); s&hpibBI == 0 || s&hpibEND != 0 {
		t.Fatalf("first byte: status 0 = %#x, want BI without END", s)
	}
	if b := h.ReadReg(0xE); b != 'A' {
		t.Fatalf("data in = %q", b)
	}
	if h.Pending() != 1 {
		t.Fatal("second byte moved before RFD was released")
	}
	h.WriteReg(0x6, 0x02) // release RFD
	if s := h.ReadReg(0x0); s&(hpibBI|hpibEND) != hpibBI|hpibEND {
		t.Fatalf("last byte: status 0 = %#x, want BI and END", s)
	}
	if b := h.ReadReg(0xE); b != ';' || h.Pending() != 0 {
		t.Fatalf("data in = %q, pending %d", b, h.Pending())
	}
}

func TestHPIB9914Talk(t *testing.T) {
	h := newTestHPIB()
	h.StartRead()
	if s := h.ReadReg(0x0); s&hpibBO != 0 {
		t.Fatal("byte-out raised before the address handshake was released")
	}
	h.ReadReg(0x2)
	h.WriteReg(0x6, 0x01)
	for i, b := range []byte("OK") {
		if s := h.ReadReg(0x0); s&hpibBO == 0 {
			t.Fatalf("byte %d: status 0 = %#x, want BO", i, s)
		}
		if b == 'K' {
			h.WriteReg(0x6, 0x08) // EOI with the next byte
		}
		h.WriteReg(0xE, b)
	}
	if r, done := h.Received(); string(r) != "OK" || !done {
		t.Fatalf("received %q, done %v", r, done)
	}
	if s := h.ReadReg(0x0); s&hpibBO != 0 {
		t.Fatal("byte-out raised after EOI")
	}
}

func TestHPIB9914DeviceClear(t *testing.T) {
	h := newTestHPIB()
	h.Clear()
	h.ReadReg(0x2)
	h.WriteReg(0x6, 0x01) // accept the listen address
	if s := h.ReadReg(0x2); s&hpibDCAS == 0 {
		t.Fatalf("status 1 = %#x, want DCAS", s)
	}
}

func TestHPIB9914IgnoresDataUnlessTalking(t *testing.T) {
	h := newTestHPIB()
	h.WriteReg(0xE, 'x')
	if r, _ := h.Received(); len(r) != 0 {
		t.Fatalf("received %q from an unaddressed instrument", r)
	}
}
