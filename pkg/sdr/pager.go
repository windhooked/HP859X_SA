package sdr

import (
	"math"
	"math/bits"
	"math/cmplx"
	"strings"
)

// PagerWidthHz is the width of a pager channel.
const PagerWidthHz = 16e3

const pagerRate = 48000 // samples per second that the bits are found in

// pagerBitRates are those of the POCSAG protocol.
var pagerBitRates = []float64{512, 1200, 2400}

// Page is a message to a pager.
type Page struct {
	Address  uint32 `json:"address"`
	Function int    `json:"function"` // 0 to 3
	BitRate  int    `json:"bitRate"`
	Text     string `json:"text"` // empty for a tone only
}

// Pager decodes POCSAG messages in a stream of samples.
type Pager struct {
	offset  float64
	rate    int
	tune    oscillator
	stages  []*fir
	last    complex64
	readers []*pageReader
}

// NewPager returns a decoder for the channel at offset in samples at rate, one of Rates.
func NewPager(rate int, offset float64) *Pager {
	p := &Pager{offset: offset, rate: rate, stages: decimator(rate, pagerRate, PagerWidthHz/2)}
	for _, r := range pagerBitRates {
		p.readers = append(p.readers, newPageReader(r))
	}
	return p
}

// Add takes samples, which it changes, and returns the messages that ended in them.
func (p *Pager) Add(x []complex64) []Page {
	p.tune.shift(x, -p.offset, p.rate)
	for _, s := range p.stages {
		x = s.run(x)
	}
	var found []Page
	for _, v := range x {
		turn := cmplx.Phase(complex128(v) * cmplx.Conj(complex128(p.last)))
		p.last = v
		for _, r := range p.readers {
			found = append(found, r.add(turn)...)
		}
	}
	return found
}

const (
	pagerSync = 0x7CD215D8
	pagerIdle = 0x7A89C197
	// batch is how many words follow each sync word.
	batch = 16
	// levelBits is for how many bits the highest and lowest frequency count.
	levelBits = 12
)

// pageReader finds the messages of one bit rate.
type pageReader struct {
	bitRate float64
	window  []float64 // the last half bit
	at      int
	sum     float64
	high    float64
	low     float64
	forget  float64

	place float64 // in the bit, from 0 to 1
	was   bool

	word    uint32
	flip    uint32 // all ones if 1 and 0 are exchanged
	bits    int    // of the present word; -1 while looking for a sync word
	words   int    // since the sync word
	page    *Page
	content []uint32 // the message so far, 20 bits in each
}

func newPageReader(bitRate float64) *pageReader {
	each := pagerRate / bitRate
	return &pageReader{bitRate: bitRate, window: make([]float64, int(each/2)), forget: math.Exp(-1 / (each * levelBits)), bits: -1}
}

// add takes one sample of the frequency.
func (r *pageReader) add(v float64) []Page {
	r.sum += v - r.window[r.at]
	r.window[r.at] = v
	if r.at++; r.at == len(r.window) {
		r.at, r.sum = 0, 0
		for _, w := range r.window {
			r.sum += w // without the rounding errors so far
		}
	}
	f := r.sum / float64(len(r.window))
	// What lies in the middle between the highest and lowest frequency is the limit.
	middle := (r.high + r.low) / 2
	r.high = max(f, middle+(r.high-middle)*r.forget)
	r.low = min(f, middle+(r.low-middle)*r.forget)
	is := f > (r.high+r.low)/2

	step := r.bitRate / pagerRate
	r.place += step
	if is != r.was {
		// A change should be at the edge between bits: move there slowly.
		r.was = is
		away := r.place - math.Round(r.place)
		r.place -= 0.15 * away
	}
	if before := r.place - step; !(before < 0.5 && r.place >= 0.5) {
		if r.place >= 1 {
			r.place--
		}
		return nil
	}
	bit := uint32(0)
	if !is { // the lower frequency is a 1
		bit = 1
	}
	return r.bit(bit)
}

func (r *pageReader) bit(b uint32) []Page {
	r.word = r.word<<1 | b
	if r.bits < 0 {
		r.sync()
		return nil
	}
	if r.bits++; r.bits < 32 {
		return nil
	}
	r.bits = 0
	if r.words == batch {
		if r.sync(); r.bits < 0 {
			return r.finish()
		}
		return nil
	}
	r.words++
	return r.take(r.word ^ r.flip)
}

// sync begins a batch if the last 32 bits are a sync word.
func (r *pageReader) sync() {
	const wrong = 1 // more would find messages in noise
	r.bits, r.words = -1, 0
	switch d := bits.OnesCount32(r.word ^ pagerSync); {
	case d <= wrong:
		r.bits, r.flip = 0, 0
	case d >= 32-wrong:
		r.bits, r.flip = 0, math.MaxUint32
	}
}

// take handles a word of a batch and returns the message that it ends.
func (r *pageReader) take(w uint32) []Page {
	w, ok := correct(w)
	switch {
	case !ok:
		if r.page != nil {
			r.content = append(r.content, unreadable)
		}
		return nil
	case w == pagerIdle:
		return r.finish()
	case w>>31 == 1:
		if r.page != nil {
			r.content = append(r.content, w>>11&0xFFFFF)
		}
		return nil
	}
	done := r.finish()
	frame := uint32(r.words-1) / 2
	r.page = &Page{Address: w>>13&0x3FFFF<<3 | frame, Function: int(w >> 11 & 3), BitRate: int(r.bitRate)}
	return done
}

// unreadable stands for a word with too many errors.
const unreadable = math.MaxUint32

func (r *pageReader) finish() []Page {
	if r.page == nil {
		return nil
	}
	p := *r.page
	p.Text = pageText(r.content, p.Function)
	r.page, r.content = nil, nil
	return []Page{p}
}

// pageText reads digits for function 0 and letters for the others, as is usual.
func pageText(words []uint32, function int) string {
	var out strings.Builder
	if function == 0 {
		for _, w := range words {
			for k := 16; k >= 0; k -= 4 {
				if w == unreadable {
					out.WriteByte('?')
					continue
				}
				out.WriteByte("0123456789*U -)("[bits.Reverse8(uint8(w>>k&0xF))>>4])
			}
		}
		return strings.TrimRight(out.String(), " ")
	}
	value, size, bad := uint8(0), 0, false
	for _, w := range words {
		for k := 19; k >= 0; k-- {
			value, bad = value>>1|uint8(w>>k&1)<<6, bad || w == unreadable
			if size++; size < 7 {
				continue
			}
			switch {
			case bad:
				out.WriteByte('?')
			case value >= ' ' && value < 0x7F:
				out.WriteByte(value)
			case value == '\n' || value == '\r' || value == '\t':
				out.WriteByte(' ')
			}
			value, size, bad = 0, 0, false
		}
	}
	return strings.TrimSpace(out.String())
}

// correct repairs a word with one wrong bit, and reports whether it is right then.
func correct(w uint32) (uint32, bool) {
	if checks(w) {
		return w, true
	}
	for i := range 32 {
		if v := w ^ 1<<i; checks(v) {
			return v, true
		}
	}
	return w, false
}

// checks reports whether the check bits of a word fit.
func checks(w uint32) bool {
	rest := w
	for i := 31; i > 10; i-- {
		if rest>>i&1 != 0 {
			rest ^= 0x769 << (i - 10)
		}
	}
	return rest>>1&0x3FF == 0 && bits.OnesCount32(w)%2 == 0
}
