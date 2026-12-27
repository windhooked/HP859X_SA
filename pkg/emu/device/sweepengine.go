package device

import (
	"math"
	"math/rand"

	"github.com/windhooked/HP859X_SA/pkg/emu/analog"
)

// SweepEngine produces the video-ADC reading the firmware samples at 0xFFF200
// for each point of a trace sweep, using the semi-physical analog model
// (pkg/emu/analog): a frequency-domain input spectrum (thermal noise floor + the
// internal 300 MHz CAL signal + injected tones) shaped by the detector into the
// raw video-ADC count.
//
// This replaces the earlier hand-tuned `sweepDetector` placeholder (a bare
// Gaussian bump) so the trace data is faithful: a real CAL peak at 300 MHz and a
// noise floor at the modelled level. The firmware reads 0xFFF200 once per
// ADC_SYNC during a sweep (IRQ6 capture handler), storing each count into the
// trace buffer; SweepEngine.DetectADC supplies that count and advances the
// sweep position.
//
// Frequency mapping: the points of a sweep, or of one segment of a multi-band
// sweep, map linearly across the window (see window). The converter's range is
// the height of the screen, from the reference level down; see analog.Detector.
type SweepEngine struct {
	Spectrum analog.SpectrumModel
	Detector analog.Detector
	StartHz  float64 // sweep start frequency
	StopHz   float64 // sweep stop frequency
	Points   int     // samples per sweep (401 on the 8593)

	// NoiseFloorDBm is the lowest level of the displayed noise, in a 1 MHz
	// bandwidth with 10 dB of input attenuation. NoiseAmpDB is how far above it
	// each point can be.
	NoiseFloorDBm float64
	NoiseAmpDB    float64

	// LossDB is the loss ahead of the IF: input attenuation and extra mixer loss.
	// It raises the displayed noise.
	LossDB float64

	// MixerLossDB is the high band mixer's loss from a bias that is off. It lowers
	// signals but not the displayed noise.
	MixerLossDB float64

	// Flatness is the loss that varies with frequency, or nil. It lowers signals
	// but not the displayed noise, which comes from the IF.
	Flatness *FlatnessTable
	// PeakOffset is how much too high the peak detector reads, as a share of the
	// screen height.
	PeakOffset float64

	// Tune is the first LO as the firmware has set it. While TuneActive is true
	// it decides the swept window; otherwise StartHz and StopHz do.
	Tune       analog.FrequencyModel
	TuneActive bool
	// PosFunc supplies the firmware-authoritative sweep index (see DetectADC).
	PosFunc PosProvider
	// Segment returns the first point and the number of points of the sweep
	// segment in progress. Nil means the segment is the whole trace.
	Segment func() (first, points int)

	// Monitor returns the height on the screen of the A7 board's monitor line at
	// a sweep point.
	Monitor func(point int) float64

	// SweepTime returns the time for one sweep, in seconds.
	SweepTime func() float64

	// Option cards in the signal path; see video.
	gate *GateCard
	qp   *QuasiPeakCard
	nbw  *NarrowBandCard
	tg   *TrackingGenerator

	adcInput uint16 // last word written to 0xFFF200

	// Quasi-peak output for the last point, which may be read more than once.
	qpPoint int
	qpLevel float64

	pos int        // current sweep position (advances per DetectADC)
	rng *rand.Rand // per-point noise generator (seeded → reproducible)
}

// videoADCFull is the full-scale 0xFFF200 video-ADC reading (top of screen).
// The detector ADC is ~9-bit; the firmware scales the count into measurement
// units itself, so only the relative shape (peak vs floor) matters here.
const videoADCFull = 0x1FF

// NewSweepEngine returns a SweepEngine wired to the analog model with band-0
// defaults: 0..2.9 GHz span, 0 dBm reference level, the 300 MHz CAL signal on,
// 1 MHz RBW, 401 points — so a freshly-swept trace shows the CAL peak.
func NewSweepEngine() *SweepEngine {
	return &SweepEngine{
		Spectrum:      analog.SpectrumModel{CalSignalOn: true, RBWHz: 1e6},
		Detector:      analog.Detector{RefLevelDBm: 0},
		StartHz:       0,
		StopHz:        2.9e9,
		Points:        401,
		LossDB:        nominalAttenDB,
		NoiseFloorDBm: -72,
		NoiseAmpDB:    6,
		rng:           rand.New(rand.NewSource(0x8593)),
		qpPoint:       -1,
	}
}

// Window returns the effective [start, stop] sweep frequencies (the DAC-derived
// window when TuneActive, else the fixed StartHz/StopHz) — for diagnostics and
// the GUI frequency-axis labels.
func (s *SweepEngine) Window() (start, stop float64) { return s.window() }

// window returns the start and stop frequencies of the sweep segment in
// progress. In zero span they are equal.
func (s *SweepEngine) window() (start, stop float64) {
	if s.TuneActive {
		center, span := s.Tune.TunedHz(), s.Tune.SpanHz()
		return center - span/2, center + span/2
	}
	return s.StartHz, s.StopHz
}

// segment returns the points that the window covers.
func (s *SweepEngine) segment() (first, points int) {
	if s.Segment != nil {
		if first, points = s.Segment(); points > 0 {
			return first, points
		}
	}
	return 0, s.Points
}

// SetSignals validates and installs the injected CW tones (the signal
// boundary/limit check). A signal whose frequency is outside the sweep span
// [StartHz, StopHz] is DROPPED — it cannot appear in any point bucket — and its
// amplitude is clamped to the display window [RefLevelDBm-80, RefLevelDBm].
// Returns how many signals were dropped for being out of band.
func (s *SweepEngine) SetSignals(sigs []analog.Signal) (dropped int) {
	lo, hi := s.Detector.RefLevelDBm-80, s.Detector.RefLevelDBm
	start, stop := s.window()
	valid := make([]analog.Signal, 0, len(sigs))
	for _, sig := range sigs {
		if sig.Hz < start || sig.Hz > stop {
			dropped++
			continue
		}
		if sig.DBm > hi {
			sig.DBm = hi
		}
		if sig.DBm < lo {
			sig.DBm = lo
		}
		valid = append(valid, sig)
	}
	s.Spectrum.Signals = valid
	return dropped
}

// freqAt returns the centre input frequency tuned at sweep point p.
func (s *SweepEngine) freqAt(p int) float64 {
	start, stop := s.window()
	first, points := s.segment()
	if points <= 1 {
		return start
	}
	return start + float64(p-first)/float64(points-1)*(stop-start)
}

// bucketPeakDBm peak-detects the input spectrum across point p's frequency
// bucket (one point's worth of span). On a real analyzer the per-point detector
// captures the peak within the bucket as the sweep passes through, so a CW tone
// narrower than the point spacing still shows at its true level in the bucket
// that contains it (rather than being missed between point samples).
func (s *SweepEngine) bucketPeakDBm(p int) float64 {
	_, pts := s.segment()
	start, stop := s.window()
	if pts <= 1 || start == stop {
		return s.inputDBm(start)
	}
	bw := (stop - start) / float64(pts-1) // bucket width
	center := s.freqAt(p)
	best := s.inputDBm(center)
	peak := func(f float64) {
		if l := s.inputDBm(f); l > best {
			best = l
		}
	}
	const sub = 32
	for i := 0; i <= sub; i++ {
		peak(center - bw/2 + bw*float64(i)/sub)
	}
	// A narrow filter can miss a tone between those steps.
	for _, f := range s.Spectrum.Tones(center) {
		if math.Abs(f-center) <= bw/2 {
			peak(f)
		}
	}
	return best
}

// levelToADC maps an input level (dBm) to the 0..videoADCFull video-ADC count.
func (s *SweepEngine) levelToADC(dBm float64) uint16 {
	return uint16(min(s.Detector.Height(dBm), 1) * videoADCFull)
}

// PosFunc, when set, provides the AUTHORITATIVE sweep position for DetectADC —
// the firmware's own trace-buffer store index (derived from the capture pointer
// A5 by the machine layer). This is the sweep-sync anchor: the former
// free-running s.pos counter advanced on EVERY 0xFFF200 read, but
// background polls also read that register, so the counter walked
// ~3x faster than the store pointer and the whole spectrum slid horizontally
// at a rate proportional to the cycle rate (the "trace drifts" symptom).
// With PosFunc the served sample always matches the buffer slot the IRQ6
// handler is about to store to — drift is structurally impossible.
type PosProvider func() (index int, ok bool)

// DetectADC returns the video-ADC reading for the current sweep position.
// Position source: PosFunc (the firmware's own store index) when available and
// in-range; otherwise the legacy free-running counter (unit tests / headless
// probes without a machine).
func (s *SweepEngine) DetectADC() uint16 { return s.levelToADC(s.detect()) }

// detect returns the detected level at the current sweep position.
func (s *SweepEngine) detect() float64 {
	p := s.point()
	sig := s.bucketPeakDBm(p) // spectrum: signals + the model's true thermal floor
	// Add the displayed grass: a random level around NoiseFloorDBm, power-summed
	// with the spectrum so a real tone rises cleanly above the noise.
	if s.rng != nil && s.NoiseAmpDB != 0 {
		return s.video(p, sig, s.noiseDBm(s.rng.Float64()))
	}
	return s.video(p, sig, noSignalDBm)
}

// point returns the current sweep position.
func (s *SweepEngine) point() int {
	pts := s.Points
	if pts <= 0 {
		pts = 401
	}
	p := -1
	if s.PosFunc != nil {
		if idx, ok := s.PosFunc(); ok {
			p = idx % pts
			s.pos = idx // keep the legacy counter trailing the true position
		}
	}
	if p < 0 {
		p = s.pos % pts
		s.pos++
	}
	return p
}

// noiseRefHz is the bandwidth NoiseFloorDBm applies to.
const noiseRefHz = 1e6

// noiseDBm returns the displayed noise; texture, 0 to 1, varies it.
func (s *SweepEngine) noiseDBm(texture float64) float64 {
	return s.NoiseFloorDBm + texture*s.NoiseAmpDB +
		10*math.Log10(s.rbw()/noiseRefHz) + s.LossDB - nominalAttenDB
}

// rbw returns the resolution bandwidth in circuit, in hertz.
func (s *SweepEngine) rbw() float64 {
	if s.nbw != nil {
		if hz, ok := s.nbw.RBW(); ok {
			return hz
		}
	}
	return s.Spectrum.RBWHz
}

// powerSumDBm returns 10·log10(10^(a/10) + 10^(b/10)) — the dBm level of two
// incoherent contributions summed in linear power.
func powerSumDBm(a, b float64) float64 {
	return 10 * math.Log10(math.Pow(10, a/10)+math.Pow(10, b/10))
}

// Reset rewinds the sweep position (retrace).
func (s *SweepEngine) Reset() { s.pos = 0 }

// Pos returns the engine's current sequential sweep position (DetectADC
// consumer index) — for sweep-sync diagnostics.
func (s *SweepEngine) Pos() int { return s.pos }

// sampleNoise hashes a sample number to [0,1), the same on every sweep.
func sampleNoise(p int) float64 {
	h := uint32(p)*2654435761 + 0x8593
	h ^= h >> 13
	h *= 0x5bd1e995
	h ^= h >> 15
	return float64(h&0xFFFF) / 65536
}

// noSignalDBm stands for no power at all.
const noSignalDBm = -300

// video returns the detected level at sweep point p from the input spectrum
// level and the displayed noise, after the option cards in the signal path.
func (s *SweepEngine) video(p int, sig, grass float64) float64 {
	level := powerSumDBm(sig, grass)
	dwell := s.dwell()
	if s.gate != nil && !s.gate.OpenDuring(float64(p)*dwell, float64(p+1)*dwell) {
		level = noSignalDBm
	}
	if s.qp == nil || !s.qp.On() {
		return level
	}
	if p != s.qpPoint {
		if p < s.qpPoint {
			s.qp.reset()
		}
		s.qpPoint = p
		s.qpLevel = s.qp.Detect(level, dwell)
	}
	return s.qpLevel
}

// dwell returns the time spent on each sweep point, in seconds.
func (s *SweepEngine) dwell() float64 {
	if s.SweepTime == nil || s.Points <= 0 {
		return 0
	}
	return s.SweepTime() / float64(s.Points)
}

// Converter input select, from writes to 0xFFF200. With none of these set the
// input is the video signal. The firmware measures ground and the +2 V reference
// to scale the trace: ground is the bottom of the screen and +2 V the top.
const (
	adcInputRef     = 0x001 // +2 V reference
	adcInputGround  = 0x100
	adcInputMonitor = 0x200 // the A7 board's monitor line
	adcInputMid     = 0x300 // halfway between them

	adcDetector = 0x1C00 // detector select
	adcPeak     = 0x1000 // positive peak
)

// Main converter readings. The firmware reports a fault unless ground reads
// 0x005-0x08C and the reference 0xBA4-0xFDF. The room above the reference lets
// CAL AMP see that a signal is off the top of the screen (ROM 0x484C2).
const (
	adcGround = 0x010
	adcRef    = 0xDC0
	adcMax    = 0xFFF
)

// ConvertADC returns the main converter's 12-bit reading.
func (s *SweepEngine) ConvertADC() uint16 {
	switch {
	case s.adcInput&adcInputMid == adcInputMid:
		return (adcGround + adcRef) / 2
	case s.adcInput&adcInputGround != 0:
		return adcGround
	case s.adcInput&adcInputRef != 0:
		return adcRef
	case s.adcInput&adcInputMonitor != 0 && s.Monitor != nil:
		h := min(max(s.Monitor(s.point()), 0), 1)
		return uint16(math.Round(adcGround + h*(adcRef-adcGround)))
	}
	h := s.Detector.Height(s.detect())
	if s.adcInput&adcDetector == adcPeak {
		h = max(h+s.PeakOffset, 0)
	}
	return uint16(min(math.Round(adcGround+h*(adcRef-adcGround)), adcMax))
}

const fastVideoFull = 0x3FF

// fastVideoSteps is how many instants within a sample's period the peak
// detectors of the fast converters look at.
const fastVideoSteps = 4

// FastVideo returns what a fast time-domain converter reads, 0 to 0x3FF.
func (s *SweepEngine) FastVideo(at FastSample) uint16 {
	switch {
	case s.adcInput&adcInputGround != 0:
		return 0
	case s.adcInput&adcInputRef != 0:
		return fastVideoFull
	}
	level := s.fastLevel(at, 0)
	if at.Detector != DetectSample {
		for i := 1; i < fastVideoSteps; i++ {
			if l := s.fastLevel(at, i); at.Detector == DetectNegative {
				level = min(level, l)
			} else {
				level = max(level, l)
			}
		}
	}
	return uint16(min(s.Detector.Height(level), 1) * fastVideoFull)
}

// fastLevel returns the level at one of the steps within a sample.
func (s *SweepEngine) fastLevel(at FastSample, step int) float64 {
	part := float64(step) / fastVideoSteps
	if t := at.Time + part*at.Period; s.gate != nil && !s.gate.OpenDuring(t, t) {
		return noSignalDBm
	}
	start, stop := s.window()
	f := (start + stop) / 2
	if _, points := s.segment(); start != stop && at.Total > 0 && points > 1 {
		// The ramp ends at the last point, and the samples after it.
		ramp := (float64(at.N) + part) / float64(at.Total) * float64(points) / float64(points-1)
		f = start + min(max(ramp, 0), 1)*(stop-start)
	}
	level := s.inputDBm(f)
	if s.NoiseAmpDB != 0 {
		level = powerSumDBm(level, s.noiseDBm(sampleNoise(at.N*fastVideoSteps+step)))
	}
	return level
}

// inputDBm returns the level at the detector when tuned to f.
func (s *SweepEngine) inputDBm(f float64) float64 {
	spectrum := s.Spectrum
	spectrum.RBWHz = s.rbw()
	if s.nbw != nil {
		if s.nbw.calibrating() {
			// Its level is not known, only that the firmware's settings put it on the screen.
			const belowTopDB = 3
			return s.Detector.RefLevelDBm - belowTopDB - s.nbw.calLossDB()
		}
		spectrum.Shape = s.nbw.shape()
	}
	level := spectrum.LevelDBm(f) - s.MixerLossDB
	if s.TuneActive {
		level -= s.Tune.PreselectorLossDB(f)
	}
	if s.tg != nil && s.tg.Through && s.tg.On() {
		level = powerSumDBm(level, s.tg.LevelDBm())
	}
	if s.Flatness != nil {
		level -= s.Flatness.At(f)
	}
	return level
}

// LevelAt returns the modelled input level (dBm) at sweep point p — for tests
// and trace-buffer rendering without mutating sweep position.
func (s *SweepEngine) LevelAt(p int) float64 { return s.bucketPeakDBm(p) }
