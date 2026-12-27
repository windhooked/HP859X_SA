package sdr

import "testing"

func TestPageText(t *testing.T) {
	// The lowest bit of each digit comes first. 0011 is a space.
	if got := pageText([]uint32{0x84C2A, 0x33333}, 0); got != "12345" {
		t.Errorf("%q", got)
	}
	if got := pageText([]uint32{unreadable}, 0); got != "?????" {
		t.Errorf("%q", got)
	}
	if got := pageText([]uint32{unreadable, unreadable}, 3); got != "?????" {
		t.Errorf("%q", got)
	}
}

func TestCorrect(t *testing.T) {
	for _, w := range []uint32{pagerSync, pagerIdle} { // both have the usual check bits
		if got, ok := correct(w); !ok || got != w {
			t.Errorf("%x is not right as it is", w)
		}
		for i := range 32 {
			if got, ok := correct(w ^ 1<<i); !ok || got != w {
				t.Errorf("bit %d of %x is not repaired", i, w)
			}
		}
		if _, ok := correct(w ^ 0b101<<9); ok {
			t.Errorf("two wrong bits of %x pass", w)
		}
	}
}

// Noise has no messages.
func TestPagerNoise(t *testing.T) {
	g := digital(BPSK, 9600)
	g.noiseDB = 40
	p := NewPager(240_000, 0)
	if got := p.Add(g.make(240_000, 5)); got != nil {
		t.Errorf("%+v", got)
	}
}
