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
// Frequency mapping: point p of Points maps linearly across [StartHz, StopHz]
// (band-0 default 0..2.9 GHz). Video-ADC mapping: the display covers an 80 dB
// window (8 divisions × 10 dB/div) from RefLevelDBm (top, full scale) down to
// RefLevelDBm-80 (bottom, zero); levels are clamped to that window.
type SweepEngine struct {
	Spectrum analog.SpectrumModel
	Detector analog.Detector
	StartHz  float64 // sweep start frequency
	StopHz   float64 // sweep stop frequency
	Points   int     // samples per sweep (401 on the 8593)

	// NoiseFloorDBm is the centre level of the displayed "grass" noise floor
	// added per point. It is raised onto the screen (vs the analog model's true
	// ~-90 dBm thermal floor, which is off-screen at a 0 dBm reference) so the
	// trace shows the classic noisy SA baseline. NoiseAmpDB is the peak random
	// variation added on top (per point), giving the grass its texture.
	NoiseFloorDBm float64
	NoiseAmpDB    float64

	// Tune, when TuneActive, derives the sweep CENTRE frequency from the
	// firmware's real YTO coil DACs (via analog.FrequencyModel) instead of the
	// fixed StartHz/StopHz — so the displayed spectrum tracks wherever the
	// firmware has actually tuned the YTO (★ 2026-07-12 A7 map; the machine
	// feeds Tune's DACs from HP8593AMMIO.YTOCoilDACs each sweep). The window is
	// [centre-SpanHz/2, centre+SpanHz/2], clamped to ≥0.
	//
	// SpanHz is the swept width. It stays a CONFIGURED value (band-0 default
	// 2.9 GHz) — the span→Hz DAC mapping is not yet reverse-engineered (a single
	// coil-DAC snapshot gives the centre; the analog ramp generates the span),
	// so only the CENTRE is DAC-derived today. See docs/A7_ANALOG_IO_BUS.md
	// "Still open" and freqAt.
	Tune analog.FrequencyModel
	// PosFunc supplies the firmware-authoritative sweep index (see DetectADC).
	PosFunc    PosProvider
	TuneActive bool
	SpanHz     float64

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
		Spectrum: analog.SpectrumModel{CalSignalOn: true, RBWHz: 1e6},
		Detector: analog.Detector{RefLevelDBm: 0},
		StartHz:  0,
		StopHz:   2.9e9,
		Points:   401,
		SpanHz:   2.9e9, // band-0 default swept width (see SpanHz doc)
		// Visible grass: centre ~10% up the 80 dB window (−72 dBm at 0 dBm ref)
		// with ±6 dB of per-point random texture. Seeded for reproducibility.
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

// window returns the effective [start, stop] sweep frequencies. When TuneActive
// (and the firmware has tuned the YTO — non-zero coil DACs), it derives the
// centre from the live DACs and applies SpanHz around it, clamped to ≥0; else
// it falls back to the fixed StartHz/StopHz. This is the one place the firmware
// tuning enters the frequency axis.
func (s *SweepEngine) window() (start, stop float64) {
	if s.TuneActive && (s.Tune.CoarseDAC != 0 || s.Tune.FineDAC != 0 || s.Tune.FMDAC != 0) {
		center := s.Tune.TunedHz()
		span := s.SpanHz
		if span <= 0 {
			span = s.StopHz - s.StartHz
		}
		start, stop = center-span/2, center+span/2
		if start < 0 {
			start = 0
		}
		return start, stop
	}
	return s.StartHz, s.StopHz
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
	if s.Points <= 1 {
		return start
	}
	return start + float64(p)/float64(s.Points-1)*(stop-start)
}

// bucketPeakDBm peak-detects the input spectrum across point p's frequency
// bucket (one point's worth of span). On a real analyzer the per-point detector
// captures the peak within the bucket as the sweep passes through, so a CW tone
// narrower than the point spacing still shows at its true level in the bucket
// that contains it (rather than being missed between point samples).
func (s *SweepEngine) bucketPeakDBm(p int) float64 {
	pts := s.Points
	start, stop := s.window()
	if pts <= 1 {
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
	for _, f := range s.Spectrum.Tones() {
		if math.Abs(f-center) <= bw/2 {
			peak(f)
		}
	}
	return best
}

// levelToADC maps an input level (dBm) to the 0..videoADCFull video-ADC count
// for the current reference level, clamped to the 80 dB display window.
func (s *SweepEngine) levelToADC(dBm float64) uint16 {
	frac := (dBm - (s.Detector.RefLevelDBm - 80)) / 80
	v := int(frac * videoADCFull)
	if v < 0 {
		v = 0
	}
	if v > videoADCFull {
		v = videoADCFull
	}
	return uint16(v)
}

// PosFunc, when set, provides the AUTHORITATIVE sweep position for DetectADC —
// the firmware's own trace-buffer store index (derived from the capture pointer
// A5 by the machine layer). This is the sweep-sync anchor: the former
// free-running s.pos counter advanced on EVERY 0xFFF200 read, but the IRQ1
// handler and background polls also read that register, so the counter walked
// ~3x faster than the store pointer and the whole spectrum slid horizontally
// at a rate proportional to the cycle rate (the "trace drifts" symptom).
// With PosFunc the served sample always matches the buffer slot the IRQ6
// handler is about to store to — drift is structurally impossible.
type PosProvider func() (index int, ok bool)

// DetectADC returns the video-ADC reading for the current sweep position.
// Position source: PosFunc (the firmware's own store index) when available and
// in-range; otherwise the legacy free-running counter (unit tests / headless
// probes without a machine).
func (s *SweepEngine) DetectADC() uint16 {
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
	sig := s.bucketPeakDBm(p) // spectrum: signals + the model's true thermal floor
	// Add the displayed grass: a random level around NoiseFloorDBm, power-summed
	// with the spectrum so a real tone rises cleanly above the noise.
	if s.rng != nil && s.NoiseAmpDB != 0 {
		grass := s.NoiseFloorDBm + s.rng.Float64()*s.NoiseAmpDB
		return s.levelToADC(s.video(p, sig, grass))
	}
	return s.levelToADC(s.video(p, sig, noSignalDBm))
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

// ADCAt returns the video-ADC count at sweep point p WITHOUT advancing the
// sweep position — for the CPU-polled sweep path (the firmware's 0x5f88x
// loops read the indirect-ADC result 0x9F per sample; the caller paces the
// point index from its samples-per-point state).
//
// The grass here is DETERMINISTIC PER POINT (a hash of p), NOT freshly random
// per sweep: the firmware erases the previous trace by re-drawing its polyline
// from the re-read buffer, so per-sweep-random grass makes every erase miss
// (values changed) and vertical residue accumulates across sweeps into a wall
// of bars. Stable per-point grass keeps draw and erase identical → a clean,
// stable trace (the real instrument's erase uses its saved display copy; until
// that copy path is modeled, stable grass is the faithful-looking equivalent).
func (s *SweepEngine) ADCAt(p int) uint16 {
	pts := s.Points
	if pts <= 0 {
		pts = 401
	}
	p = p % pts
	sig := s.bucketPeakDBm(p)
	if s.NoiseAmpDB != 0 {
		grass := s.NoiseFloorDBm + pointNoise(p)*s.NoiseAmpDB
		return s.levelToADC(s.video(p, sig, grass))
	}
	return s.levelToADC(s.video(p, sig, noSignalDBm))
}

// pointNoise hashes a point index to [0,1), the same on every sweep.
func pointNoise(p int) float64 {
	h := uint32(p)*2654435761 + 0x8593
	h ^= h >> 13
	h *= 0x5bd1e995
	h ^= h >> 15
	return float64(h&0xFFFF) / 65536
}

// center returns the frequency the analyzer is tuned to.
func (s *SweepEngine) center() float64 {
	if s.TuneActive && s.Tune != (analog.FrequencyModel{}) {
		return s.Tune.TunedHz()
	}
	return (s.StartHz + s.StopHz) / 2
}

// noSignalDBm stands for no power at all.
const noSignalDBm = -300

// video returns the detected level at sweep point p from the input spectrum
// level and the displayed noise, after the option cards in the signal path.
func (s *SweepEngine) video(p int, sig, grass float64) float64 {
	if s.nbw != nil {
		if rbw, ok := s.nbw.RBW(); ok {
			grass += 10 * math.Log10(rbw/s.Spectrum.RBWHz)
		}
	}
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
	adcInputRef    = 0x001 // +2 V reference
	adcInputGround = 0x100
	adcInputMid    = 0x300 // halfway between them
)

// Main converter readings. The firmware reports a fault unless ground reads
// 0x005-0x08C and the reference 0xBA4-0xFDF.
const (
	adcGround = 0x010
	adcRef    = 0xFC0
)

// MeasuringReference reports whether the converter input is a reference voltage
// instead of the video signal.
func (s *SweepEngine) MeasuringReference() bool {
	return s.adcInput&(adcInputMid|adcInputRef) != 0
}

// ConvertADC returns the main converter's 12-bit reading.
func (s *SweepEngine) ConvertADC() uint16 {
	switch {
	case s.adcInput&adcInputMid == adcInputMid:
		return (adcGround + adcRef) / 2
	case s.adcInput&adcInputGround != 0:
		return adcGround
	case s.adcInput&adcInputRef != 0:
		return adcRef
	}
	return uint16(adcGround + int(s.DetectADC())*(adcRef-adcGround)/videoADCFull)
}

const fastVideoFull = 0x3FF

// FastVideo returns what a fast time-domain converter sees, 0 to 0x3FF, t
// seconds into a zero-span sweep. n numbers the sample.
func (s *SweepEngine) FastVideo(t float64, n int) uint16 {
	switch {
	case s.adcInput&adcInputGround != 0:
		return 0
	case s.adcInput&adcInputRef != 0:
		return fastVideoFull
	}
	level := s.inputDBm(s.center())
	if s.NoiseAmpDB != 0 {
		level = powerSumDBm(level, s.NoiseFloorDBm+pointNoise(n)*s.NoiseAmpDB)
	}
	if s.gate != nil && !s.gate.OpenDuring(t, t) {
		level = noSignalDBm
	}
	return s.levelToADC(level) * 2
}

// inputDBm returns the level at the detector when tuned to f.
func (s *SweepEngine) inputDBm(f float64) float64 {
	spectrum := s.Spectrum
	if s.nbw != nil {
		if rbw, ok := s.nbw.RBW(); ok {
			spectrum.RBWHz = rbw
		}
	}
	level := spectrum.LevelDBm(f)
	if s.tg != nil && s.tg.Through && s.tg.On() {
		level = powerSumDBm(level, s.tg.LevelDBm())
	}
	return level
}

// LevelAt returns the modelled input level (dBm) at sweep point p — for tests
// and trace-buffer rendering without mutating sweep position.
func (s *SweepEngine) LevelAt(p int) float64 { return s.bucketPeakDBm(p) }
