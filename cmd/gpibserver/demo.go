package main

import (
	"fmt"
	"math"
	"time"

	"github.com/windhooked/HP859X_SA/pkg/emu/analog"
	"github.com/windhooked/HP859X_SA/pkg/emu/radio"
	"github.com/windhooked/HP859X_SA/pkg/sdr"
)

// Notes of the tunes, in Hz.
const (
	c4, e4, g4, a4, b4 = 261.6, 329.6, 392.0, 440.0, 493.9
	c5, d5, e5, g5     = 523.3, 587.3, 659.3, 784.0
)

// demoTransmissions returns a lively input for trying programs: shortwave, broadcast
// and aircraft stations that fade, a two-way radio that keys on and off with its
// harmonics, and signals that drift and hop. All but the last few play a tune.
func demoTransmissions(t time.Duration) []radio.Transmission {
	s := t.Seconds()
	wave := func(period, phase float64) float64 { return math.Sin(2*math.Pi*s/period + phase) }
	var out []radio.Transmission
	add := func(hz, dBm float64, mode sdr.Mode, notes ...float64) {
		out = append(out, radio.Transmission{
			Name: fmt.Sprint(len(out)), Signal: analog.Signal{Hz: hz, DBm: dBm}, Mode: mode, Notes: notes,
		})
	}
	for i, x := range []struct {
		mhz, dBm float64
		mode     sdr.Mode
	}{
		{7.1, -58, sdr.LSB}, {14.2, -60, sdr.USB}, {15.4, -50, sdr.AM}, {120.5, -57, sdr.AM},
		{89.2, -42, sdr.WFM}, {91.5, -55, sdr.WFM}, {94.1, -38, sdr.WFM}, {97.3, -61, sdr.WFM},
		{100.6, -47, sdr.WFM}, {103.9, -52, sdr.WFM}, {106.2, -44, sdr.WFM},
	} {
		n := float64(i)
		tunes := [][]float64{{c4, e4, g4, c5}, {a4, c5, e5, c5}, {g4, b4, d5, g5}}
		add(x.mhz*1e6, x.dBm+4*wave(7+2*n, n), x.mode, tunes[i%len(tunes)]...)
	}
	keyed := 0.0
	if math.Mod(s, 6) >= 4 { // on for 4 s of every 6
		keyed = -200
	}
	for i, dBm := range []float64{-25, -58, -49, -70, -66} {
		add(435e6*float64(i+1), dBm+keyed, sdr.NFM, e5, c5, g4)
	}
	hop := math.Mod(math.Floor(s*4)*37, 79) // a new channel 4 times a second
	add((2402+hop)*1e6, -40, "")
	add(942e6+8e6*wave(20, 0), -50, "")
	return out
}
