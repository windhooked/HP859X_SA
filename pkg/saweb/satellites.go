package saweb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/windhooked/HP859X_SA/pkg/orbit"
)

// SatelliteSources are the addresses that satellite data comes from.
type SatelliteSources struct {
	Orbits       []string // lists of orbit.Elements
	Transmitters string   // the list of SatNOGS DB
}

func usualSatelliteSources() SatelliteSources {
	s := SatelliteSources{Transmitters: "https://db.satnogs.org/api/transmitters/?format=json&status=active"}
	for _, group := range []string{"stations", "weather", "amateur"} {
		s.Orbits = append(s.Orbits, "https://celestrak.org/NORAD/elements/gp.php?FORMAT=json&GROUP="+group)
	}
	return s
}

const (
	// satelliteDataEvery is how often CelesTrak has new data; it refuses those who
	// ask more often.
	satelliteDataEvery = 2 * time.Hour
	satelliteDataWait  = 90 * time.Second
	satelliteDataMax   = 64 << 20
	passesAhead        = 24 * time.Hour
	pathPoints         = 61
)

var errNoStation = errors.New("enter the position of your antenna first")

type (
	// SatelliteSettings are the user's choices.
	SatelliteSettings struct {
		// Station is where the antenna is; nil until the user says so.
		Station *orbit.Station `json:"station"`
		// MinElevation is how high a pass must go to be listed, in degrees.
		MinElevation float64 `json:"minElevation"`
	}
	satelliteData struct {
		Updated    time.Time         `json:"updated"`
		Satellites []orbit.Satellite `json:"satellites"`
	}

	// SatelliteList is what the interface shows about satellites.
	SatelliteList struct {
		SatelliteSettings
		UpdatedMs  int64           `json:"updated"` // 0 for never
		Satellites []SatelliteInfo `json:"satellites"`
	}
	SatelliteInfo struct {
		Number       int                 `json:"number"`
		Name         string              `json:"name"`
		Transmitters []orbit.Transmitter `json:"transmitters"`
	}
	// SatellitePass is a pass, with times in ms.
	SatellitePass struct {
		Number int         `json:"number"`
		Rise   SatelliteAt `json:"rise"`
		Top    SatelliteAt `json:"top"`
		Set    SatelliteAt `json:"set"`
		// Path is only given for a single pass.
		Path []SatelliteAt `json:"path,omitempty"`
	}
	SatelliteAt struct {
		TimeMs    int64   `json:"t"`
		Azimuth   float64 `json:"azimuth"`
		Elevation float64 `json:"elevation"`
	}
)

type satellite struct {
	SatelliteInfo
	orbit *orbit.Orbit
}

// satellites knows the satellites and where the antenna is.
type satellites struct {
	dir     string
	sources SatelliteSources
	test    []orbit.Satellite // of the emulator, not stored

	updating sync.Mutex

	mu       sync.Mutex
	settings SatelliteSettings
	updated  time.Time
	list     []satellite // by name
}

func newSatellites(cfg Config) *satellites {
	s := &satellites{dir: filepath.Join(cfg.DataDir, "satellites"), sources: cfg.SatelliteSources,
		settings: SatelliteSettings{MinElevation: 10}}
	if s.sources.Transmitters == "" {
		s.sources = usualSatelliteSources()
	}
	if cfg.Emulator {
		s.test = orbit.TestSatellites()
		at := orbit.TestStation
		s.settings.Station = &at
	}
	// Without these files, or with damaged ones, the user starts anew.
	var set SatelliteSettings
	if s.load("settings.json", &set) == nil && set.check() == nil {
		s.settings = set
	}
	var d satelliteData
	s.load("satellites.json", &d)
	s.use(d)
	return s
}

func (s *satellites) load(name string, v any) error {
	b, err := os.ReadFile(filepath.Join(s.dir, name))
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func (s *satellites) store(name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return replaceFile(filepath.Join(s.dir, name), b)
}

// use takes the satellites in d that can be predicted.
func (s *satellites) use(d satelliteData) {
	var list []satellite
	for _, x := range slices.Concat(s.test, d.Satellites) {
		if o, err := orbit.New(x.Elements); err == nil {
			list = append(list, satellite{SatelliteInfo{x.Number, x.Name, x.Transmitters}, o})
		}
	}
	slices.SortStableFunc(list, func(a, b satellite) int { return strings.Compare(a.Name, b.Name) })
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list, s.updated = list, d.Updated
}

func (s SatelliteSettings) check() error {
	if !(s.MinElevation >= 0 && s.MinElevation <= 90) {
		return errors.New("the lowest height of a pass must be from 0 to 90°")
	}
	if s.Station == nil {
		return nil
	}
	return s.Station.Check()
}

// Set changes the settings.
func (s *satellites) Set(_ context.Context, set SatelliteSettings) error {
	if err := set.check(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings = set
	return s.store("settings.json", set)
}

// List returns all satellites.
func (s *satellites) List() SatelliteList {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := SatelliteList{SatelliteSettings: s.settings, Satellites: make([]SatelliteInfo, len(s.list))}
	if !s.updated.IsZero() {
		out.UpdatedMs = s.updated.UnixMilli()
	}
	for i, x := range s.list {
		out.Satellites[i] = x.SatelliteInfo
	}
	return out
}

// find returns a satellite and the station.
func (s *satellites) find(number int) (*satellite, orbit.Station, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.list, func(x satellite) bool { return x.Number == number })
	switch {
	case i < 0:
		return nil, orbit.Station{}, errors.New("this satellite is not in the list")
	case s.settings.Station == nil:
		return nil, orbit.Station{}, errNoStation
	}
	return &s.list[i], *s.settings.Station, nil
}

func at(p orbit.Point) SatelliteAt { return SatelliteAt{p.Time.UnixMilli(), p.Azimuth, p.Elevation} }

func (x *satellite) pass(p orbit.Pass) SatellitePass {
	return SatellitePass{Number: x.Number, Rise: at(p.Rise), Top: at(p.Top), Set: at(p.Set)}
}

// Passes returns the passes of all satellites from now on, in the order they rise.
func (s *satellites) Passes(now time.Time) ([]SatellitePass, error) {
	s.mu.Lock()
	list, set := s.list, s.settings
	s.mu.Unlock()
	if set.Station == nil {
		return nil, errNoStation
	}
	out := []SatellitePass{}
	for i := range list {
		// One that came down since the orbits were measured has no passes.
		passes, _ := list[i].orbit.Passes(*set.Station, now, now.Add(passesAhead), set.MinElevation)
		for _, p := range passes {
			out = append(out, list[i].pass(p))
		}
	}
	slices.SortStableFunc(out, func(a, b SatellitePass) int { return int(a.Rise.TimeMs - b.Rise.TimeMs) })
	return out, nil
}

// Next returns a satellite's pass that is under way or comes next, with its path; nil
// if there is none.
func (s *satellites) Next(number int, now time.Time) (*SatellitePass, error) {
	x, station, err := s.find(number)
	if err != nil {
		return nil, err
	}
	passes, err := x.orbit.Passes(station, now, now.Add(passesAhead), 0)
	if len(passes) == 0 {
		return nil, err
	}
	path, err := x.orbit.Path(station, passes[0], pathPoints)
	if err != nil {
		return nil, err
	}
	out := x.pass(passes[0])
	for _, p := range path {
		out.Path = append(out.Path, at(p))
	}
	return &out, nil
}

// Update fetches new orbits and frequencies.
func (s *satellites) Update(ctx context.Context, _ struct{}) error {
	if !s.updating.TryLock() {
		return errors.New("already updating")
	}
	defer s.updating.Unlock()
	s.mu.Lock()
	wait := satelliteDataEvery - time.Since(s.updated)
	s.mu.Unlock()
	if wait > 0 && wait <= satelliteDataEvery { // a clock that was wrong does not matter
		return fmt.Errorf("the source has new data every 2 hours: try again in %d minutes", int(wait.Minutes())+1)
	}
	ctx, cancel := context.WithTimeout(ctx, satelliteDataWait)
	defer cancel()
	sent := map[int][]orbit.Transmitter{}
	if err := fetch(ctx, s.sources.Transmitters, func(r io.Reader) (err error) {
		sent, err = readTransmitters(r)
		return err
	}); err != nil {
		return err
	}
	d := satelliteData{Updated: time.Now().UTC()}
	for _, address := range s.sources.Orbits {
		if err := fetch(ctx, address, func(r io.Reader) error {
			list, err := orbit.Read(r)
			for _, e := range list {
				if _, err := orbit.New(e); err != nil {
					continue // mostly high ones, which stand still or nearly so
				}
				// Without a known frequency there is nothing to receive.
				if t := sent[e.Number]; len(t) > 0 {
					d.Satellites = append(d.Satellites, orbit.Satellite{Elements: e, Transmitters: t})
					delete(sent, e.Number) // some are in more than one list
				}
			}
			return err
		}); err != nil {
			return err
		}
	}
	if len(d.Satellites) == 0 {
		return errors.New("the sources list no satellites")
	}
	if err := s.store("satellites.json", d); err != nil {
		return err
	}
	s.use(d)
	return nil
}

func fetch(ctx context.Context, address string, read func(io.Reader) error) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "saweb")
	host := req.URL.Hostname()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("%s does not answer: %w", host, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s refuses: %s", host, resp.Status)
	}
	if err := read(io.LimitReader(resp.Body, satelliteDataMax)); err != nil {
		return fmt.Errorf("%s: %w", host, err)
	}
	return nil
}

// readTransmitters reads the list of SatNOGS DB, by satellite.
func readTransmitters(r io.Reader) (map[int][]orbit.Transmitter, error) {
	var list []struct {
		Number      int      `json:"norad_cat_id"`
		Low         *float64 `json:"downlink_low"`
		Mode        string   `json:"mode"`
		Baud        float64  `json:"baud"`
		Description string   `json:"description"`
		Alive       bool     `json:"alive"`
		Unconfirmed bool     `json:"unconfirmed"`
	}
	if err := json.NewDecoder(r).Decode(&list); err != nil {
		return nil, fmt.Errorf("the frequencies are not readable: %w", err)
	}
	out := map[int][]orbit.Transmitter{}
	for _, x := range list {
		if !x.Alive || x.Unconfirmed || x.Low == nil || *x.Low <= 0 {
			continue
		}
		t := orbit.Transmitter{Hz: *x.Low, Mode: x.Mode, Baud: x.Baud, Text: x.Description}
		if !slices.Contains(out[x.Number], t) {
			out[x.Number] = append(out[x.Number], t)
		}
	}
	for _, t := range out {
		slices.SortStableFunc(t, func(a, b orbit.Transmitter) int { return int(a.Hz/100 - b.Hz/100) })
	}
	return out, nil
}

// handle adds the API for satellites.
func (s *satellites) handle(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/satellites", func(w http.ResponseWriter, r *http.Request) { reply(w, s.List()) })
	mux.HandleFunc("GET /api/satellites/passes", func(w http.ResponseWriter, r *http.Request) {
		answer(w)(s.Passes(time.Now()))
	})
	mux.HandleFunc("GET /api/satellites/{number}/pass", func(w http.ResponseWriter, r *http.Request) {
		number, err := strconv.Atoi(r.PathValue("number"))
		if err != nil {
			fail(w, errNotFound)
			return
		}
		p, err := s.Next(number, time.Now())
		answer(w)(p, err)
	})
	mux.HandleFunc("POST /api/satellites/settings", action(s.Set))
	mux.HandleFunc("POST /api/satellites/update", action(s.Update))
}

// answer sends a result or what went wrong.
func answer(w http.ResponseWriter) func(v any, err error) {
	return func(v any, err error) {
		if err != nil {
			fail(w, err)
			return
		}
		reply(w, v)
	}
}
