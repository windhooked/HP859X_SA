package orbit

import (
	"fmt"
	"time"
)

// Transmitter is a signal that a satellite sends.
type Transmitter struct {
	Hz   float64 `json:"hz"`
	Mode string  `json:"mode"` // as SatNOGS DB calls it
	Baud float64 `json:"baud,omitempty"`
	Text string  `json:"text"`
}

// Satellite is an orbit and what is sent from it.
type Satellite struct {
	Elements
	Transmitters []Transmitter `json:"transmitters"`
}

// TestStation is where the test satellites fly over.
var TestStation = Station{}

// TestSatellites returns satellites that do not exist, for the emulator. They follow
// each other above the equator, 800 km high, so that TestStation always sees one.
func TestSatellites() []Satellite {
	sent := []Transmitter{
		{145.9e6, "FM", 0, "A tune"},
		{137.9e6, "QPSK", 72e3, "Data, 72 ksym/s"},
		{435.6e6, "USB", 0, "A tune"},
		{436.5e6, "BPSK", 9600, "Data, 9600 sym/s"},
		{145.96e6, "FM", 0, "A tune"},
		{137.62e6, "QPSK", 72e3, "Data, 72 ksym/s"},
		{435.7e6, "USB", 0, "A tune"},
		{437.5e6, "BPSK", 9600, "Data, 9600 sym/s"},
	}
	out := make([]Satellite, len(sent))
	for i, t := range sent {
		out[i] = Satellite{Transmitters: []Transmitter{t}, Elements: Elements{
			Name: fmt.Sprintf("TEST-%d", i+1), Number: 999_999_001 + i, // far above the numbers in use
			Epoch:      Time{time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
			MeanMotion: 14.27, Eccentricity: 0.0005, Inclination: 5, Node: 100,
			MeanAnomaly: 360 * float64(i) / float64(len(sent)),
		}}
	}
	return out
}
