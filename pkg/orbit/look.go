package orbit

import (
	"errors"
	"math"
	"time"
)

const (
	lightKmS = 299792.458
	turnRate = 7.29211514670698e-5 // of the earth, rad/s
	// The shape of the earth (WGS 84).
	equatorKm  = 6378.137
	flattening = 1 / 298.257223563
)

// Station is a place on the ground.
type Station struct {
	Lat     float64 `json:"lat"` // degrees, north and east are positive
	Lon     float64 `json:"lon"`
	HeightM float64 `json:"heightM"`
}

// Check reports whether there is such a place.
func (s Station) Check() error {
	switch {
	case !(math.Abs(s.Lat) <= 90):
		return errors.New("the latitude must be from −90 to 90°")
	case !(math.Abs(s.Lon) <= 180):
		return errors.New("the longitude must be from −180 to 180°")
	case !(s.HeightM >= -500 && s.HeightM <= 9000):
		return errors.New("the height must be from −500 to 9000 m")
	}
	return nil
}

// Look is where a satellite is, seen from a station.
type Look struct {
	Azimuth   float64 `json:"azimuth"`   // degrees from north, over east
	Elevation float64 `json:"elevation"` // degrees above the horizon
	RangeKm   float64 `json:"rangeKm"`
	// AwayKmS is how fast the distance grows.
	AwayKmS float64 `json:"awayKmS"`
}

// Doppler returns how far above hz a signal sent at hz arrives.
func (l Look) Doppler(hz float64) float64 { return -hz * l.AwayKmS / lightKmS }

var j2000 = time.Date(2000, 1, 1, 12, 0, 0, 0, time.UTC)

// siderealAngle returns how far the earth has turned.
func siderealAngle(t time.Time) float64 {
	c := t.Sub(j2000).Seconds() / 86400 / 36525
	s := 67310.54841 + c*(876600*3600+8640184.812866+c*(0.093104-c*6.2e-6))
	return math.Mod(s, 86400) / 86400 * 2 * math.Pi
}

// Look returns where the satellite is at a time.
func (o *Orbit) Look(from Station, when time.Time) (Look, error) {
	r, v, err := o.at(when)
	if err != nil {
		return Look{}, err
	}
	sin, cos := math.Sincos(siderealAngle(when))
	turn := func(a vector) vector { return vector{cos*a[0] + sin*a[1], cos*a[1] - sin*a[0], a[2]} }
	r, v = turn(r), turn(v)
	v[0] += turnRate * r[1]
	v[1] -= turnRate * r[0]

	sinLat, cosLat := math.Sincos(from.Lat * degree)
	sinLon, cosLon := math.Sincos(from.Lon * degree)
	const squash = (1 - flattening) * (1 - flattening)
	n := equatorKm / math.Sqrt(cosLat*cosLat+squash*sinLat*sinLat)
	h := from.HeightM / 1000
	r[0] -= (n + h) * cosLat * cosLon
	r[1] -= (n + h) * cosLat * sinLon
	r[2] -= (n*squash + h) * sinLat

	east := -sinLon*r[0] + cosLon*r[1]
	north := -sinLat*cosLon*r[0] - sinLat*sinLon*r[1] + cosLat*r[2]
	up := cosLat*cosLon*r[0] + cosLat*sinLon*r[1] + sinLat*r[2]
	d := math.Sqrt(r[0]*r[0] + r[1]*r[1] + r[2]*r[2])
	azimuth := math.Atan2(east, north) / degree
	if azimuth < 0 {
		azimuth += 360
	}
	return Look{azimuth, math.Asin(up/d) / degree, d, (r[0]*v[0] + r[1]*v[1] + r[2]*v[2]) / d}, nil
}
