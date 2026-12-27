package main

import (
	"math"
	"time"

	"github.com/windhooked/HP859X_SA/pkg/emu/analog"
)

// demoSignals returns a lively input for trying programs: broadcast stations that
// fade and drift, a transmitter that keys on and off with its harmonics, and a
// hopping signal.
func demoSignals(t time.Duration) []analog.Signal {
	s := t.Seconds()
	wave := func(period, phase float64) float64 { return math.Sin(2*math.Pi*s/period + phase) }
	var out []analog.Signal
	for i, station := range []struct{ mhz, dBm float64 }{
		{89.2, -42}, {91.5, -55}, {94.1, -38}, {97.3, -61}, {100.6, -47}, {103.9, -52}, {106.2, -44},
	} {
		n := float64(i)
		out = append(out, analog.Signal{
			Hz:  station.mhz*1e6 + 50e3*wave(3+n, n),
			DBm: station.dBm + 4*wave(7+2*n, n),
		})
	}
	if math.Mod(s, 6) < 4 { // keyed 4 s of every 6
		for i, dBm := range []float64{-25, -58, -49, -70, -66} {
			out = append(out, analog.Signal{Hz: 435e6 * float64(i+1), DBm: dBm})
		}
	}
	hop := math.Mod(math.Floor(s*4)*37, 79) // a new channel 4 times a second
	return append(out,
		analog.Signal{Hz: (2402 + hop) * 1e6, DBm: -40},
		analog.Signal{Hz: 942e6 + 8e6*wave(20, 0), DBm: -50},
	)
}
