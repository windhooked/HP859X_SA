# Display investigation: running ledger

What is known about the 8593 display and what has been ruled out, so that nobody
works it out twice. The command reference is
[HD63484_DRAWING_COMMANDS.md](HD63484_DRAWING_COMMANDS.md). Earlier versions of this
file, with the full history, are in git.

## State (2026-12-26)

The picture agrees with the photograph of the real 8593E
([8593E_disp.jpeg](8593E_disp.jpeg)) in layout, text, softkeys, grid dots, box, logo
and trace. The FREQUENCY menu and CAL DISP also draw completely.

Every fault that was left came from drawing in our own way instead of following the
chip's pixel rules. They went when `draw.go` was rewritten to those rules:

| Fault | Cause |
|---|---|
| Picture 8 pixels too far right; first letter of left labels missing; last softkey letter wrapped to the left edge | the word lost per line in the board's video pipeline |
| `g p q y j` drawn as blocks, softkey underlines missing | first two glyph rows taken for colours |
| Old text left behind (`GHz Hz`) | SCLR clipped to the graph; it has no area mode |
| Grid dots too far apart | pattern end (`Pr07`) ignored |
| Dotted logo, stray arrows at the box edges | `CL0` ignored |
| Stray lines left of the box | drawing in colour 0 lit pixels instead of erasing them |
| Text missing or stale in some renders | rendering an old snapshot of the frame buffer |
| "0x4400 background pattern" | never existed: `0x4400` is RD, from the RAM test |

One fault was not in the display. The trace rose from the bottom of the screen at
the left edge because the emulated sweep started before the firmware asked for it,
and the firmware clears the first point while it sets a sweep up. `driveSweepCycle`
now runs a sweep only while the run bit (3) in `0xFFF300` is set. `ADC-TIME FAIL`
was also a sweep fault, not a display one: see [POST_SELFTEST.md](POST_SELFTEST.md).

## Established

- **2 bits per pixel**: `CCR=0x0180`, 8 pixels per word, `MWR1`=64 words = 512 pixels,
  `SP1`=256 lines. Colour 1 is text and graticule, colour 2 is the trace.
- **One screen**: only the Base screen is used. `SAR1=0xFFFFF` (−1); with the lost
  word, the picture starts at address 0.
- **The skew is a fit to evidence, not a schematic value.** `OMR=0xC588` sets the
  DISP skew field to 1. The manual counts that in memory cycles. One word is what
  makes 40 label pixels + 400 graph + 72 right-hand pixels fill the 512-pixel line,
  as in the photograph.
- **Erase and draw move together**: the trace is erased 8 pixels ahead of drawing.
- **The active function area has no grid behind it** once it has been used. The
  firmware erases that block and does not redraw the grid.

## Sweep-sync anchor: the horizontal trace drift (2026-07-24, SOLVED)
- Symptom (GUI): the whole spectrum slid horizontally, continuously, rate
  proportional to emulated-cycle rate. NOT the frequency window: the YTO coil
  DACs are STATIC during natural runs (TestDACDriftDiag — no ramp, no walk).
- Root: BOTH sample paths used free-running counters. DetectADC advanced its
  index on EVERY 0xFFF200 read, but the IRQ1 handler + background polls also
  read f200 — measured ~3.2x faster than the store pointer A5 advanced
  (TestPollSyncDiag) → the served spectrum position walked relative to the
  buffer slot being stored → horizontal slide. The polled-video hook had the
  same shape (polledReads/spp modulo counter).
- Fix: SweepEngine.PosFunc — the machine serves f200 reads by the FIRMWARE'S
  OWN store index, (A5 − 0x2FD508)/2, whenever A5 points inside the trace
  buffer (Machine.traceBufIndex; same anchor tried first in the polled hook).
  The sample always matches the slot about to be written; drift is
  structurally impossible. Verified: enginePos tracks A5 in lockstep, wraps
  cleanly per sweep; longrun render = thin single floor + stable CAL peak.

## Ruled out: do not propose again

- CRT persistence as the cause of old traces staying on screen.
- Moving the trace or the graticule to another buffer.
- A second screen or `0x4400` pattern laid over the picture.
- Treating SCLR's AND as "clear everything", or as dithering.
- Showing a snapshot of the last complete frame.

## Open

- **Brightness.** Colours 1, 2 and 3 are drawn equally bright. Whether the real unit
  shows them at different levels needs a close-up photograph.
