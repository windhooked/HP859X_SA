package radio

import (
	"math"
	"math/cmplx"
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/analog"
	"github.com/windhooked/HP859X_SA/pkg/emu/device"
	"github.com/windhooked/HP859X_SA/pkg/rtltcp"
	"github.com/windhooked/HP859X_SA/pkg/sdr"
)

const (
	rate  = 240_000
	note  = 1000
	block = 2 * rate / 15
)

// loudness returns how much of the sound is at hz.
func loudness(sound []int16, hz float64) float64 {
	var sum complex128
	for i, s := range sound {
		sum += complex(float64(s)/math.MaxInt16, 0) * cmplx.Rect(1, -2*math.Pi*hz*float64(i)/sdr.AudioRate)
	}
	return 2 * cmplx.Abs(sum) / float64(len(sound))
}

// Every kind of transmission comes out as sound, from an antenna and, mirrored, from
// the analyzer's IF output.
func TestReceive(t *testing.T) {
	const hz, offset = 145e6, 10e3
	for _, mode := range []sdr.Mode{sdr.AM, sdr.NFM, sdr.WFM, sdr.USB, sdr.LSB} {
		for _, viaIF := range []bool{false, true} {
			r := New()
			at := hz + offset
			if mode == sdr.WFM {
				at = hz
			}
			r.Update(
				device.IFOutput{BandwidthHz: 3e6, NoiseDBm: -70, Tones: []device.IFTone{{InputHz: at, Hz: ifHz + hz - at, DBm: -20}}},
				[]Transmission{{Name: "test", Signal: analog.Signal{Hz: at, DBm: -60}, Mode: mode, Notes: []float64{note}}})
			set := rtltcp.Settings{FrequencyHz: hz, RateHz: rate}
			if viaIF {
				set.FrequencyHz = ifHz
			}
			rx, err := sdr.New(rate, sdr.Channel{Mode: mode, OffsetHz: at - hz, BandwidthHz: sdr.Bandwidths[mode].Usual, SquelchDB: -200})
			if err != nil {
				t.Fatal(err)
			}
			var sound []int16
			iq := make([]byte, block)
			for range 15 {
				r.Samples(iq, set)
				if viaIF {
					sdr.Mirror(iq)
				}
				b := rx.Process(iq)
				if b.Clipped > 0 {
					t.Fatalf("%s: automatic gain is too high", mode)
				}
				sound = append(sound, b.Audio...)
			}
			sound = sound[len(sound)/3:]
			if on, off := loudness(sound, note), loudness(sound, 1.5*note); on < 0.05 || off > on/10 {
				t.Errorf("%s, IF output %v: %.3f at the note, %.3f beside it", mode, viaIF, on, off)
			}
		}
	}
}

func TestGain(t *testing.T) {
	r := New()
	r.Update(device.IFOutput{}, []Transmission{{Signal: analog.Signal{Hz: 100e6, DBm: -50}}})
	rx, _ := sdr.New(rate, sdr.Channel{Mode: sdr.AM, BandwidthHz: 8e3, SquelchDB: -200})
	iq := make([]byte, block)
	for gain, want := range map[float64]float64{10: -35, 30: -15} {
		r.Samples(iq, rtltcp.Settings{FrequencyHz: 100e6, RateHz: rate, ManualGain: true, GainDB: gain})
		for range 2 {
			rx.Process(iq)
		}
		if b := rx.Process(iq); math.Abs(b.LevelDB-want) > 1 {
			t.Errorf("gain %g: %.1f dB, want %g", gain, b.LevelDB, want)
		}
	}
}
