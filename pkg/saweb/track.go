package saweb

import (
	"fmt"
	"math"
	"time"

	"github.com/windhooked/HP859X_SA/pkg/sdr"
)

// TrackSettings are the user's choices about satellites.
type TrackSettings struct {
	// Track is the number of the satellite to follow, 0 for none. ListenHz is then
	// the frequency that it sends on, and what arrives is moved there.
	Track int `json:"track"`
	// RecordPass records from when the satellite rises until it sets, once.
	RecordPass bool `json:"recordPass"`
}

// Tracked is where the satellite is that is followed.
type Tracked struct {
	Azimuth   float64 `json:"azimuth"`
	Elevation float64 `json:"elevation"`
	RangeKm   float64 `json:"rangeKm"`
	DopplerHz float64 `json:"dopplerHz"`
}

// tracker follows satellites during a session.
type tracker struct {
	r       *Receiver
	now     func() time.Time
	shift   sdr.Shifter
	records int // the satellite whose pass is being recorded, or 0
}

// follow moves the samples in iq to where the satellite's signals would be if it
// stood still, and returns where it is.
func (t *tracker) follow(set ReceiverSettings, iq []byte) *Tracked {
	if set.Track == 0 {
		t.record(set, false)
		t.r.trackProblem("")
		return nil
	}
	x, station, err := t.r.engine.satellites.find(set.Track)
	if err != nil {
		t.record(set, false)
		t.r.trackProblem(err.Error())
		return nil
	}
	look, err := x.orbit.Look(station, t.now())
	if err != nil {
		t.record(set, false)
		t.r.trackProblem(err.Error())
		return nil
	}
	hz := look.Doppler(set.ListenHz)
	problem := ""
	if math.Abs(set.ListenHz-set.CenterHz+hz) > usable*float64(set.RateHz) {
		problem = fmt.Sprintf("the motion moves the signal by %.0f kHz, out of the received band: choose a larger width", hz/1e3)
	}
	t.r.trackProblem(problem)
	t.shift.Shift(iq, -hz, set.RateHz)
	t.record(set, look.Elevation > 0)
	return &Tracked{math.Round(look.Azimuth*10) / 10, math.Round(look.Elevation*10) / 10, math.Round(look.RangeKm), math.Round(hz)}
}

// record starts and ends the recording of a pass.
func (t *tracker) record(set ReceiverSettings, up bool) {
	switch {
	case t.records != 0 && (!up || !set.RecordPass || set.Track != t.records):
		t.r.StopRecording()
		t.r.passDone(t.records)
		t.records = 0
	case t.records == 0 && up && set.RecordPass:
		name := ""
		if x, _, err := t.r.engine.satellites.find(set.Track); err == nil {
			name = x.Name
		}
		if err := t.r.StartRecording(name); err != nil {
			t.r.passDone(set.Track)
			t.r.fault("the pass is not recorded: " + err.Error())
			return
		}
		t.records = set.Track
	}
}

// passDone switches RecordPass off, unless it is meant for another satellite by now.
func (r *Receiver) passDone(number int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state.RecordPass && r.state.Track == number {
		r.state.RecordPass = false
		r.publish()
	}
}

// fault tells the user what went wrong.
func (r *Receiver) fault(text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.state.Error = text
	r.publish()
}

// trackProblem tells the user what is wrong with following; empty for nothing.
func (r *Receiver) trackProblem(text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state.TrackError != text {
		r.state.TrackError = text
		r.publish()
	}
}
