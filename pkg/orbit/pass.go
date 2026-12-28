package orbit

import (
	"time"
)

// Point is a satellite's place at a time.
type Point struct {
	Time time.Time
	Look
}

// Pass is the time that a satellite is above the horizon.
type Pass struct{ Rise, Top, Set Point }

const (
	// passStep is short enough to find every pass: the elevation has one top in it.
	passStep = time.Minute
	// longestPass bounds the search for the rise of a satellite that is up.
	longestPass = 4 * time.Hour
	exact       = 100 * time.Millisecond
)

// Passes returns the passes that reach an elevation, from the one that is under way
// at from until the last that rises before to.
func (o *Orbit) Passes(s Station, from, to time.Time, elevation float64) ([]Pass, error) {
	var err error
	see := func(t time.Time) Point {
		l, e := o.Look(s, t)
		if e != nil {
			err, l.Elevation = e, -90
		}
		return Point{t, l}
	}
	// crossing returns when the horizon is crossed between a and b.
	crossing := func(a, b Point) Point {
		up := b.Elevation > 0
		for b.Time.Sub(a.Time) > exact {
			if m := see(a.Time.Add(b.Time.Sub(a.Time) / 2)); m.Elevation > 0 == up {
				b = m
			} else {
				a = m
			}
		}
		return b
	}
	// top returns the highest point between a and b.
	top := func(a, b Point) Point {
		for b.Time.Sub(a.Time) > exact {
			third := b.Time.Sub(a.Time) / 3
			p, q := see(a.Time.Add(third)), see(b.Time.Add(-third))
			if p.Elevation < q.Elevation {
				a = p
			} else {
				b = q
			}
		}
		return a
	}

	now := see(from)
	for now.Elevation > 0 && from.Sub(now.Time) < longestPass {
		now = see(now.Time.Add(-passStep))
	}
	before := see(now.Time.Add(-passStep))
	var out []Pass
	var pass *Pass
	for err == nil && (pass != nil || !now.Time.After(to)) {
		next := see(now.Time.Add(passStep))
		if now.Elevation >= before.Elevation && now.Elevation > next.Elevation {
			high := top(before, next)
			if high.Elevation > 0 {
				if pass == nil { // it can rise and set within one step
					pass = &Pass{Rise: crossing(before, high)}
					if before.Elevation > 0 {
						pass.Rise = before
					}
				}
				if high.Elevation > pass.Top.Elevation {
					pass.Top = high
				}
				if next.Elevation <= 0 {
					pass.Set = crossing(high, next)
				}
			}
		} else if pass != nil && next.Elevation <= 0 {
			pass.Set = crossing(now, next)
		} else if pass == nil && now.Elevation <= 0 && next.Elevation > 0 {
			pass = &Pass{Rise: crossing(now, next)}
		}
		if pass != nil && !pass.Set.Time.IsZero() {
			if pass.Set.Time.After(from) && !pass.Rise.Time.After(to) && pass.Top.Elevation >= elevation {
				out = append(out, *pass)
			}
			pass = nil
		} else if pass != nil && now.Time.Sub(pass.Rise.Time) > 2*longestPass {
			break // it stays up
		}
		before, now = now, next
	}
	return out, err
}

// Path returns the places during a pass, n of them.
func (o *Orbit) Path(s Station, p Pass, n int) ([]Point, error) {
	out := make([]Point, n)
	for i := range out {
		t := p.Rise.Time.Add(p.Set.Time.Sub(p.Rise.Time) * time.Duration(i) / time.Duration(n-1))
		l, err := o.Look(s, t)
		if err != nil {
			return nil, err
		}
		out[i] = Point{t, l}
	}
	return out, nil
}
