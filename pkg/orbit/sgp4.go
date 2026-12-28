package orbit

import (
	"errors"
	"math"
	"time"
)

// The elements are averages that only the SGP4 model turns back into positions, so
// this is that model, with its constants (WGS 72), as in "Revisiting Spacetrack
// Report #3" by Vallado and others, AIAA 2006-6753. Lengths are in earth radii and
// times in minutes. The part for orbits of more than 225 minutes is left out.
const (
	earthKm      = 6378.135
	j2           = 0.001082616
	j3           = -0.00000253881
	j4           = -0.00000165597
	longestOrbit = 225
	minutesADay  = 1440
	degree       = math.Pi / 180
)

// ke is the square root of the earth's gravity.
var ke = 60 / math.Sqrt(earthKm*earthKm*earthKm/398600.8)

// Errors for orbits that cannot be predicted.
var (
	ErrHigh  = errors.New("the orbit is too high for this prediction")
	ErrBad   = errors.New("the orbit's elements are not valid")
	ErrDecay = errors.New("the satellite is no longer in orbit")
)

type vector [3]float64

// Orbit predicts one satellite.
type Orbit struct {
	Elements
	incl, node, peri, mean, n, a float64 // at the epoch
	sinI, cosI                   float64
	simple                       bool // very low: some terms are left out
	con41, x1mth2, x7thm1        float64
	eta, delmo, sinMean          float64
	c1, c4, c5, d2, d3, d4       float64
	t2, t3, t4, t5               float64
	meanDot, periDot, nodeDot    float64
	periDrag, meanDrag, nodeDrag float64
	xl, ay                       float64
}

// New prepares the prediction.
func New(e Elements) (*Orbit, error) {
	if !(e.MeanMotion > 0 && e.Eccentricity >= 0 && e.Eccentricity < 1) || e.Epoch.IsZero() {
		return nil, ErrBad
	}
	if minutesADay/e.MeanMotion >= longestOrbit {
		return nil, ErrHigh
	}
	o := &Orbit{Elements: e, incl: e.Inclination * degree, node: e.Node * degree, peri: e.Pericenter * degree,
		mean: e.MeanAnomaly * degree}
	ecc, drag := e.Eccentricity, e.Drag
	o.sinI, o.cosI = math.Sincos(o.incl)
	cos2 := o.cosI * o.cosI
	cos4 := cos2 * cos2
	left := 1 - ecc*ecc // of the square of the axis
	root := math.Sqrt(left)
	o.con41, o.x1mth2, o.x7thm1 = 3*cos2-1, 1-cos2, 7*cos2-1

	// The mean motion of the elements is of another kind (Kozai).
	kozai := e.MeanMotion * 2 * math.Pi / minutesADay
	a := math.Pow(ke/kozai, 2./3)
	d := 0.75 * j2 * o.con41 / (root * left)
	del := d / (a * a)
	del = d / math.Pow(a*(1-del*del-del*(1./3+134*del*del/81)), 2)
	o.n = kozai / (1 + del)
	o.a = math.Pow(ke/o.n, 2./3)

	perigee := o.a * (1 - ecc)
	o.simple = perigee < 220/earthKm+1
	s := 78.0
	if low := (perigee - 1) * earthKm; low < 98 {
		s = 20
	} else if low < 156 {
		s = low - 78
	}
	q := math.Pow((120-s)/earthKm, 4)
	s = s/earthKm + 1

	inv2 := 1 / math.Pow(o.a*left, 2)
	tsi := 1 / (o.a - s)
	o.eta = o.a * ecc * tsi
	eta2, eEta := o.eta*o.eta, ecc*o.eta
	psi2 := math.Abs(1 - eta2)
	coef := q * math.Pow(tsi, 4)
	coef1 := coef / math.Pow(psi2, 3.5)
	c2 := coef1 * o.n * (o.a*(1+1.5*eta2+eEta*(4+eta2)) + 0.375*j2*tsi/psi2*o.con41*(8+3*eta2*(8+eta2)))
	o.c1 = drag * c2
	c3 := 0.0
	if ecc > 1e-4 {
		c3 = -2 * coef * tsi * (j3 / j2) * o.n * o.sinI / ecc
		o.meanDrag = -2. / 3 * coef * drag / eEta
	}
	o.periDrag = drag * c3 * math.Cos(o.peri)
	o.c4 = 2 * o.n * coef1 * o.a * left * (o.eta*(2+0.5*eta2) + ecc*(0.5+2*eta2) -
		j2*tsi/(o.a*psi2)*(-3*o.con41*(1-2*eEta+eta2*(1.5-0.5*eEta))+
			0.75*o.x1mth2*(2*eta2-eEta*(1+eta2))*math.Cos(2*o.peri)))
	o.c5 = 2 * coef1 * o.a * left * (1 + 2.75*(eta2+eEta) + eEta*eta2)

	k1 := 1.5 * j2 * inv2 * o.n
	k2 := 0.5 * k1 * j2 * inv2
	k3 := -0.46875 * j4 * inv2 * inv2 * o.n
	o.meanDot = o.n + 0.5*k1*root*o.con41 + 0.0625*k2*root*(13-78*cos2+137*cos4)
	o.periDot = -0.5*k1*(1-5*cos2) + 0.0625*k2*(7-114*cos2+395*cos4) + k3*(3-36*cos2+49*cos4)
	h := -k1 * o.cosI
	o.nodeDot = h + (0.5*k2*(4-19*cos2)+2*k3*(3-7*cos2))*o.cosI
	o.nodeDrag = 3.5 * left * h * o.c1
	o.xl = -0.25 * (j3 / j2) * o.sinI * (3 + 5*o.cosI) / max(1+o.cosI, 1.5e-12)
	o.ay = -0.5 * (j3 / j2) * o.sinI
	o.delmo = math.Pow(1+o.eta*math.Cos(o.mean), 3)
	o.sinMean = math.Sin(o.mean)
	o.t2 = 1.5 * o.c1
	if !o.simple {
		sq := o.c1 * o.c1
		o.d2 = 4 * o.a * tsi * sq
		t := o.d2 * tsi * o.c1 / 3
		o.d3 = (17*o.a + s) * t
		o.d4 = 0.5 * t * o.a * tsi * (221*o.a + 31*s) * o.c1
		o.t3 = o.d2 + 2*sq
		o.t4 = 0.25 * (3*o.d3 + o.c1*(12*o.d2+10*sq))
		o.t5 = 0.2 * (3*o.d4 + 12*o.c1*o.d3 + 6*o.d2*o.d2 + 15*sq*(2*o.d2+sq))
	}
	return o, nil
}

// at returns the position in km and the velocity in km/s, on axes that do not turn
// with the earth (TEME).
func (o *Orbit) at(when time.Time) (r, v vector, err error) {
	t := when.Sub(o.Epoch.Time).Minutes()
	t2 := t * t

	// What gravity and drag change over days.
	mean, peri := o.mean+o.meanDot*t, o.peri+o.periDot*t
	node := o.node + o.nodeDot*t + o.nodeDrag*t2
	shrink, rounder, ahead := 1-o.c1*t, o.Drag*o.c4*t, o.t2*t2
	if !o.simple {
		d := o.periDrag*t + o.meanDrag*(math.Pow(1+o.eta*math.Cos(mean), 3)-o.delmo)
		mean, peri = mean+d, peri-d
		shrink -= t2 * (o.d2 + t*(o.d3+t*o.d4))
		rounder += o.Drag * o.c5 * (math.Sin(mean) - o.sinMean)
		ahead += t2 * t * (o.t3 + t*(o.t4+t*o.t5))
	}
	a := o.a * shrink * shrink
	n := ke / math.Pow(a, 1.5)
	ecc := o.Eccentricity - rounder
	if !(a > 0 && ecc < 1 && ecc > -0.001) {
		return r, v, ErrDecay
	}
	ecc = max(ecc, 1e-6)
	mean += o.n * ahead

	// What changes with the turning of the ellipse.
	sin, cos := math.Sincos(peri)
	k := 1 / (a * (1 - ecc*ecc))
	ax, ay := ecc*cos, ecc*sin+k*o.ay
	u := math.Mod(mean+peri+k*o.xl*ax, 2*math.Pi)

	// Kepler's equation.
	e := u
	for range 10 {
		sin, cos = math.Sincos(e)
		d := (u - ay*cos + ax*sin - e) / (1 - cos*ax - sin*ay)
		e += min(max(d, -0.95), 0.95)
		if math.Abs(d) < 1e-12 {
			break
		}
	}
	sin, cos = math.Sincos(e)
	eCos, eSin := ax*cos+ay*sin, ax*sin-ay*cos
	el2 := ax*ax + ay*ay
	p := a * (1 - el2)
	if p < 0 {
		return r, v, ErrDecay
	}
	dist := a * (1 - eCos)
	outward, along := math.Sqrt(a)*eSin/dist, math.Sqrt(p)/dist
	b := math.Sqrt(1 - el2)
	sinU, cosU := a/dist*(sin-ay-ax*eSin/(1+b)), a/dist*(cos-ax+ay*eSin/(1+b))
	sin2, cos2 := 2*sinU*cosU, 1-2*sinU*sinU

	// What changes twice in each turn.
	k1 := 0.5 * j2 / p
	k2 := k1 / p
	dist = dist*(1-1.5*k2*b*o.con41) + 0.5*k1*o.x1mth2*cos2
	arg := math.Atan2(sinU, cosU) - 0.25*k2*o.x7thm1*sin2
	node += 1.5 * k2 * o.cosI * sin2
	incl := o.incl + 1.5*k2*o.cosI*o.sinI*cos2
	outward -= n * k1 * o.x1mth2 * sin2 / ke
	along += n * k1 * (o.x1mth2*cos2 + 1.5*o.con41) / ke
	if dist < 1 {
		return r, v, ErrDecay
	}

	sinU, cosU = math.Sincos(arg)
	sinN, cosN := math.Sincos(node)
	sinI, cosI := math.Sincos(incl)
	up := vector{-sinN*cosI*sinU + cosN*cosU, cosN*cosI*sinU + sinN*cosU, sinI * sinU}
	on := vector{-sinN*cosI*cosU - cosN*sinU, cosN*cosI*cosU - sinN*sinU, sinI * cosU}
	for i := range r {
		r[i] = dist * up[i] * earthKm
		v[i] = (outward*up[i] + along*on[i]) * earthKm * ke / 60
	}
	return r, v, nil
}
