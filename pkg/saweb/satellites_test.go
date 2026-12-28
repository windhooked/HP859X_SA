package saweb

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/windhooked/HP859X_SA/pkg/orbit"
	"github.com/windhooked/HP859X_SA/pkg/rtltcp"
	"github.com/windhooked/HP859X_SA/pkg/sdr"
)

const element = `{"OBJECT_NAME":"%s","NORAD_CAT_ID":%d,"EPOCH":"2026-12-27T12:00:00.5","MEAN_MOTION":%g,"ECCENTRICITY":0.001,"INCLINATION":98,"BSTAR":0}`

// satelliteSource serves made-up lists.
func satelliteSource(t *testing.T) (SatelliteSources, *int) {
	asked := new(int)
	mux := http.NewServeMux()
	mux.HandleFunc("/one", func(w http.ResponseWriter, r *http.Request) {
		*asked++
		fmt.Fprintf(w, "["+element+","+element+","+element+"]", "BETA", 101527, 14.2, "SILENT", 7, 14.2, "HIGH", 8, 1.0)
	})
	mux.HandleFunc("/two", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "["+element+","+element+"]", "BETA", 101527, 14.2, "ALPHA", 9, 15.1)
	})
	mux.HandleFunc("/sent", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"norad_cat_id":101527,"downlink_low":437500000,"mode":"FM","baud":null,"description":"Voice","alive":true},
			{"norad_cat_id":101527,"downlink_low":145900000,"mode":"BPSK","baud":1200.0,"description":"Data","alive":true},
			{"norad_cat_id":101527,"downlink_low":145900000,"mode":"BPSK","baud":1200.0,"description":"Data","alive":true},
			{"norad_cat_id":7,"downlink_low":null,"mode":"FM","alive":true},{"norad_cat_id":7,"downlink_low":1e8,"mode":"FM","alive":false},
			{"norad_cat_id":8,"downlink_low":1.7e9,"mode":"FM","alive":true},{"norad_cat_id":9,"downlink_low":1.7e9,"mode":null,"alive":true}]`)
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return SatelliteSources{Orbits: []string{s.URL + "/one", s.URL + "/two"}, Transmitters: s.URL + "/sent"}, asked
}

func parse[T any](t *testing.T, text string) (v T) {
	t.Helper()
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatalf("%v in %s", err, text)
	}
	return v
}

func TestSatellites(t *testing.T) {
	source, asked := satelliteSource(t)
	s := newSiteWith(t, func(c *Config) { c.SatelliteSources = source })
	if l := parse[SatelliteList](t, s.want(200, "GET", "/api/satellites", "")); l.Station != nil || l.UpdatedMs != 0 || len(l.Satellites) != 0 {
		t.Errorf("at first: %+v", l)
	}
	s.want(400, "GET", "/api/satellites/passes", "")
	s.want(204, "POST", "/api/satellites/update", "")
	s.want(400, "GET", "/api/satellites/101527/pass", "") // no station yet
	for _, body := range []string{`{"station":{"lat":91}}`, `{"minElevation":-1}`, `{"where":1}`} {
		s.want(400, "POST", "/api/satellites/settings", body)
	}
	s.want(204, "POST", "/api/satellites/settings", `{"station":{"lat":50,"lon":10,"heightM":300},"minElevation":5}`)

	check := func(s *site) {
		t.Helper()
		l := parse[SatelliteList](t, s.want(200, "GET", "/api/satellites", ""))
		if len(l.Satellites) != 2 || l.Satellites[0].Name != "ALPHA" || l.Satellites[1].Number != 101527 || l.UpdatedMs == 0 ||
			l.Station == nil || l.Station.Lat != 50 || l.MinElevation != 5 {
			t.Fatalf("%+v", l)
		}
		if b := l.Satellites[1].Transmitters; len(b) != 2 || b[0] != (orbit.Transmitter{Hz: 145.9e6, Mode: "BPSK", Baud: 1200, Text: "Data"}) {
			t.Errorf("%+v", b)
		}
	}
	check(s)
	passes := parse[[]SatellitePass](t, s.want(200, "GET", "/api/satellites/passes", ""))
	seen := map[int]int{}
	for i, p := range passes {
		seen[p.Number]++
		if !(p.Rise.TimeMs < p.Top.TimeMs && p.Top.TimeMs < p.Set.TimeMs) || p.Top.Elevation < 5 || i > 0 && p.Rise.TimeMs < passes[i-1].Rise.TimeMs {
			t.Errorf("%+v", p)
		}
	}
	if seen[9] < 2 || seen[101527] < 2 {
		t.Errorf("passes: %v", seen)
	}
	next := parse[SatellitePass](t, s.want(200, "GET", "/api/satellites/101527/pass", ""))
	if len(next.Path) != pathPoints || next.Path[0] != next.Rise || next.Set.TimeMs < time.Now().UnixMilli() {
		t.Errorf("%+v", next)
	}
	s.want(400, "GET", "/api/satellites/7/pass", "")
	s.want(404, "GET", "/api/satellites/x/pass", "")

	// The source is not asked again so soon, also not after a restart.
	s.want(400, "POST", "/api/satellites/update", "")
	again := newSiteWith(t, func(c *Config) { c.SatelliteSources, c.DataDir = source, s.dir })
	check(again)
	again.want(400, "POST", "/api/satellites/update", "")
	if *asked != 1 {
		t.Errorf("asked %d times", *asked)
	}
}

func TestSatelliteSourceFails(t *testing.T) {
	source, _ := satelliteSource(t)
	for _, bad := range []SatelliteSources{
		{Orbits: []string{source.Orbits[0], source.Orbits[0] + "/none"}, Transmitters: source.Transmitters},
		{Orbits: source.Orbits, Transmitters: source.Orbits[0] + "/none"},
		{Orbits: []string{source.Transmitters}, Transmitters: source.Transmitters},
	} {
		s := newSiteWith(t, func(c *Config) { c.SatelliteSources = bad })
		if text := s.want(400, "POST", "/api/satellites/update", ""); !strings.Contains(text, "127.0.0.1") && !strings.Contains(text, "no satellites") {
			t.Error(text)
		}
		if _, err := os.Stat(filepath.Join(s.dir, "satellites", "satellites.json")); err == nil {
			t.Error("something was kept")
		}
	}
}

// flying is a source with the carrier of a satellite.
type flying struct {
	*orbit.Orbit
	hz    float64
	phase float64
}

func (f *flying) Samples(iq []byte, s rtltcp.Settings) {
	look, err := f.Look(orbit.TestStation, time.Now())
	if err != nil {
		panic(err)
	}
	step := (f.hz + look.Doppler(f.hz) - float64(s.FrequencyHz)) / float64(s.RateHz)
	for i := range len(iq) / 2 {
		sin, cos := math.Sincos(2 * math.Pi * f.phase)
		iq[2*i], iq[2*i+1] = byte(127.5+60*cos), byte(127.5+60*sin)
		f.phase = math.Mod(f.phase+step, 1)
	}
}

func TestTrack(t *testing.T) {
	// The test satellite that is up and whose signals are moved most.
	const hz = 1.7e9
	var up *flying
	most := 0.0
	number, down := 0, 0
	for _, x := range orbit.TestSatellites() {
		o, err := orbit.New(x.Elements)
		if err != nil {
			t.Fatal(err)
		}
		l, _ := o.Look(orbit.TestStation, time.Now())
		if d := math.Abs(l.Doppler(hz)); l.Elevation > 1 && d > most {
			up, number, most = &flying{Orbit: o, hz: hz}, x.Number, d
		} else if l.Elevation < -20 {
			down = x.Number
		}
	}
	if up == nil {
		t.Skip("no test satellite is far enough up")
	}
	radio, err := rtltcp.Listen("127.0.0.1:0", up)
	if err != nil {
		t.Fatal(err)
	}
	s := newSiteWith(t, func(c *Config) {
		c.Emulator = true
		c.Receiver = func() (*rtltcp.Client, error) { return rtltcp.Dial(radio.Addr()) }
	})
	t.Cleanup(func() { radio.Close() })
	s.want(204, "POST", "/api/receiver", `{"on":true,"path":"antenna","centerHz":1.69999e9,"listenHz":1.7e9,"rateHz":240000}`)
	off := func(v Reception) float64 { return math.Abs(v.strongestHz() - hz) }
	resolution := 2 * 240_000. / sdr.Bins
	if v := s.next(func(Reception) bool { return true }); v.Tracked != nil || math.Abs(off(v)-most) > 2*resolution {
		t.Errorf("without following it is off by %g instead of %g", off(v), most)
	}
	s.want(400, "POST", "/api/receiver", `{"track":12}`)
	s.want(204, "POST", "/api/receiver", fmt.Sprintf(`{"track":%d,"recordPass":true}`, number))
	v := s.next(func(v Reception) bool { return v.Tracked != nil && off(v) < resolution })
	if g := v.Tracked; g.Elevation <= 0 || math.Abs(math.Abs(g.DopplerHz)-most) > 300 || g.RangeKm < 700 {
		t.Errorf("%+v", g)
	}

	// The pass is recorded, until another satellite is followed.
	s.eventually("record", func() bool { return s.receiver().Recording != nil })
	name := s.receiver().Recording.Name
	s.want(204, "POST", "/api/receiver", fmt.Sprintf(`{"track":%d,"recordPass":true}`, down))
	s.eventually("stop the recording", func() bool { return s.receiver().Recording == nil })
	b, err := os.ReadFile(filepath.Join(s.dir, "iq", name+iqMetaSuffix))
	if err != nil || !strings.Contains(name, "TEST-") || !strings.Contains(string(b), "Doppler shift of TEST-") {
		t.Errorf("%s: %s %v", name, b, err)
	}
	// The other one is below the horizon and is recorded only when it rises.
	s.next(func(v Reception) bool { return v.Tracked != nil && v.Tracked.Elevation < 0 })
	if r := s.receiver(); r.Recording != nil || !r.RecordPass {
		t.Errorf("%+v", r)
	}

	// At 10 times the frequency the shift is larger than the band.
	s.want(204, "POST", "/api/receiver", fmt.Sprintf(`{"path":"if","centerHz":1.7e10,"track":%d}`, number))
	s.eventually("tell that it is out of the band", func() bool { return most < 11_000 || strings.Contains(s.receiver().TrackError, "larger width") })
	s.want(204, "POST", "/api/receiver", `{"track":0,"recordPass":true}`)
	s.eventually("stop", func() bool { r := s.receiver(); return r.TrackError == "" && !r.RecordPass })
}

// A pass is recorded from its rise to its set, and only once.
func TestRecordPass(t *testing.T) {
	s, _ := newReceiverSiteWith(t, toneAt(0))
	r := s.engine.receiver
	r.engine.satellites = newSatellites(Config{Emulator: true, DataDir: s.dir})
	s.want(204, "POST", "/api/receiver", `{"on":true,"path":"antenna","rateHz":240000}`)
	s.eventually("receive", func() bool { return s.receiver().Connected })

	number := orbit.TestSatellites()[0].Number
	x, station, err := r.engine.satellites.find(number)
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	passes, err := x.orbit.Passes(station, from, from.Add(6*time.Hour), 0)
	if err != nil || len(passes) < 3 {
		t.Fatalf("%d passes, %v", len(passes), err)
	}
	// This tracker is apart from the one of the session, which follows nothing.
	set := s.receiver().ReceiverSettings
	set.Track, set.RecordPass = number, true
	at := from
	track := tracker{r: r, now: func() time.Time { return at }}
	p, next := passes[1], passes[2]
	for _, step := range []struct {
		at        time.Time
		recording bool
	}{
		{p.Rise.Time.Add(-time.Second), false}, {p.Rise.Time.Add(time.Second), true}, {p.Top.Time, true},
		{p.Set.Time.Add(-time.Second), true}, {p.Set.Time.Add(time.Second), false}, {next.Top.Time, false},
	} {
		at = step.at
		if track.follow(set, make([]byte, 64)) == nil {
			t.Fatal("not followed")
		}
		if got := s.receiver().Recording != nil; got != step.recording {
			t.Errorf("%v after the rise: recording is %v", at.Sub(p.Rise.Time), got)
		}
		if at.After(p.Set.Time) {
			set.RecordPass = false // as the state now says
		}
	}
}
