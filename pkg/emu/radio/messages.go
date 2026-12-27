package radio

import (
	"math"
	"math/bits"
	"strings"
)

// This file makes the messages of some well-known transmitters, for Burst.

// Aircraft is one that reports itself at 1090 MHz (ADS-B).
type Aircraft struct {
	Address      uint32 // 24 bits
	Flight       string
	Lat, Lon     float64 // degrees
	AltitudeFeet float64
	Knots        float64
	TrackDegrees float64
	ClimbFeetMin float64
}

// after returns the aircraft some time later.
func (a Aircraft) after(s float64) Aircraft {
	sin, cos := math.Sincos(a.TrackDegrees * math.Pi / 180)
	miles := a.Knots * s / 3600
	a.Lat += miles * cos / 60
	a.Lon += miles * sin / 60 / math.Cos(a.Lat*math.Pi/180)
	a.AltitudeFeet += a.ClimbFeetMin * s / 60
	return a
}

const (
	adsbChipRate = 2e6
	adsbEvery    = 0.1 // seconds, about
)

// ADSB returns the transmitter of an aircraft. It is where a says at the start, and
// comes back there after lap seconds.
func ADSB(a Aircraft, lap float64) *Burst {
	// Each has its own pace, so that they do not always talk at the same time.
	// The odd part moves the pulses against the receiver's samples.
	every := adsbEvery + float64(a.Address%16)*0.7e-3 + 0.13e-6
	return &Burst{ChipRate: adsbChipRate, Every: every, Chips: func(n int64) []byte {
		now := a.after(math.Mod(float64(n)*every, lap))
		var data uint64 // 56 bits
		switch n % 5 {
		case 0:
			data = now.identity()
		case 1, 3:
			data = now.position(n%5 == 3)
		default:
			data = now.velocity()
		}
		return adsbChips(a.Address, data)
	}}
}

func (a Aircraft) identity() uint64 {
	const letters = "#ABCDEFGHIJKLMNOPQRSTUVWXYZ##### ###############0123456789######"
	v := uint64(4<<3 | 3) // an airliner
	for i := range 8 {
		c := byte(' ')
		if i < len(a.Flight) {
			c = a.Flight[i]
		}
		v = v<<6 | uint64(max(strings.IndexByte(letters, c), 0))
	}
	return v
}

// position reports the place in the compact form, of which two kinds alternate.
func (a Aircraft) position(odd bool) uint64 {
	i, flag := 0.0, uint64(0)
	if odd {
		i, flag = 1, 1
	}
	part := func(v, zone float64) uint64 {
		return uint64(math.Floor(1<<17*mod(v, zone)/zone+0.5)) & (1<<17 - 1)
	}
	dLat := 360 / (60 - i)
	y := part(a.Lat, dLat)
	lat := dLat * (float64(y)/(1<<17) + math.Floor(a.Lat/dLat))
	x := part(a.Lon, 360/max(zones(lat)-i, 1))
	height := uint64(math.Round((a.AltitudeFeet + 1000) / 25))
	height = height>>4<<5 | 1<<4 | height&15
	return 11<<51 | height<<36 | flag<<34 | y<<17 | x
}

func mod(v, m float64) float64 { return v - m*math.Floor(v/m) }

// zones returns how many longitude zones there are at a latitude.
func zones(lat float64) float64 {
	lat = math.Abs(lat)
	switch {
	case lat < 1e-9:
		return 59
	case lat > 87:
		return 1
	}
	c := math.Cos(lat * math.Pi / 180)
	return math.Floor(2 * math.Pi / math.Acos(1-(1-math.Cos(math.Pi/30))/(c*c)))
}

func (a Aircraft) velocity() uint64 {
	sin, cos := math.Sincos(a.TrackDegrees * math.Pi / 180)
	signed := func(v float64, size int) uint64 {
		sign := uint64(0)
		if v < 0 {
			sign, v = 1, -v
		}
		return sign<<size | uint64(math.Round(v)+1)
	}
	return 19<<51 | 1<<48 | signed(a.Knots*sin, 10)<<32 | signed(a.Knots*cos, 10)<<21 | signed(a.ClimbFeetMin/64, 9)<<10
}

// adsbChips returns a message as pulses, half a microsecond for each chip.
func adsbChips(address uint32, data uint64) []byte {
	message := make([]byte, 0, 14)
	message = append(message, 17<<3|5, byte(address>>16), byte(address>>8), byte(address))
	for i := 6; i >= 0; i-- {
		message = append(message, byte(data>>(8*i)))
	}
	crc := uint32(0)
	for _, b := range message {
		crc ^= uint32(b) << 16
		for range 8 {
			if crc <<= 1; crc&(1<<24) != 0 {
				crc ^= 0x1FFF409
			}
		}
	}
	message = append(message, byte(crc>>16), byte(crc>>8), byte(crc))
	chips := []byte{1, 0, 1, 0, 0, 0, 0, 1, 0, 1, 0, 0, 0, 0, 0, 0}
	for _, bit := range toBits(message) {
		chips = append(chips, bit, 1-bit)
	}
	return chips
}

// toBits returns bits as bytes, the highest first.
func toBits(b []byte) []byte {
	out := make([]byte, 0, 8*len(b))
	for _, v := range b {
		for i := 7; i >= 0; i-- {
			out = append(out, v>>i&1)
		}
	}
	return out
}

// OutdoorSensor returns a thermometer and hygrometer for 433.92 MHz that uses the
// protocol of Acurite's 592TXR. Its readings change slowly.
func OutdoorSensor(id uint16, every float64) *Burst {
	return &Burst{ChipRate: 5000, Every: every, Chips: func(n int64) []byte {
		slow := math.Sin(float64(n) / 20)
		raw := uint16(math.Round(10*(18.5+4*slow))) + 1000
		even := func(v byte) byte { return v | byte(bits.OnesCount8(v)&1)<<7 }
		message := []byte{
			0xC0 | byte(id>>8)&0x3F, byte(id), even(0x44), even(byte(55 - 10*slow)), even(byte(raw >> 7)), even(byte(raw & 0x7F)),
		}
		sum := byte(0)
		for _, v := range message {
			sum += v
		}
		var chips []byte
		for range 3 {
			for range 4 {
				chips = append(chips, 1, 1, 1, 0, 0, 0)
			}
			for _, bit := range toBits(append(message, sum)) {
				chips = append(chips, 1, bit, 0)
			}
		}
		return append(chips, 1, 0)
	}}
}

// IndoorSensor returns a thermometer and hygrometer for 868.3 MHz that uses the
// protocol of LaCrosse's TX29-IT.
func IndoorSensor(id byte, every float64) *Burst {
	return &Burst{ChipRate: 17241, DeviationHz: 30e3, Every: every, Chips: func(n int64) []byte {
		t := int(math.Round(10 * (40 + 21.5 + 1.5*math.Sin(float64(n)/15))))
		message := []byte{0x90 | id>>2&0xF, id<<6 | byte(t/100), byte(t/10%10<<4 | t%10), 45}
		crc := byte(0)
		for _, b := range message {
			crc ^= b
			for range 8 {
				if crc&0x80 != 0 {
					crc = crc<<1 ^ 0x31
				} else {
					crc <<= 1
				}
			}
		}
		return toBits(append([]byte{0xAA, 0xAA, 0xAA, 0x2D, 0xD4}, append(message, crc, 0)...))
	}}
}

// Page is a message to a pager.
type Page struct {
	Address uint32
	Text    string
}

// Pager returns a transmitter that sends pages in turn with the POCSAG protocol.
func Pager(bitRate, every float64, pages ...Page) *Burst {
	return &Burst{ChipRate: bitRate, DeviationHz: -4500, Every: every, Chips: func(n int64) []byte {
		return pocsag(pages[n%int64(len(pages))])
	}}
}

func pocsag(p Page) []byte {
	const sync, idle = 0x7CD215D8, 0x7A89C197
	words := make([]uint32, 2*(p.Address&7)) // the address says where to begin
	for i := range words {
		words[i] = idle
	}
	words = append(words, codeword(p.Address>>3<<2|3))
	// The text in 7 bits, lowest first, spread over words of 20 bits.
	value, size := uint32(0), 0
	add := func(bit uint32) {
		value, size = value<<1|bit, size+1
		if size == 20 {
			words = append(words, codeword(1<<20|value))
			value, size = 0, 0
		}
	}
	for i := range len(p.Text) {
		for k := range 7 {
			add(uint32(p.Text[i]) >> k & 1)
		}
	}
	for size > 0 {
		add(0)
	}
	words = append(words, idle)
	for len(words)%16 != 0 {
		words = append(words, idle)
	}
	out := make([]byte, 0, 576+33*len(words))
	for i := range 576 {
		out = append(out, byte(1-i%2))
	}
	for i, w := range words {
		if i%16 == 0 {
			out = appendWord(out, sync)
		}
		out = appendWord(out, w)
	}
	return out
}

func appendWord(out []byte, w uint32) []byte {
	return append(out, toBits([]byte{byte(w >> 24), byte(w >> 16), byte(w >> 8), byte(w)})...)
}

// codeword adds the check bits to 21 bits.
func codeword(v uint32) uint32 {
	w := v << 11
	rest := w
	for i := 31; i > 10; i-- {
		if rest>>i&1 != 0 {
			rest ^= 0x769 << (i - 10)
		}
	}
	w |= rest
	return w | uint32(bits.OnesCount32(w)&1)
}
