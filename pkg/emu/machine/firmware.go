package machine

import (
	"encoding/binary"

	"github.com/windhooked/HP859X_SA/internal/emutest"
	"github.com/windhooked/HP859X_SA/pkg/emu/cpu"
)

// firmware holds the addresses that differ between firmware versions. The
// emulated hardware is the same for all of them, but it needs some of the
// firmware's variables, for example to know how long a sweep should take.
type firmware struct {
	date             string         // as REV? returns it
	resetSP, resetPC uint32         // the start of the ROM, which identifies the version
	battery          uint32         // battery-backed settings and calibration data
	calibration      uint32         // working copy of the calibration data
	calFetchStatus   uint32         // nonzero when CAL FETCH rejects the stored data
	traceBuffer      uint32         // pointer to the first point of the trace being taken
	sweepTime        uint32         // microseconds
	settings         uint32         // word with the trigger mode in bits 11-13
	sweepConfig      uint32         // bit 15 is clear while a fast converter takes the sweep
	segment          uint32         // number of the sweep segment in progress
	segmented        uint32         // negative if the span has several segments
	segmentTimes     uint32         // microseconds
	segmentStarts    uint32         // first point of each segment
	loops            []emutest.Loop // start-up tests to cut short, if not the LoopBreaker's own
}

var firmwares = []firmware{
	{
		date: "980615", resetSP: 0xFF948A, resetPC: 0x1B34,
		battery: 0x2FC000, calibration: 0xFF9EB6, calFetchStatus: 0xFFB1FA,
		traceBuffer: 0xFF9552, sweepTime: 0xFFB0A2, settings: 0xFFB072,
		sweepConfig: 0xFFA9A0, segment: 0xFFB0C8, segmented: 0xFFADC4,
		segmentTimes: 0xFFAEA0, segmentStarts: 0xFFAE88,
	},
	{
		date: "940822", resetSP: 0xFF95EE, resetPC: 0x1AEC,
		battery: 0x200000, calibration: 0xFFA018, calFetchStatus: 0xFFB282,
		traceBuffer: 0xFF96B6, sweepTime: 0xFFB128, settings: 0xFFB0F8,
		sweepConfig: 0xFFAA2A, segment: 0xFFB14E, segmented: 0xFFAE4E,
		segmentTimes: 0xFFAF2A, segmentStarts: 0xFFAF12,
		loops: []emutest.Loop{
			{Lo: 0x3B8E, Hi: 0x3BAE, Reg: cpu.D0},                // ROM checksum
			{Lo: 0x3DC8, Hi: 0x3E3A, Reg: cpu.A2, Val: 0xFFBFFE}, // RAM test
		},
	},
}

// firmwareOf identifies a ROM image. An unknown one gets the addresses of 980615.
func firmwareOf(rom []byte) *firmware {
	if len(rom) >= 8 {
		sp, pc := binary.BigEndian.Uint32(rom), binary.BigEndian.Uint32(rom[4:])
		for i := range firmwares {
			if f := &firmwares[i]; f.resetSP == sp && f.resetPC == pc {
				return f
			}
		}
	}
	return &firmwares[0]
}
