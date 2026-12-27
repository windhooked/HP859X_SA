# 0xFFF728 / 0xFFF72A — the A7 Analog-Interface "I/O bus" (subsystem research, 2026-05-31)

> **Removed tools and tests:** some `cmd/` tools and `Test…Diag` probes named below were
> deleted on 2026-12-26. They are in git at `0c478d2`; see [cmd/README.md](../cmd/README.md#removed-tools).

## Question

The post-boot measurement state machine freezes in a loop at `0x22532–0x22826`
that drives an **unmodelled** indirect register pair: write a select word to
**`0xFFF728`**, read data from **`0xFFF72A`**. Before modelling it we needed to
know what physical subsystem it is.

## Answer (high confidence)

`0xFFF728/0xFFF72A` is the CPU's **indirect port onto the A16→A7 "I/O bus"** —
the digital control + status-readback bus that the A16 processor/video board
uses to drive the **A7 analog-interface assembly** (and, through it, the RF / LO
/ IF analog chain). It is a *separate* interface from the already-modelled
`0xFFF75C/0xFFF75E` analog-control hybrid (which is the on-A16 ADC-input mux +
12-bit ADC that digitises video/reference signals). `75C/75E` **reads digitised
analog**; `728/72A` **controls the A7 board and reads its status / frequency
counter back**.

### Evidence

**Service guide (`docs/08590-90316.pdf`):**
- Ch.9 p.362–377: "The A7 analog interface assembly receives digital control
  input on the **I/O bus control lines from the A16 processor/video assembly**
  and produces analog control signals for most of the analyzer functions" — YTO
  tune DACs, MAIN/FM span, sweep ramp, reference-level DAC, bandwidth companding
  DACs, A12 cal-attenuator + step-gain switching, A14 log/lin + linear gains.
- Ch.9 p.374–375 (A16 functions): two distinct uses of the same bus —
  "**Digital control of analyzer assemblies directly over the IO bus**" and
  "**Analog control … via the A7 analog interface assembly**".
- Ch.5 p.271–272: **ADR0–ADR4 = "I/O address lines"**; **ANA_TEST** = A7→A16
  readback test signals. Ch.14 p.632–635: **U18 = I/O-bus address latch
  (ADR0–4)**, **U2/U3 = I/O data-bus buffers (IOB0–15)**.
- A25 Counterlock: "counts the first LO frequency" and "the 21.4 MHz IF" — these
  counts read back to the CPU over this bus.

**Firmware (`docs/rom.asm`):** all real `0xF728/0xF72A` accesses live in one
driver module `0x223CC–0x22660`:
- `fcn.22532` write primitive: `(addr<<8)|data` merged with shadow → `0xF728`,
  then data → `0xF72A`.
- `fcn.223be` nibble-clocking DAC loader (multi-nibble → wide DAC).
- `fcn.22646` read primitive: select → `0xF728`, then `move.w 0xF72A,d0`.
- High-level callers (`0x22830`, `0x2287e`, `0x228c2`, …) are band-switch /
  attenuator / step-gain routines; e.g. `0x228c2` selects register 3 and
  `btst #6,d0` on the readback (a valid/ready gate).

### Select / data scheme

- **Write select to `0xFFF728`:** `(reg_addr << 8 & 0x0FFF) | (shadow $AD7C &
  0xF000)`. High nibble = control/mode bits carried in the RAM shadow at
  **`0x00AD7C`** (maintained by ~54 firmware sites); the next byte = the A7
  register/DAC address.
- **Data via `0xFFF72A`:** write = load the addressed DAC/latch; read = fetch
  the addressed status/counter. Wide DACs loaded by repeated nibble writes;
  multi-byte readbacks by repeated reads of one selected register.
- **Status bit:** readback gated by a valid/busy bit (`btst #6` in the band/gain
  path); the measurement loop also branches on IRQ-set RAM flags `$bf26` bit16
  (helper `fcn.22668`), `$b1e0` bit11, `$b212`/`$b213`, `$ad7d` bit5.

## What the *frozen* loop actually does (measured — `cmd/longrun`)

In the post-boot freeze, the `0x22532` loop **exclusively polls A7 register 3**
(select `0x13xx` = reg 3 + mode nibble `0x1` from `$AD7C`), **909×** in a 40k-
step window, and reads back a **constant `0x72E2`** every time. Constant
readback ⇒ classic "poll a status that never changes": because the A7 bus is
unmodelled, register 3 never updates, so the measurement state machine never
advances to the next sweep phase / `__GTTDRW` trace draw.

Register 3 (mode 1) is in the band-switch / step-gain / status readback group.
The most likely role of the value the loop waits on is an **A7/A25 settle-or-
lock status** (LO/YTO phase-lock or analog-settled) that must assert before the
firmware arms a sweep — consistent with a real analyzer holding off the sweep
until the LO is locked and the analog chain has settled.

## Implication for emulation (next step, not done here)

To advance the state machine toward a drawn trace, model the A7 I/O bus at
`0xFFF728/0xFFF72A`:
1. Latch the select word written to `0xFFF728` (high byte = register address,
   top nibble = mode from `$AD7C`).
2. On reads of `0xFFF72A`, return per-register data for the selected register —
   in particular make **register 3** return a value whose gating bit(s) signal
   "settled / locked / ready" rather than a fixed `0x72E2`, so the measurement
   loop progresses past the poll.
3. Pair this with the IRQ-driven RAM-flag handshake (`$bf26`/`$b1e0`/`$b212`)
   the same loop branches on — i.e. a faithful sweep cycle, not a constant.

Open item: the exact semantics of A7 register 3's readback bits (which bit =
locked/settled, and the expected value) still need confirming — either by OCR'ing
the A16/A7 schematic pages of `docs/8590 CLIP 5963-2591.pdf` (no text layer; needs
OCR) or by tracing what the `0x22646` caller compares the readback against.
**→ RESOLVED below (2026-07-12): reg 3 settle gate = `(x & 0xC0) == 0x80`, strobed
by reg-2 ← `0xE2`; see the register map.**

---

# ★ 2026-07-12 — THE REGISTER→DAC MAP (disassembly-derived, no hardware)

Derived this session from the driver module (`0x22270–0x22960`), the tune/servo
functions (`0x23128–0x24780`), the service-diag menu template (ROM `0x7cc30`), and
the service guide's Ch.13 DAC inventory (`pdftotext` works on
`docs/08590-90316.pdf`).
Method: 4 parallel disasm agents + direct reads; every claim PC-cited in the
per-function notes below. Tags: **[V]** = verified by two independent reads or
direct disasm; **[M]** = medium confidence (single decode, semantics inferred);
**[A]** = asserted/hypothesis.

## Level 1 — the I/O bus is DIRECT-mapped: one word port per address at `0xFFF700+2n`

The YTO coil DACs are **NOT behind the F728/F72A select pair** — they are direct
word ports in the same block. Hypothesis **[A]**: the I/O-bus address lines
ADR0–ADR4 (U18 latch, service guide Ch.5/14) are decoded as `n = (offset−0x700)/2`,
giving 32 word ports `0xF700–0xF73E`; `F728/F72A` (n=0x14/0x15) is then just one
sub-addressed *device* on that bus (the A7 serial select/data pair).

Several ports are PACKED — a 12-bit DAC in bits [0:11] with a 3–4-bit gain/atten
control in the top nibble (refined by the reg-2/gain-map RE 2026-07-12, below).

| Port | Shadow | Function | Evidence | Tag |
|---|---|---|---|---|
| `0xF700` | `B1A4` | **YTO FM-coil DAC** (set `0x800` midscale at tune) | `fcn.7ac8`: `31f8 b1a4 f700`; midscale writes `0x241f6/0x24252/0x2447a` | [V] |
| `0xF702` | `B1A6` | **YTO fine-tune DAC** (12-bit) | `fcn.7ac8`: `31f8 b1a6 f702`; computed `0x24200` | [V] |
| `0xF704` | `B1A8` | **YTO coarse DAC [0:11]**; bits 12–15 are packed by the 8593E path but the 8593A attenuator is in `F714` (see the 2026-12-27 section) | `0x24094` (DAC), `fcn.7ac8` `0x7b02–0x7b20` (pack) | [V] |
| `0xF708` | `B1AE` | **span DAC** (12-bit; cleared while tuning, `0x23f7e`) | `0x1F6AC` | [V] |
| `0xF70A` | `B202` | **sweep ramp speed** (12-bit; 0 holds the ramp), range in `F716` bits 6 and 9 | computed at `0x9304`, written `0x17264` | [V] |
| `0xF70C` | `B1AC` | **preselector (YTF) DAC, coarse** (above 2.9 GHz) | `fcn.7ac8` `0x7b3c` | [V] |
| `0xF70E` | `B1AA` | **preselector (YTF) DAC, fine** | `fcn.7ac8` `0x7b42` | [V] |
| `0xF710` | — | **bandwidth DACs**: LC filters [8:15], crystal filters [0:7] | cal table `0xFF9EF8` | [V] |
| `0xF712` | `B204` | **3rd-conv DAC [0:7] + IF step/lin gain code [8:13] + LC filters [14] + linear detector [15]** | `fcn.080a0` `0x8290–0x82ae`; CAL AMPTD `fcn.48344` `0x48432` | [V] mech / [M] which-gain |
| `0xF714` | `B1B2` | **input attenuator [12:14]**, (7−code)·10 dB; bit 15 clear = comb generator on (`B0A0` bit 6); bits 0–11 mixer bias DAC, see "Mixer bias" below | `fcn.7ac8` `0x7b50–0x7b72` | [V] |
| `0xF716` | `B1B4` | **span range [0:3]**, ramp range [6] and [9], ramp on [7], monitor line [11:13], 0–2.9 GHz path [15] | `0x23f8c`, `0x93E8`–`0x9444`, `0x229FA`, `0x21E88` | [V] |
| `0xF718` | `AF34` | **cal-attenuator [8:12] (5-bit, code == dB) + fine DAC drives the FM coil [15]** | `fcn.080a0` `0x8326`; assemble `0x23864`; setter `fcn.4515c` | [V] |
| `0xF728/F72A` | `AD7C` | A7 serial sub-bus select/data (Level 2) | driver module | [V] |

## Level 2 — the F728/F72A serial sub-bus registers

Select word = `[AD7C mode nibble (bits 12–15) | reg (bits 8–11) | data/subindex (bits 0–7)]`.
`F728` gets the select (data bits masked off in the byte-write primitive `fcn.22532`
`0x2255e`); `F72A` carries the full word / returns the read. RAM word `0xAD7C` is
the live mode shadow OR'd into every access. **[V]**

| Reg | Dir | Function | Key evidence | Tag |
|---|---|---|---|---|
| **0** | W | **YTO serial DAC chain** — `fcn.223b6(value=AD60)`: 8 nibble-writes, sub-index in select bits 4–7 (`addi #0x10` per nibble — bits 4–7, NOT the reg field), groups 2+3+3 nibbles; value split `÷3` (variant `b213.4`) or `÷40`, `0x7D0`(2000)-complement; third group constant `0x32`(50) | `0x223be–0x2249c`; two-point lock check loads `0x7C3`/`0x735` (`0x23daa/0x23ddc`) | [V] mech / [M] label |
| **2** | W | **Intel 8254 timer, write** (the LO counter; the reading that follows is the earlier one, see the 2026-12-27 section). Earlier reading: **multiplexed MEASUREMENT-path / test-point-MUX select** (NOT band-switch — corrected 2026-07-12): pointer byte `(group<<6)\|0x30\|(sub<<1)` in bank-3, then 16-bit data as two byte-writes with **AD7C bits 13–14 = bank ≡ group** (routes to dest latch 0/1/2, or 3 = pointer). Strobes: **`0xE2` settle** (`fcn.227f2`), **`0xE4`/`0xE8`** (`0xE0\|(2<<n)`, n∈{1,2}) = dual internal-detector select then reg-3 readback (`fcn.2287e`). The `fcn.22830` group seq (grp0←`0x1C9C` const, grp1←0, grp2←`0xFFFF`) is called ONLY by the self-cal `fcn.22afe` — a measurement-MUX preset, not a frequency band. | `0x225a6/0x2260a/0x2287e` | [V] mech / [M] MUX-bit labels |
| **3** | R | **Intel 8254 timer, read.** Earlier reading: **status + 16-bit readback**: settle gate `(x&0xC0)==0x80` polled after reg2←0xE2 (the boot-freeze poll, `fcn.227f2` `0x2281a`); bit6 = data-invalid; two consecutive reads = hi/lo bytes of a measurement (negated) (`fcn.2287e` `0x228d4/0x228de`) | | [V] |
| **4** | W | **starts the counter gate**; only ever written with 0 (`fcn.227e0`, sole caller `0x22876`) | | [V] |
| **5** | W | **10 MHz TIMEBASE reference DAC** (8-bit): live shadow RAM `0x9ED7`, cal-NVRAM byte `0x2FC037` (checksummed store via `fcn.42f60`, slot `0x3d6`); mixer-bias excluded (band-indexed per ROM strings `"mixer bias B <band>"`) | writer `0x22574` (slot `0x514`); callers `0x141e6/0x160e2/0x42f76/0x435b6/0x4e206` | [V] path / [M] label |
| **6** | W | **analog control/mode latch**: band/mode values `0x41`(variant)/`0x04`, `0x82`, `7`, `1`; AD7C bit3 mirrored = YTO-lock strobe (two-point check toggles it, `fcn.23d30`); AD7C bit5 = main/FM span mode (`fcn.23362`) | writer `fcn.224c0`; callers `0x22b98…0x23d5c` | [V] mech / [M] bits |
| **7** | R(/W strobe) | **status/ID**: **bit0 = locked to the 10 MHz reference**, clear shows `REF UNLOCK` (`fcn.22784`); **bit1 = sampling oscillator locked**, clear shows `SMPLR UNLCK` (`0x23DFC`); bit2 clear = oven reference fitted (`fcn.227ba`); **bit3 = hardware variant** → `b213.4` + scale consts `AD88–AD8E` (`fcn.22342`); dual-mode read after `reg7←7` strobe (`fcn.2273c`) | | [V] |

No writes to regs 1, 3, 8–15 exist outside the above (reg-field histogram over all
`fcn.22532/22646` callers — all callers are inside `0x22334–0x228e0`; the only
external interface is the trampoline API below). `fcn.225de` writes `0x800|AD7C`
to F728 alone (select-only strobe, AD7C bit12 = flag) during band/mode setup. **[V]**

## The tune data flow (who computes what)

- **`fcn.23e56`** (slot `0xb60/0xb62`) — frequency→DAC master math (packed-float lib,
  inline-operand convention — `jsr` followed by operand address words; this is why
  rizin desyncs there). Master value = f(input, band scale, coeff `9F44` × coeff
  `AD76`); split → `B1A8` (coarse) + `B1A6` (fine) + `B1A4`=0x800 (FM) → direct
  ports. Band scale table ROM `0x22d90`: 7 × 32-bit = 9·10ⁿ Hz (n=0–6), indexed by
  `B0EE`. Variant consts: `0x5B4`(1460) vs `0x96`(150). **[V]**
- **`fcn.23128`** (slot `0x5aa`) — **open-loop** serial-chain tune: computes `AD60`
  from FP cal slope `AD98` (loaded from `0x24AD6/0x24ADE/0x24AE6` or per-band cal)
  + model consts (`0x22C82/8A/92`, keyed on `bfee`=IDNUM `0x2190`), calls
  `fcn.223b6(AD60, reg 0)`. NOT a counter servo — zero A7 reads; counterlock IRQ
  flag `bf26.16` only gates entry. Residual → `AD52`/`AD56` (sign → AD7C bit15),
  DACS display via `fcn.22274`. **[V]**
- **`fcn.23362`** (slot `0xba0/0xb9e`) — main-coil ↔ FM-coil span-mode switch:
  AD7C bit5 selects `AD76 ← 9F48` (main) or `← 9F4C` (FM), reg-6 mode write,
  retune on change. Manual: FM coil drives LO spans ≤ 10 MHz. **[V] mech / [M] labels**
- **`fcn.23d2a`** — two-point YTO lock check: chain-load `0x7C3`(1987) → strobe
  (AD7C bit3 via reg 6) → check reg7 bit1 (1 = locked); `0x735`(1845) → check; restore `AD60`;
  annunciator `0x2f` on failure. **[V]**
- **`fcn.2269e`** (slot `0x7f4`) — per-band tune setup: band cal struct at
  `0xADC8+band*8` / `0xAEB8+band*4`, calls `fcn.23128` + `fcn.23e56`. **[V]**

## The gain / attenuator map (`ANALYZER GAINS`, 2026-07-12)

The amplitude-control chain is programmed by **`fcn.080a0`** (the amplitude setter,
keyed on ref level / atten mode) and committed by **`fcn.7ac8`** (the "commit
YTO+atten" routine, 40 xrefs). All are **direct packed ports**, not the sub-bus.
Label table at ROM `0x50330`. `[V]` mechanism / `[M]` some line assignments.

| Control | Range | Port field | RAM | dB→code | Evidence |
|---|---|---|---|---|---|
| **RF attenuator** | 0..−70 dB / 10 dB | `F714[12:14]` | `b074[2:0]` | active-low 3-line: step 0–3 → `~step`, 4–7 → `~(step+1)` | `fcn.080a0` `0x817c–0x818a`; `fcn.7ac8` `0x7ae4–0x7b20` |
| **3rd-conv (ref-level cal) DAC** | 0..255 (8-bit) | `F712[0:7]` | `b204[0:7]` | binary; CAL AMPTD binary-search | `fcn.48344` `0x48432`; seed `0x82`/`0x46` |
| **21.4 step gain + lin gain** (IFG1-6) | 0..50 / 0..40 dB, 10 dB | `F712[8:13]` (6-bit) | `b204[13:8]` | table `0x7734` = `00 01 02 03 06 07 0F 1F 2F 3F` (10 ref zones → 6 IFG lines) | `fcn.080a0` `0x8290–0x82ae` |
| **cal attenuator** (IFA1-5) | 0..−31 dB / 1 dB | `F718[8:12]` (5-bit) | `af34[12:8]` | binary-weighted 1/2/4/8/16 → **code == dB** | `fcn.080a0` `0x8326`; setter `fcn.4515c` |

Auto-atten is gated by `b070.9` (AT MAN). Uncal/overload flag = `b204.14` (set when
ref level `< 0xA`). Cal-atten `af34` inits `0x4000`, bit12 = write strobe.

**Service handlers (partly bound):**
- **`SET ATTN ERROR`** (menu ID `0x9A`) → the cal-attenuator path: characterises the
  5 A12 step attenuators, stores corrections in NVRAM `0x2FCB1E`; loader `fcn.450f2`
  (5-entry loop at `0x45122`), live setter `fcn.4515c`. `[V]` path.
- **`STP GAIN ZERO`** (ID `0x9E`) → forces the two 20 dB step-gain amps (IFG2/IFG3
  bits in `b204[13:8]`) off. The exact softkey handler PC is **not bound** — the
  service IDs dispatch through the key-event/command-class layer (Gate 2). `[M]`

## RAM shadow cells (the A7 state the firmware owns)

`AD7C` mode shadow (bit3 lock strobe, bit5 FM/main span mode, bit12 strobe flag,
bits13–14 reg-2 bank, bit15 tune-value sign) · `AD60` serial-chain value ·
`AD52/AD56` tune residual (display, signed) · `AD5E` count+1 (FM-span/ramp) ·
`AD76` active slope ← `9F48|9F4C` · `9F44` master coeff · `AD98` FP slope ·
`AD88/8A/8C/8E` variant full-scale (4000/100/4090/5 vs 4095/0/3900/250) ·
`B1A4/B1A6/B1A8` FM/fine/coarse DAC shadows · `B1B4`→F716 · `9ED7` timebase live ·
`2FC037` timebase cal byte · `bf26.16` counterlock IRQ flag · `B0EE` band ·
`b213.4` hardware variant.

## The A7 API surface (Path-5 gold)

The low-memory dispatch at `0x502–0xd00` is a **6-byte-stride `jmp abs.l` array**
— effectively the firmware's A7 driver API. Slots: `0x514`=set timebase DAC ·
`0xc34`=load YTO serial chain · `0x5aa`=retune (`fcn.23128`) · `0xb60`=set
frequency (`fcn.23e56`) · `0x7f4`=per-band tune setup · `0xba0`=span-mode switch ·
`0x718`=read variant/init scale · `0x9a6`=reg-7 status · `0x3d6`=persist timebase.
A Path-5 minimal monitor can drive the analog hardware by calling these slots —
no DLP/UI needed. **[V]**

## Receiver settings decoded from the registers (2026-12-27)

The emulator works out frequency, span, bandwidth, reference level and detector
from what the firmware writes, in
[receiver.go](../pkg/emu/device/receiver.go) and
[tuning.go](../pkg/emu/analog/tuning.go). Checked by commanding the firmware over
HP-IB and comparing its readout with the registers. The constants are the
firmware's defaults; a unit's own come from its CAL DUMP. The hardware side is
inferred from the firmware and has not been compared with a real unit.

**First LO.** The three tuning DACs form one number X, in coarse counts / 65536:

    X  = coarse·65536 + (fine−2048)·256 [/G if F718 bit 15] + (FM−2048)/G
    LO = 3.0 GHz − offset + X / slope

| Constant | RAM | Default |
|---|---|---|
| offset | `9F5C` | 140 MHz |
| slope | `9F44` | 0.0595 per Hz |
| G, FM gain, high / low range (A7 reg 6 bit 5 set / clear) | `9F48` / `9F4C` | 1.6 / 4.5 |

**Span.** `F708` is the span DAC and `F716` bits 0–3 its range. LO span = DAC /
sensitivity, divided by 10 for each range step; in zero span nothing sweeps.

| `F716` | Drives | Sensitivity (counts per Hz) |
|---|---|---|
| bits 2–3 not 0 | main coil | `9F40` = 1.01e-6 |
| bits 0–1, bits 2–3 = 0 | FM coil | `9F3C` = 2e-4 high range, `9F50` low range |

`9F50` is 0 by default, so an uncalibrated unit does not sweep when the LO span is
below about 50 kHz.

**Bands.** `F716` bit 15 set = 0–2.9 GHz, first IF 3921.4 MHz. Clear = the
preselected bands: first IF 321.4 MHz, LO harmonic N = 1–4. The preselector passes
(`F70C`·256 + `F70E`)·24.997 kHz + 2226.15 MHz, which tells which harmonic is in
use. Displayed span = N × LO span.

**Preselector.** The firmware works out both settings for each band (`0x1EF74`, `0x1F3C2`):

    F70C·256 + F70E − PRESEL DAC = A·f² + B·f + C      (f in Hz)
    F706 = S · span / 10^r

`PRESEL DAC` (`B0CA`) is 2048 unless `PP` has peaked the preselector. r is 0 up to 70 MHz of span, 1 up to
700 MHz and 2 up to 7 GHz; `F716` bits 4–5 hold r + 1.

| Constant | RAM, a float per band | Default |
|---|---|---|
| A | `A046` | 0 |
| B | `A05A` | 4.00045e-5 |
| C | `A06E` | −91104.2 |
| S | `A082` | 4.10400e-5 |

`CAL DUMP` does not include these.

**Level.** At 0 dBm reference level: 10 dB input attenuation, no step gain, cal
attenuator 10 dB, gain DAC `0x82`.

| Field | Effect |
|---|---|
| `F714` [12:14] | input attenuator, (7−code)·10 dB |
| `F714` [15] | clear = comb generator on |
| `F712` [8:13] | step gains of 10, 20, 20, 10, 10, 20 dB |
| `F712` [0:7] | third converter gain; `0x70` = 10 dB less |
| `F712` [14] / [15] | LC instead of crystal filters / linear detector |
| `F718` [8:12] | cal attenuator, 1 dB steps |
| `F740` reg 7 [0:1] | narrow-bandwidth card gain, 10 dB steps |

With harmonics 3 and 4 the firmware adds 10 dB of step gain at the same reference
level. The model takes that as 10 dB more mixer loss.

**Bandwidth.** `F710`, defaults (between them, interpolated on a log scale):

| LC, high byte | 42 | 96 | 165 | 218 | 240 |
|---|---|---|---|---|---|
| | 100 kHz | 300 kHz | 1 MHz | 3 MHz | 5 MHz |

| Crystal, low byte | 34 | 91 | 158 | 214 |
|---|---|---|---|---|
| | 30 kHz | 10 kHz | 3 kHz | 1 kHz |

**Corrections.** With calibration data in use the firmware displays, on the log scale
(`0xD364`–`0xD3F0`):

    level = reading + log error + gain error + flatness [+ peak offset]

| Term | RAM | Chosen by |
|---|---|---|
| log error | `A096`, 129 entries | reading above the bottom of the screen, one per 0.64 dB |
| gain error (sum, `0x7F18`) | `9F2C` | input attenuator |
| | `9ED8` | bandwidth |
| | `9F18` | step gain setting |
| | `A29A` | each cal attenuator section in use |
| | `A2A4` | band |
| flatness | `2FCBBA` | frequency, interpolated |
| peak offset | `9EBA` | added with the peak detector only |

All are in 0.01 dB. The linear scale uses the same gain error and flatness as factors, and
no log error. The narrow-bandwidth card has its own log table (`A198`) and gain DAC error
(`9FE8`) in place of the log and band errors; `CAL DUMP` does not report these two.
`LoadCalDump` gives the emulated hardware matching errors
([unit.go](../pkg/emu/device/unit.go)). The firmware writes a new detector choice to
`0xFFF200` only when a sweep ends, so the first single sweep after `DET` still uses the
old one.

**LO counter.** Sub-bus registers 2 and 3 are the write and read sides of an
**Intel 8254 timer**, addressed by select bits 13–14; the `0xE2`/`0xE4`/`0xE8`
"strobes" above are its read-back commands. Counter 0 sets the gate time, a write
to register 4 starts it, and counters 1 and 2 count the difference between the LO
and a harmonic of the sampling oscillator, 300 MHz − 150 kHz·(3·g1 + g0) from the
register 0 chain. The firmware corrects its tuning from the count (`0x23E56`).

Register 6 selects what is counted, in bits 0–2 and 4 (`0x224C0`):

| Value | Counts | Divided by |
|---|---|---|
| `0x00` | the LO against the sampling oscillator | 10 |
| `0x11` | the same, every pulse; the low four bits are in register 7 | 1 |
| `0x07` | the signal in the 21.4 MHz IF, for the marker counter (`0x238CA`) | 4 |
| `0x02` (written as `0x82`) | the narrow-bandwidth card's oscillator (`0x23892`); not modelled, counts the LO | — |
| `0x04`, `0x41` | nothing; written after each count | — |

Model: [locounter.go](../pkg/emu/device/locounter.go).

**Sweep ramp.** The ramp runs from −10 V to +10 V. DAC setting × sweep time is a constant in each range,
which the first step of `CAL FREQ` corrects by digitizing the ramp (`DET SWPR`, `0x46232`):

| Sweep time | `F716` bits 9, 6 | Constant | Default |
|---|---|---|---|
| under 0.3 s | 1, 1 | `9EC0` | 51.9 s |
| 0.3 to 6 s | 1, 0 | `9F54` | 1032 s |
| from 6 s | 0, 0 | `9EC4` | 20725 s |

**`CAL FREQ`** (`0x46156`) measures the constants of the first LO. It looks at the LO feedthrough at 0 Hz and
the CAL OUT signal and its harmonics:

1. Check: CF 0 Hz, span 1 GHz, the marker on the highest signal (0 Hz), another one 100–140 points away.
2. The ramp, as above.
3. LO offset `9F5C` and slope `9F44`, from 0 Hz and 1500 MHz, then a check at 2700 MHz.
4. Main coil span `9F40`, from the peaks at 0, 300 and 600 MHz in a 750 MHz span. There must be three.
5. Sweep delays `9EB6` and `9EB8`.
6. FM coil gain `9F48`, `9F4C`, and span `9F3C`, `9F50`.
7. The poles of the narrow-bandwidth card, if fitted.

`TestCalFreq` gives the emulated hardware other constants than the firmware assumes, and `CAL FREQ` finds them.

**`CAL AMP`** measures gains and bandwidths. Run `CAL FREQ` first: until then the FM coil span constant is 0,
narrow spans stand still, and `CAL AMP` ends in `CAL: GAIN FAIL`. A real unit without calibration data does the
same, because this is in the firmware. The main results:

| Address | Contents |
|---|---|
| `0xFF9ECD` | third converter gain DAC, a byte per band (search at `0x4843x`) |
| `0xFF9ED8` | filter errors, 16 words of 0.01 dB; words 1–5 are the narrow card's `GAIN` DACs |
| `0xFF9EF8` | bandwidth DACs, 16 pairs of LC and crystal bytes; pairs 1–5 are `POLE2Q` and `POLE3Q` |
| `0xFF9F18`, `0xFF9F2C` | step gain and input attenuator errors |
| `0xFFA096`, `0xFFA198` | log amplifier curve, and that of the narrow bandwidth card |
| `0xFF9FE2`, `0xFF9FE8` | gain DAC for 10 dB less, and its error |

The errors of the calibration attenuator (`0xFFA29A`) are not measured; they are factory data. The last step
calibrates the digital demodulator card ([HARDWARE.md](HARDWARE.md) §6.1).

A failure shows on the screen (`CAL: ...`) but not in `ERR?`. Send `RQS 8;` first and read `STB?;` afterwards:
bit 3 is set after a failure. A full run takes over 7 minutes of instrument time.

`TestCalAmp` and `TestCalAmpNarrowBand` change the emulated hardware, and `CAL AMP` finds the changes. With a real
8593E's `CAL DUMP` loaded, `CAL AMP` arrives at that unit's own values: the main filter DACs exactly, filter errors
within 0.04 dB and the log curve within 0.05 dB from 20 dB up.

**`CAL YTF`** (`0x44928`) finds the preselector's constants. The cable has to be on COMB OUT:

1. Comb check (`0x43814`), 0.95 to 1.95 GHz with 40 dB of attenuation: lines 100 MHz apart, above −30 dBm.
2. A first estimate of B and C, from the lines at 3.0 and 6.3 GHz.
3. For each band, C at five lines between 3.0 and 22.0 GHz, and a curve through them.
4. For each band, S, where the lines in a sweep of 6.4 or 7 GHz read highest.

It moves each DAC past the peak and takes the middle between the two points some dB below it. A run takes 4 to 7
minutes of instrument time. `TestCalYTF` starts with a preselector that loses over 20 dB; afterwards the loss is
below 0.5 dB across every band.

**Mixer bias.** The high band mixer needs a bias current that suits the unit and the band: `0xFFF714` bits 0–11,
shadow `B1B2`. The value for band *n* is word 2 of the record at `A01E` + 8*n* (stored at `2FCB42` + 8*n*) and is the
last line of `CAL DUMP`; the real 8593E has 1448, 195, 1181 and 560. The firmware's own values are 1600, 20, 1300
and 520 (`0x42E32`), but loading the defaults does not use them: it keeps what is stored (`0x43216`). With blank
memory the bias is therefore 0, which is why the service guide has its "Mixer Bias DAC Initialization". The emulator's
memory starts with the firmware's values. The loss from a bias that is off is an estimate: 10 dB at half the range
that `CAL MXR` searches, and rising with the square. [M]

**`CAL MXR`** (`0x46A3A`) finds the best bias. It needs the cable on COMB OUT, `CAL YTF` first, and the passcode
`CF -2001HZ;`; without the passcode it does nothing and reports no error. At several comb lines in each band it steps
the bias by 40 counts through the range below, records the level in trace B and takes the highest point. The result is
the average for the band.

| Band | Bias tried | Lines at |
|---|---|---|
| 1 | 200–2200 | 2.8 GHz and every 0.8 GHz up to 6.0 GHz |
| 2 | 0–400 | 6.2 GHz and every 0.8 GHz up to 12.4 GHz |
| 3 | 600–2000 | 12.4 GHz and every 0.7 GHz up to 19.4 GHz |
| 4 | 200–1100 | 19.1 GHz and every 0.3 GHz up to 22.1 GHz |

A run takes 280 s of instrument time (`TestCalMxr`). Also with the passcode, `CALMXRDATA <bias>,<band>;` (`0x497C0`)
sets one band and `INITMXRDATA;` (`0x49846`) sets them all to the firmware's values (`TestMixerBiasCommands`).

## Still open (ordered by value)

1. **Check against a real unit** — the constants and the mixer loss step above. [M]
2. **Direct-map hypothesis** `F700+2n = ADR n` — consistent with U18/ADR0–4 but
   unproven. [A]
3. **Softkey ID→handler binding** (service IDs `0x99–0xB1` from menu template ROM
   `0x7cc30`; `0x99`=CAL TIMEBASE … `0xAB`=COARSE TUNE DAC … `0xB1`=−10V REF):
   the `10 NN 00 00` trailer is label-only; the action binding lives in the
   softkey key-event emit layer (same machinery as Gate 2). Bonus decoded en
   route: **`fcn.12288` is the typed-command CLASS dispatcher** — class =
   `(cmdword>>8)−0xd`, 33-case offset table at `0x12754`, class `0x27` → slot
   `0x550` → CONTS `fcn.5f968`; boot fires only class `0x12` (code `0x12D6`).
4. **Emulator freeze note**: `fcn.223b6`'s tail busy-waits on the tick counter
   `0xbf12` (deadline +3 ticks, poll loop `0x224aa`) — if the emulator's IRQ5
   timer doesn't advance `0xbf12`, every chain load hangs. Relevant to
   [[no-autonomous-irq-generation]].

**RESOLVED since the first cut:** reg-0 chain and regs 2–4 (sampling oscillator and LO
counter); DAC→Hz, attenuator and span decode; the gain/attenuator map (RF-atten `F714`,
3rd-conv + IF gain `F712`, cal-atten `F718` — all direct packed ports); mixer-bias
excluded (band-indexed, separate); `SET ATTN ERROR`/`STP GAIN ZERO` paths bound to
their control fields (handler PCs still Gate-2-gated).

## Sources

Service guide `docs/08590-90316.pdf` (Ch.5/9/13/14; Ch.13 = the service softkey
DAC inventory: DACS four = span/YTO coarse/fine/FM, 0–4095; timebase/mixer-bias
0–255; MAIN/FM COIL DR + SWEEP TIME DAC are test-point *monitor* keys); firmware
`docs/rom.asm` + raw `/tmp/rom_gold.bin` hand-decodes (`0x22270–0x22960`,
`0x23128–0x24780`, float lib `0x610c–0x66xx`, menu template `0x7cc30`); measured
by `cmd/longrun`; PAL `hp8593a_eeproms/PAL_8590-80159.zip` is only the coarse
RAM/ROM/CAL decode (MA14–MA23) and does not resolve the on-board `0xFFF7xx` fine
decode.
