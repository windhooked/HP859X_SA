package main

import (
	"fmt"
	"math"
	"time"

	"github.com/windhooked/HP859X_SA/pkg/emu/analog"
	"github.com/windhooked/HP859X_SA/pkg/emu/radio"
	"github.com/windhooked/HP859X_SA/pkg/orbit"
	"github.com/windhooked/HP859X_SA/pkg/sdr"
)

// Notes of the tunes, in Hz.
const (
	c4, e4, g4, a4, b4 = 261.6, 329.6, 392.0, 440.0, 493.9
	c5, d5, e5, g5     = 523.3, 587.3, 659.3, 784.0
)

// demoDigital are transmitters with random data. Their formats are like those of real
// services in these bands.
var demoDigital = []struct {
	mhz, dBm float64
	digital  radio.Digital
}{
	{137.1, -45, linear(sdr.QPSK, 72e3, 0.6)},
	{392.5, -45, linear(sdr.Pi4PSK, 18e3, 0.35)},
	{401.5, -45, linear(sdr.BPSK, 9600, 0.5)},
	{315, -45, levels(sdr.OOK, 2000, 0)},
	{446.1, -45, levels(sdr.FSK4, 4800, 1944)},
	{855, -40, linear(sdr.QAM64, 200e3, 0.2)},
	{860, -42, linear(sdr.QAM16, 100e3, 0.25)},
	{915, -45, levels(sdr.FSK2, 38400, 20e3)},
	{1545, -45, linear(sdr.PSK8, 50e3, 0.35)},
}

// demoBursts are transmitters that send messages, which the page can decode. The names
// and numbers are made up. The aircraft fly near Windhoek
// and start again after 10 minutes. No two may have the same frequency, see
// radio.Transmission.
var demoBursts = []struct {
	mhz, dBm float64
	burst    *radio.Burst
}{
	{433.92, -45, radio.OutdoorSensor(0x1A2B, 5)},
	{433.95, -50, radio.OutdoorSensor(0x0C3D, 7)},
	{868.3, -45, radio.IndoorSensor(17, 4)},
	{439.9875, -45, radio.Pager(1200, 6,
		radio.Page{Address: 1234567, Text: "TEST 1: PUMP 3 PRESSURE LOW"},
		radio.Page{Address: 200008, Text: "Test 2: meeting moved to 14:30"},
		radio.Page{Address: 1999997, Text: "Test 3: all clear"})},
	{1090, -45, aircraft(0x201001, "DEMO101", -22.10, 17.20, 34000, 450, 160, 0)},
	{1090.03, -52, aircraft(0x201002, "DEMO22", -22.90, 16.60, 12000, 280, 45, -900)},
	{1089.96, -54, aircraft(0x201003, "TEST7", -22.45, 17.60, 6500, 140, 270, 300)},
}

func aircraft(address uint32, flight string, lat, lon, feet, knots, track, climb float64) *radio.Burst {
	return radio.ADSB(radio.Aircraft{Address: address, Flight: flight, Lat: lat, Lon: lon, AltitudeFeet: feet,
		Knots: knots, TrackDegrees: track, ClimbFeetMin: climb}, 600)
}

func linear(m sdr.Modulation, symbolRate, rollOff float64) radio.Digital {
	return radio.Digital{Digital: sdr.Digital{Modulation: m, SymbolRate: symbolRate, RollOff: rollOff}}
}

func levels(m sdr.Modulation, symbolRate, deviationHz float64) radio.Digital {
	return radio.Digital{Digital: sdr.Digital{Modulation: m, SymbolRate: symbolRate}, DeviationHz: deviationHz}
}

// demoTransmissions returns a lively input for trying programs: shortwave, broadcast
// and aircraft stations that fade, a two-way radio that keys on and off with its
// harmonics, digital transmitters, and signals that drift and hop. Most of the
// others play a tune.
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
	for _, x := range demoDigital {
		add(x.mhz*1e6, x.dBm, "")
		out[len(out)-1].Digital = &x.digital
	}
	for _, x := range demoBursts {
		add(x.mhz*1e6, x.dBm, "")
		out[len(out)-1].Burst = x.burst
	}
	hop := math.Mod(math.Floor(s*4)*37, 79) // a new channel 4 times a second
	add((2402+hop)*1e6, -40, "")
	add(942e6+8e6*wave(20, 0), -50, "")
	return append(out, demoSatellites(time.Now())...)
}

type satellite struct {
	orbit.Satellite
	*orbit.Orbit
}

var satellites = func() (list []satellite) {
	for _, s := range orbit.TestSatellites() {
		o, err := orbit.New(s.Elements)
		if err != nil {
			panic(err)
		}
		list = append(list, satellite{s, o})
	}
	return list
}()

// demoSatellites returns what arrives from the test satellites that are up. Their
// motion moves the frequencies, and the level follows the distance.
func demoSatellites(now time.Time) (out []radio.Transmission) {
	const nearKm, nearDBm = 800, -45
	for _, s := range satellites {
		look, err := s.Look(orbit.TestStation, now)
		if err != nil || look.Elevation <= 0 {
			continue
		}
		for _, t := range s.Transmitters {
			x := radio.Transmission{Name: s.Satellite.Name, Signal: analog.Signal{
				Hz: t.Hz + look.Doppler(t.Hz), DBm: nearDBm - 20*math.Log10(look.RangeKm/nearKm)}}
			switch t.Mode {
			case "FM":
				x.Mode, x.Notes = sdr.NFM, []float64{g4, c5, e5, c5}
			case "USB":
				x.Mode, x.Notes = sdr.USB, []float64{e5, g5, e5, c5}
			default:
				d := linear(sdr.Modulation(t.Mode), t.Baud, 0.5)
				x.Digital = &d
			}
			out = append(out, x)
		}
	}
	return out
}
