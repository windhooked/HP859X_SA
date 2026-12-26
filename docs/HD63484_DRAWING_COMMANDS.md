# HD63484 ACRTC — screen drawing commands & the hp-logo routine

Reference for the HD63484 drawing-command stream as the 8593 Rev L firmware
emits it and as [pkg/emu/device/hd63484/](../pkg/emu/device/hd63484/) decodes it.
Opcodes and decode behaviour are sourced from the implementation
([parser.go](../pkg/emu/device/hd63484/parser.go),
[draw.go](../pkg/emu/device/hd63484/draw.go),
[area_ops.go](../pkg/emu/device/hd63484/area_ops.go)), checked against the manual,
MAME and the command stream of a whole boot. Chip-level architecture and the
host MMIO interface are in [pkg/emu/device/hd63484/doc.go](../pkg/emu/device/hd63484/doc.go);
the Hitachi manual is [docs/hd63484_um.txt](hd63484_um.txt).

The firmware drives the chip through three byte ports (8593 addresses):
`0xFFF5FC` address/command, `0xFFF5FD` status, `0xFFF5FE` data. A draw is one
**command word** (opcode in the high bits) followed by a fixed or variable run of
**parameter words** poured into the data port. The parser is a state machine —
each multi-word command has its own `decoderState` so parameter words are never
mistaken for the next opcode.

---

## 1. Coordinate system

- **Firmware coordinates are Y-up**: Y increases upward, and `calcOffset` subtracts
  it, so a high firmware Y is the top of the screen.
- **The display is 2 bits per pixel** (`CCR=0x0180`), 8 pixels per word. Colour 1 is
  text and graticule, colour 2 the trace, so each can be erased without the other.
- **The visible window** is firmware X −40…471, Y −22…233: 512×256 pixels from frame
  buffer address 0. `SAR1` is −1, and one word per line is lost in the board's video
  pipeline (`externalSkew` in [scanout.go](../pkg/emu/device/hd63484/scanout.go)).
- **The drawing origin (ORG)** is programmed once at init: the firmware sends
  `ORG 0x4003, 0xa450` → `orgDN=1, orgDPA=0x3a45`. All draw coordinates are
  relative to this origin.
- **Pen** = current (X, Y). MOVE commands relocate it without drawing; LINE/RECT/
  POLY commands draw from the pen and leave it at the endpoint, **without drawing
  the endpoint**; DOT plots at it. The firmware ends figures with a DOT.
- **The graph (graticule) box** sits at firmware X ∈ [0..400], Y ∈ [0..209].
  Content **left of X=0 is the left label column** (REF / PEAK / LOG / …) — so the
  hp logo and those labels live at **negative firmware-X**. Content **above
  Y=209** is the top status band.

---

## 2. Command set

| Opcode | Mnemonic | Args | Effect | Firmware use |
|---|---|---|---|---|
| `0x0000` | NOP | 0 | none | |
| `0x0400` | ORG | 2 | set the drawing origin | init |
| `0x0800`+r | WPR | 1 | write parameter register r | heavy |
| `0x0C00`+r | RPR | 0 | parameter register r → read FIFO | `Pr05` after each trace piece |
| `0x1800`+n | WPTN | count + rows | load pattern RAM from row n | every glyph and line style |
| `0x4400` | RD | 0 | word at RWP → read FIFO, RWP+1 | power-on RAM test (32,768 times) |
| `0x4800` | WT | 1 | word → RWP, RWP+1 | |
| `0x5800` | CLR | data, w−1, h−1 | fill a word block at RWP | RAM test, screen clear |
| `0x5C00`+op | SCLR | data, w−1, h−1 | combine a word block at RWP, under the mask | all erasing |
| `0x8000` / `0x8400` | AMOVE / RMOVE | 2 | move the pen | heavy |
| `0x8800` / `0x8C00` | ALINE / RLINE | 2 | line | grid, logo |
| `0x9000` / `0x9400` | ARCT / RRCT | 2 | rectangle outline | graph box |
| `0x9800` / `0x9C00` | APLL / RPLL | count + 2·N | polyline | trace, markers, logo |
| `0xA000` / `0xA400` | APLG / RPLG | count + 2·N | polygon | |
| `0xA800` | CRCL | 1 | circle | |
| `0xC000` / `0xC400` | AFRCT / RFRCT | 2 | filled rectangle | |
| `0xCC00` | DOT | 0 | one pixel at the pen | ends figures |
| `0xD000`+dir | PTN | size | draw a cell of pattern RAM | every glyph |

ELPS, the arcs, PAINT, RPTN and SCAN are framed but not modelled, and panic if they
appear. So does any other opcode. The firmware has emitted none of them so far.

### 2.1 How a pixel is drawn

The low byte of every graphic command holds `AREA:3 COL:2 OPM:3`. Each pixel goes
through the same steps (`plot` in [draw.go](../pkg/emu/device/hd63484/draw.go)):

1. **Pattern.** One bit of pattern RAM is taken at the pattern pointer. The pointer
   scans from `PSX,PSY` (`Pr06`) to `PEX,PEY` (`Pr07`) and then starts again. Lines
   use one row; PTN and filled rectangles use the block.
2. **Colour.** COL 00 uses `CL0` for a 0 bit and `CL1` for a 1 bit. COL 01 and 10
   leave the pixel alone for a 0 or a 1 bit.
3. **Area.** AREA 010 (`0x40`) draws only inside the rectangle in `Pr08`–`Pr0B`.
4. **Operation.** OPM 0 replaces, 1 ORs, 2 ANDs, 3 EORs; 4–7 replace conditionally.

What that means on this screen:

| Seen on screen | Programmed as |
|---|---|
| Vertical grid lines, a dot every 5 pixels | pattern `0001`, `Pr07=0040` (`PEX=4`) |
| Horizontal grid lines, a dot every 4 pixels | pattern `1111`, `Pr07=00F0` |
| Solid box and hp logo, although the pattern is `CCCC` | `CL0 = CL1 = 5555` |
| Reverse-video softkey | `CL0` and `CL1` swapped |
| Marker or edge mark removed | redrawn with `CL0 = CL1 = 0` |
| Trace over text | `CL1=AAAA`, OPM 1 (OR) |

The pattern pointer keeps its place between commands. The firmware reads it back
with RPR after each piece of a trace and restores it before the next (ROM `0xCC18`),
separately for traces A, B and C.

### 2.2 Erasing

SCLR with AND keeps one plane: `AND 5555` erases the trace and `AND AAAA` the text.
The mask register limits text erases to whole pixels where a cell does not start on
a word. SCLR has no area mode: the area registers stay set to the graph while text
outside it is erased.

The trace is erased one word (8 pixels) at a time just ahead of where it is drawn,
so the frame buffer always holds a complete picture apart from that gap.

### 2.3 Text

A glyph is a 10-row WPTN followed by `PTN 0907`, an 8×10 cell. Rows run bottom to
top: two rows for descenders and underlines, then eight for the body. Bit 0 is the
leftmost pixel.

---

## 3. How one display frame is composed

Order observed in a live operating-display capture (`screens/crt_*.txt`):

```
5c02 5555 0000 00d1     SCLR — erase the trace in the next 8 columns
1800 0001 ffff          WPTN count=1 — all-ones line pattern
0805 0000               WPR Pr05 = 0, pattern pointer to the start
8000 0187 000a          AMOVE to the trace start
9841 0008 …             APLL ×8 — a trace segment (AREA bit set → clipped to graph)
…                       (401-vertex trace polyline, X stepping 0→400)
9401 0190 00c8          RRCT 400×200 — the graticule box outline
1800 000a …             WPTN count=10 — text glyphs (REF / PEAK / labels / readouts)
…                       (the hp logo — see §4)
```

The first four lines repeat across the graph; the rest is drawn when it changes. The
trace is clipped to the graph (AREA 010). Text, box and logo are not.

---

## 4. The hp-logo drawing routine

The Hewlett-Packard **italic "hp" logo** in the top-left corner is drawn every
frame as a short vector routine at firmware **X ∈ [−40..−26], Y ∈ [216..225]**
(negative X = left label column; high Y = top of screen). The exact captured
command stream and its decode:

```
8000 ffd8 00da   AMOVE(-40, 218)              pen → (-40,218)
8c00 0007 0007   RLINE(+7, +7)      → seg     (-40,218)→(-33,225)   ┐ "h" ascender
8400 fffd fffd   RMOVE(-3, -3)      PEN-UP     → (-36,222)          │ ← gap (intentional)
8c00 0004 0000   RLINE(+4,  0)      → seg     (-36,222)→(-32,222)   │ "h" bowl top
8c00 fffc fffc   RLINE(-4, -4)      → seg     (-32,222)→(-36,218)   │ "h" bowl diagonal
cc00             DOT               → pixel    (-36,218)             ┘
8400 0000 fffe   RMOVE(0, -2)       PEN-UP     → (-36,216)          ← gap (intentional)
9c00 0004        RPLL count=4                                       ┐ the "p"
   0006 0006        v1 (+6,+6)      → seg     (-36,216)→(-30,222)   │
   0004 0000        v2 (+4, 0)      → seg     (-30,222)→(-26,222)   │
   fffc fffc        v3 (-4,-4)      → seg     (-26,222)→(-30,218)   │
   fffc 0000        v4 (-4, 0)      → seg     (-30,218)→(-34,218)   ┘
```

Rendered shape (firmware coords, Y-up — top row is high Y):

```
.......#.......    h-ascender top
......#........
.....#.........
....#####.#####    h-bowl-top  +  p-top
...#...#.#...#.
..#...#.#...#..
.#...#.#...#...
#...#.#####....    h-bowl-bottom + p-bottom
.....#.........
....#..........    h-ascender bottom
```

The gaps between strokes are the firmware's own pen-up moves. The strokes are solid
because both colour registers are `5555`. The result matches the photograph of the
real unit, [8593E_disp.jpeg](8593E_disp.jpeg).

---

## 5. Diagnostic tooling

- `Chip.RenderScanoutByCmd()` colours each pixel by the command that lit it.
- `Chip.StartCmdCapture()` / `CmdCapture()` record the command stream. Feeding it to a
  fresh `Chip` redraws a whole boot in under 0.1 s, which is the quickest way to try
  a change.
- `Chip.EnableLineLog()`, `EnableDotLog()` and `ClearLog` record single operations.
- [draw_test.go](../pkg/emu/device/hd63484/draw_test.go) has a test for each rule above.
