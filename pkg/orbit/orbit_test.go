package orbit

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

var epoch = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// low is a circular orbit, 800 km high.
func low(inclination float64) Elements {
	return Elements{Name: "LOW", Number: 1, Epoch: Time{epoch}, MeanMotion: 14.27, Inclination: inclination}
}

func mustNew(t *testing.T, e Elements) *Orbit {
	t.Helper()
	o, err := New(e)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// The first example in the paper that describes the model.
func TestPublishedExample(t *testing.T) {
	o := mustNew(t, Elements{
		Epoch:      Time{time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(178.78495062 * 24 * float64(time.Hour)))},
		MeanMotion: 10.82419157, Eccentricity: 0.1859667, Inclination: 34.2682, Node: 348.7242,
		Pericenter: 331.7664, MeanAnomaly: 19.3264, Drag: 0.28098e-4,
	})
	for _, want := range []struct {
		minutes int
		r, v    vector
	}{
		{0, vector{7022.46529266, -1400.08296755, 0.03995155}, vector{1.893841015, 6.405893759, 4.534807250}},
		{360, vector{-7154.03120202, -3783.17682504, -3536.19412294}, vector{4.741887409, -4.151817765, -2.093935425}},
	} {
		r, v, err := o.at(o.Epoch.Add(time.Duration(want.minutes) * time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		for i := range r {
			if math.Abs(r[i]-want.r[i]) > 1e-3 || math.Abs(v[i]-want.v[i]) > 1e-6 {
				t.Errorf("after %d min: %v %v", want.minutes, r, v)
				break
			}
		}
	}
}

func TestErrors(t *testing.T) {
	high := low(0)
	high.MeanMotion = 1
	still := low(0)
	still.MeanMotion = 0
	for want, e := range map[error]Elements{ErrHigh: high, ErrBad: still} {
		if _, err := New(e); !errors.Is(err, want) {
			t.Errorf("%v instead of %v", err, want)
		}
	}
	falling := low(50)
	falling.MeanMotion, falling.Drag = 16.4, 0.01
	o := mustNew(t, falling)
	if _, err := o.Passes(Station{}, epoch, epoch.Add(60*24*time.Hour), 0); !errors.Is(err, ErrDecay) {
		t.Errorf("a falling satellite: %v", err)
	}
	for _, s := range []Station{{Lat: 91}, {Lon: -181}, {HeightM: 1e4}, {Lat: math.NaN()}} {
		if s.Check() == nil {
			t.Errorf("%+v is accepted", s)
		}
	}
}

func TestRead(t *testing.T) {
	const text = `[{"OBJECT_NAME":"A","EPOCH":"2026-12-27T13:44:07.012896","MEAN_MOTION":15.5,"NORAD_CAT_ID":101527,"BSTAR":9.4e-5,"OTHER":"x"}]`
	list, err := Read(strings.NewReader(text))
	if err != nil || len(list) != 1 || list[0].Number != 101527 || list[0].Epoch.Nanosecond() != 12896000 {
		t.Fatalf("%+v %v", list, err)
	}
	b, _ := json.Marshal(list)
	again, err := Read(strings.NewReader(string(b)))
	if err != nil || again[0] != list[0] {
		t.Errorf("%+v %v", again, err)
	}
	for _, bad := range []string{"<html>", `[{"EPOCH":"yesterday"}]`} {
		if _, err := Read(strings.NewReader(bad)); err == nil {
			t.Errorf("%s is accepted", bad)
		}
	}
}

func TestPasses(t *testing.T) {
	from := epoch.Add(5 * time.Hour)
	for _, s := range []Station{{}, {Lat: 48, Lon: 11, HeightM: 500}, {Lat: -80, Lon: -170}} {
		o := mustNew(t, low(98))
		all, err := o.Passes(s, from, from.Add(24*time.Hour), 0)
		if err != nil || len(all) < 3 {
			t.Fatalf("%d passes over %+v: %v", len(all), s, err)
		}
		n := 0
		for i, p := range all {
			if math.Abs(p.Rise.Elevation) > 0.02 || math.Abs(p.Set.Elevation) > 0.02 || p.Top.Elevation < p.Rise.Elevation ||
				!p.Rise.Time.Before(p.Top.Time) || !p.Top.Time.Before(p.Set.Time) || i > 0 && !p.Rise.Time.After(all[i-1].Set.Time) {
				t.Errorf("%+v", p)
			}
			// It comes closer, then goes away; at the top it does neither.
			if p.Rise.Doppler(1e9) < 0 || p.Set.Doppler(1e9) > 0 || math.Abs(p.Top.Doppler(1e9)) > 1000 {
				t.Errorf("Doppler shift: %g %g %g", p.Rise.Doppler(1e9), p.Top.Doppler(1e9), p.Set.Doppler(1e9))
			}
			if p.Top.Elevation >= 30 {
				n++
			}
		}
		if some, _ := o.Passes(s, from, from.Add(24*time.Hour), 30); len(some) != n {
			t.Errorf("%d passes above 30° instead of %d", len(some), n)
		}
		// From the middle of a pass, that pass is the first.
		p := all[1]
		if again, _ := o.Passes(s, p.Top.Time, p.Set.Time, 0); len(again) != 1 || again[0].Rise.Time.Sub(p.Rise.Time).Abs() > time.Second {
			t.Errorf("under way: %+v", again)
		}
		if path, err := o.Path(s, p, 9); err != nil || path[0].Time != p.Rise.Time || path[8].Time != p.Set.Time || path[4].Elevation <= 0 {
			t.Errorf("path: %+v %v", path, err)
		}
	}
	if none, _ := mustNew(t, low(5)).Passes(Station{Lat: 70}, from, from.Add(24*time.Hour), 0); len(none) != 0 {
		t.Errorf("an orbit over the equator passes the far north: %+v", none)
	}
}

// Straight above, the distance is the height of the orbit.
func TestLook(t *testing.T) {
	o := mustNew(t, low(98))
	passes, _ := o.Passes(Station{Lat: 40, Lon: 20}, epoch, epoch.Add(10*24*time.Hour), 85)
	if len(passes) == 0 {
		t.Fatal("never above")
	}
	for _, p := range passes {
		if p.Top.RangeKm < 750 || p.Top.RangeKm > 850 {
			t.Errorf("%+v", p.Top)
		}
	}
}

func TestTestSatellites(t *testing.T) {
	var orbits []*Orbit
	for _, s := range TestSatellites() {
		orbits = append(orbits, mustNew(t, s.Elements))
	}
	for at := epoch; at.Before(epoch.AddDate(3, 0, 0)); at = at.Add(97 * time.Hour) {
		up := 0
		for _, o := range orbits {
			if l, err := o.Look(TestStation, at); err == nil && l.Elevation > 0 {
				up++
			}
		}
		if up == 0 {
			t.Errorf("none is up at %v", at)
		}
	}
}
