# HP 8593A — Emulated Hardware Reference

Full register-level reference for the hardware modeled by this emulator, derived
from the Go device code (`pkg/emu/...`). Each device/register is marked:

- **MODELED** — faithful behavior (real state machine / data path).
- **STUB** — constant / always-ready override / backing-store-only (enough to keep
  the firmware moving, not faithful).
- **GAP** — unmodeled / known-incomplete (reads return 0 or a placeholder).

Checked against the code and the firmware on 2026-12-27: every hardware register the firmware
touches during a boot and a set of remote commands was recorded and compared with this page.
Registers whose purpose is not known are listed in §5.8.

Cross-references: the A16 board in [rom_analysis.md](rom_analysis.md), the self-test in
[POST_SELFTEST.md](POST_SELFTEST.md), the A7 bus in [A7_ANALOG_IO_BUS.md](A7_ANALOG_IO_BUS.md),
HP-IB in [HPIB_9914.md](HPIB_9914.md), and the external keyboard in [KEYBOARD_MAP.md](KEYBOARD_MAP.md).

---

## 1. System overview

- **CPU:** Motorola 68000, 16 MHz, **big-endian**, 24-bit address bus (`AddrMask =
  0xFFFFFF`; upper byte ignored). Firmware: **Rev L 98.06.15**, 1 MB across 4×27C020. The emulator also runs
  94.08.22 (512 KB); RAM addresses that differ are in [firmware.go](../pkg/emu/machine/firmware.go).
- **Reset vector** (image offset 0): `SP = 0x00FF948A`, `PC = 0x00001B34`.
- **Emulation cores** (`pkg/emu/cpu`, behind the `cpu.CPU` interface):
  - **Musashi** (`cpu/musashi`, cgo, MAME-proven) — **PRIMARY**. Handles `ORI #imm,SR`
    and clean autovector IRQ injection the firmware needs. Instruction-hook enabled
    (`RunUntil(cycles, stopPC)` stops at a PC); `M68K_EMULATE_ADDRESS_ERROR` ON
    (firmware recovers from malformed-DLP dispatch via the address-error exception).
  - **Unicorn** (`cpu/unicorn`, QEMU-backed) — **ORACLE** for differential tests only;
    cannot execute `ORI #imm,SR`.
- **Bus** (`pkg/emu/bus`): 24-bit address-decode mapper; non-overlapping device ranges;
  big-endian RAM/ROM. Unmapped accesses → `OnFault` (returns **0** here, not all-ones,
  to match flat-memory boot behavior). `OnRead`/`OnWrite` diagnostic hooks (used by the
  `cmd/` probes); instruction fetches route through `Bus.Read` (so fetch addresses are
  observable via `OnRead`).

---

## 2. Memory map (24-bit, `machine.New8593A`)

| Range | Size | Device | Go type | Status |
|---|---|---|---|---|
| `0x000000–0x0FFFFF` | 1 MB | **ROM** (Rev L firmware, read-only) | `bus.ROM` | MODELED |
| `0x200000–0x20FFFF` | 64 KB | **CalNVRAM** (A16A1 battery-backed cal SRAM; U114 PAL `LCAL`) | `device.CalNVRAM` | MODELED (blank, or real data with `LoadCalDump`) |
| `0x2FC000–0x2FFFFF` | 16 KB | **CalRAM** (cal-data working buffer / scratch) | `bus.RAM` | MODELED (RAM) |
| `0x320000–0x32000F` | 16 B | **A16 write-address latch** (POST address-decoder readback) | `mmio.AddrLatch()` | MODELED |
| `0xEF4000–0xEF401F` | 32 B | **Clock chip** (battery-backed, BCD; PAL `LRTC`; IRQ3). No keys here. | `device.Clock` | MODELED (§6.4) |
| `0xEF8000–0xEF80FF` | 256 B | **External keyboard** receiver in the MC68230 (AT scan codes; PAL `LKBD`; IRQ4) | `device.ATKeyboard` | MODELED (§6.4b) |
| `0xFC0000–0xFEBFFF` | 176 KB | **DLPRAM** (DLP heap + symbol table; `$bb4e`/`$bb54`) | `bus.RAM` | MODELED (RAM) |
| `0xFEC000–0xFEFFFF` | 16 KB | **TestRAM** (lower half of the march-test range) | `bus.RAM` | MODELED (RAM) |
| `0xFF0000–0xFFEFFF` | 60 KB | **RAM** (stack `SP=0xFF948A` + firmware variables) | `bus.RAM` | MODELED (RAM) |
| `0xFFF000–0xFFFFFF` | 4 KB | **MMIO** window (§5) | `device.HP8593AMMIO` | mixed |
| `0x310000` | word | written `0xFFFF`, then 0, around the option and ID reads at boot (ROM `0x2E74`, `0x2E9C`, `0x4916`); purpose not known | *unmapped* | GAP (writes dropped) |
| `0xF00000`, `0xF80000`, `0xFBF5FE` | word | probed at boot to find how much RAM is fitted (ROM `0x33E4`–`0x347E`) | *unmapped* | reads 0 = no more RAM |
| everything else | — | unmapped → `OnFault` returns **0** | — | — |

Notes: the firmware's march RAM test sweeps `0xFEC000–0xFFC000` (TestRAM + lower main
RAM). The real A16 SRAM is one contiguous block `0xFC0000–0xFFFFFF`; the split into
DLPRAM/TestRAM/RAM is an emulator convenience (all `bus.RAM`).

---

## 3. Interrupts / vector table (Rev L)

Autovectored IRQs; handler addresses are ROM longwords at offsets `0x60–0x7C`.

| Level | Vector → handler | Role | Notes |
|---|---|---|---|
| IRQ1 | `0x002AB8` | sweep stopped | sets `befa` bit 13, writes "stop" to f300, resets f200/f70a; ends fast-converter sweeps (§6.5) |
| IRQ2 | `0x003A94` | rte-only (noop) | |
| IRQ3 | `0x002B1E` | clock tick | sets `bc67.0` and acknowledges at `0xEF401B`; redraws the time and date. Not a key interrupt |
| IRQ4 | `0x002642` | HP-IB and external keyboard | TMS9914A (§5.3) and `0xEF8000` |
| IRQ5 | `0x003ECE` | 1 ms timer tick | counts milliseconds in `bf12`, **scans the front-panel keys and knob** (§5.1a), acknowledges at `0xFFF634`. `pumpTimer` raises it every 16,000 CPU cycles |
| IRQ6 | `0x004088` | sweep reading | reads `$f200` and jumps through `bf34`: `0x40B8` one reading per point, `0x410A` highest, `0x412A` last, `0x4140` last above a threshold, `0x4162` average, `0x40C2` end of sweep |
| IRQ7 | `0x003A9E` | NMI | |

**Who raises them:** the `Machine` run loops (`BootToOperatingWithSweep`, `RunHPIB` and the GUI), not
the devices. IRQ4 follows `HPIB9914.IRQ()` and the keyboard queue, IRQ5 the CPU cycle count, IRQ1 and
IRQ6 the sweep signals (§6.5). To raise one by hand: `CPU.SetIRQ(level)`, run ~400 cycles,
`CPU.SetIRQ(0)`.

---

## 4. Memory devices

### ROM `0x000000–0x0FFFFF` — MODELED
Read-only; loaded by `romloader.LoadDir("hp8593a_eeproms")` (interleaves the four Intel-
HEX chip dumps MSB/LSB per bank → 1 MB image). Writes dropped.

### CalNVRAM `0x200000–0x20FFFF` — `device.CalNVRAM`, MODELED
64 KB battery-backed cal SRAM; implements `bus.Device` directly.
- **Read/Write:** big-endian backing store; out-of-range (`addr+sz > 0x10000`) → 0/drop.
- **`NewCalNVRAM()`** = all-zero ("dead battery" → firmware uses ROM defaults).
- **`Synthesize()` / `SynthesizeRevL()`:** zeros all, then `b[0]=0x01`, `b[1]=0x01` — the
  even/odd-byte checksum anchors (Σ even ≡ 1, Σ odd ≡ 1 mod 256) that satisfy the Rev L
  startup checksum sweep at ROM `0x454A`, clearing "CAL: USING DEFAULTS". The
  correction tables stay zero, so the firmware uses its defaults.
- **`Machine.LoadCalDump()`** puts the constants of a real unit's `CAL DUMP` in, and gives the
  hardware models that unit's errors (§6.5).
- **Boot access pattern (faithful, measured):** firmware reads all 65536
  bytes once (checksum sweep) + reads offset 0 three more times as a longword (CPU integrity
  test ROM `0x44AA–0x44B8`); offset 0 is the only byte written. **No magic gate byte** —
  Rev L validity is checksum-based.
- **`Trace` hook:** `TraceFunc(off,sz,val,write)` on every access (diagnostic).

### CalRAM `0x2FC000–0x2FFFFF`, DLPRAM, TestRAM, RAM — `bus.RAM`, MODELED
Plain big-endian RAM. CalRAM is the cal-data working buffer (the firmware copies cal NVRAM
here at boot; IRQ6 handler tests `btst #4,$2fc013`). DLPRAM holds the DLP heap (`$bb4e`→
`0xFC9C12`) + symbol table (`$bb54`→`0xFD8DEC`).

### A16 write-address latch `0x320000` — MODELED
Returns the index (`(addr&0x7F)>>1`) of the last write into the MMIO `0xFFF700`-block, for
the POST address-decoder self-test (ROM `0x4AA0`). Backed by `HP8593AMMIO.addrLatch`.

---

## 5. MMIO window `0xFFF000–0xFFFFFF` (`device.HP8593AMMIO`)

4 KB RAM-backed (`b [0x1000]byte`); specific offsets overridden on read/write. Offsets below
are relative to `0xFFF000`. Behind it: an 8254 timer, sweep registers, the front-panel key matrix,
the HP-IB chip, the display controller, the A7 bus, the option cards and the strap and self-test
registers.

### 5.1 Sweep / detector

| Offset | Name | Read | Write | Status |
|---|---|---|---|---|
| `0x200` | **converter** | word, **only when `SweepActive`**: the reading (§6.5); else backing store | input and detector select; bit 13 = each reading raises IRQ6 | MODELED (`sweepcontrol.go`) |
| `0x300` | **sweep control and status** | bit 12 = reading ready (always set); bit 11 = triggered, sweep in progress | bit 3 = run (arm the trigger); clear = stop | MODELED (`sweepcontrol.go`) |
| `0x001–0x007`, odd bytes | 8254 timer on 7.3728 MHz | backing store | control at `0x007`; counter 0 (`0x001`) starts each reading | MODELED (counter 0) |
| `0x634` | timer interrupt ack | backing store | write 1 to ack IRQ5 | STUB |
| `0x700–0x718` | LO, span, bandwidth, gain and attenuator controls | backing store | set up the sweep model (§6.5) | MODELED |
| `0x70A` | **sweep ramp speed**, 12-bit DAC | backing store | 0 holds the ramp where it is; range in bits 6 and 9 of `0x716` | MODELED for `DET SWPR` (`ramp.go`); sweeps are timed by their readings |
| `0x716` | **sweep control** | backing store | bits 0–3 span range, 6 and 9 ramp range, 7 ramp on (clear = back to the start), 11–13 monitor line (§6.5), 15 low band | MODELED |

### 5.1a Front-panel keys and knob `0x400`, `0x300`

**MODELED** (`device.FrontPanel`, `frontpanel.go`; corrected 2026-12-27, this was taken for a sweep DAC).
`0x400` is the front-panel key matrix, and `0x300` also carries the knob. The timer interrupt scans both
(ROM `0x3EFC`–`0x4086`). Press keys with `Machine.PressKey` and turn the knob with `Machine.TurnKnob`, or
use `MMIO.Panel` directly. Test: `TestFrontPanel`.

| Register | Read | Write |
|---|---|---|
| `0x400` | low byte: 8 columns, **0 = pressed** | low byte: 8 rows, 0 = selected. Bit 8 = clear the knob event. Bit 9 is also used; purpose not known |
| `0x300` | bit 14 = the knob moved one step, bit 15 = its direction (1 = up) | see §5.1 |

With no key down the firmware selects all rows. When a column goes low it finds the row, waits for 30
equal scans, and queues the key number, row × 8 + column. Key *n* runs the firmware's record 8000 + *n*.

| Row | Column 0 | 1 | 2 | 3 | 4 | 5 | 6 | 7 |
|---|---|---|---|---|---|---|---|---|
| 0 | CONFIG | SAVE | RECALL | GHz | MHz | kHz | Hz | PRESET |
| 1 | MODE | TRIG | DISPLAY | 9 | 6 | 3 | − | step up |
| 2 | PEAK SEARCH | BW | TRACE | 8 | 5 | 2 | . | step down |
| 3 | MKR FCTN | AUTO COUPLE | MKR → | 7 | 4 | 1 | 0 | window NEXT |
| 4 | SWEEP | softkey 1 | softkey 2 | softkey 3 | softkey 4 | softkey 5 | softkey 6 | MKR |
| 5 | AUX CTRL | MEAS/USER | CAL | COPY | SGL SWP | FREQUENCY | SPAN | AMPLITUDE |
| 6 | window ON | window ZOOM | – | – | – | – | – | – |

Numbers 0–49 are exactly the 50 keys on the front of the 8593E. `+dBm`, `-dBm`, `mV` and `µV` share the
unit keys in that order, Hz is also ENTER, − is also BK SP, and CONFIG is also LOCAL. Window ZOOM has no
fixed record; the firmware defines it when it opens windows (`KEYDEF 8049`, ROM `0x604D7`). Records exist
for 50 (HOLD) and 51 (next window) too, but this front panel has no such keys.

The knob gives one step at a time. The step stays in `0x300` until the firmware writes bit 8 of `0x400`.

### 5.2 HD63484 ACRTC display (offsets `0x5FC–0x5FF`) — see §7

| Offset | Name | Read | Write | Status |
|---|---|---|---|---|
| `0x5FC` | command register | — | word → `Display.WriteCmd` | MODELED |
| `0x5FD` | **status byte** | `Display.ReadStatus()`: done and ready (bits 0, 1, 5), bit 2 while the read FIFO holds a word | — | MODELED |
| `0x5FE` | data / FIFO port | word → `Display.ReadData()` (block read-back; §7) | word → `Display.WriteData`: AR=0 → command/parameter FIFO; AR 0xC8..0xCF → display-address register (RAR1/MWR1/SAR1, page-flip — §7.1) | MODELED |

### 5.3 HP-IB: TMS9914A at `0x120–0x12E` (`hpib9914.go`)

| Offset | Read | Write |
|---|---|---|
| `0x120` | interrupt status 0 | interrupt mask 0 |
| `0x122` | interrupt status 1 | interrupt mask 1 |
| `0x124` | address status | – |
| `0x126` | bus status | auxiliary command |
| `0x128` | – | address |
| `0x12A` | – | serial poll |
| `0x12C` | command pass-through | parallel poll |
| `0x12E` | data in | data out |

**MODELED**, commands and queries, in both directions: addressing, data with EOI, device clear, remote
and local. Serial and parallel poll are not. Use `Machine.HPIBWrite` and `HPIBQuery`; the driver and the
comparison with the real 8593E are in [HPIB_9914.md](HPIB_9914.md).

**Which interface is fitted** is read from the descriptor byte `0x11E` at boot (ROM `0x2EE8`): 0 = HP-IB,
4 = HP-IB combination board with a keyboard port at `0x140`, 8 = RS-232. The default is 0.

`InstallHPIB()` selects 4 and an older model (`0x140`, `0x142`, `0x148`, `0x160`, and `TMS9914A` at
`0x600–0x60F`, `tms9914a.go`). It only receives; do not use it for HP-IB traffic. The firmware does not
use `0x600–0x60F` for HP-IB (§5.8).

### 5.4 Digital demodulator port `0x75C` (select) / `0x75E` (data) — §6.1

Word-only. `0x75C` write → `abus.writeSelect`; `0x75E` read → `abus.readData`; `0x75E`
write → `abus.writeData`. Selects `0x95`–`0x97` = 24-bit word out, `0x9A` = status, `0x9F` = word in.
**MODELED** (§6.1).

### 5.5 A16→A7 analog-interface I/O bus `0x728` (select) / `0x72A` (data) — §6 a7IOBus

Word-only. `0x728` write → `a7bus.writeSelect`; `0x72A` read → `a7bus.readData`; `0x72A`
write → `a7bus.writeData`. 16-register file: regs 2, 3, 4 and part of 7 are the frequency counter, the others
are last-written latches.

### 5.6 A16 system-ID / strap registers — §6 SystemID

| Offset | Const | Value | Status |
|---|---|---|---|
| `0x73C` | `SystemIDWord73C` | `0x0018` → board_id 3 → **IDNUM 0x2191 (8593)** | MODELED (IDNUM only) |
| `0x73E` | `SystemIDWord73E` | `0x0000` | MODELED |
| `0x77C` | `SystemIDWord77C` | `0x0100`: option bits, **0 = fitted**. Bit 8 = DRTS card absent; bits 0–3 (CARD, FADC, TV, QPD), 7 (TG), 9 (GATE) and 10 (NBW) read as fitted and are modelled, see §6.7 | MODELED |
| `0x77E` | `SystemIDWord77E` | `0x0000`: bit 13 = digital demodulator, Option 151, 0 = fitted (tested at ROM `0x5ECA2`); reads as fitted, see §6.1 | MODELED |

`HP8593AMMIO.SystemID` holds the four words; change it before reset to fit or remove an option.

The interface board has its own descriptor at `0x110–0x11E` (§5.3).

### 5.7 POST / self-test hardware models

| Offset | Behavior | Status |
|---|---|---|
| `0x614`,`0x616` | preset to `0xFF` at construction — POST-bypass strap (ROM `0x49A0` "mark all pass" branch) | STUB (faithful bypass) |
| `0x700–0x77F` | writes update `addrLatch` (read back at `0x320000`) | MODELED |
| `0x780–0x7FF` | read **mirrors** `0x700–0x77F` (low addr bit 7 undecoded) — the f700↔f780 data-path loopback the POST `0x4A0E` test verifies | MODELED |

POST result word = `NOT(0xFFF612):NOT(0xFFF610)`; with the bypass strap + loopback mirror +
address latch + the HD63484 read-back (§7), the result is **`0x0000`** (clean — no FAIL line).
Full RE: [POST_SELFTEST.md](POST_SELFTEST.md).

### 5.8 Registers the firmware uses that are not understood

All are backing store only (**STUB**); the firmware runs without more.

| Offset | What the firmware does |
|---|---|
| `0x604`, `0x606`, `0x608` | written at boot and in the self-test: `0xFF`, `0xFF`, `0xFA` or `0xF2` (ROM `0x32AA`, `0x4942`, `0x498C`) |
| `0x60A` | the self-test expects `0x0F`, and `0xF0` after inverting it (ROM `0x4922`) |
| `0x618` | self-test: writes `0xFF`, then a single 0 bit in turn, and reads bit 0 each time (ROM `0x4948`–`0x4988`), which looks like reading straps. Bit 1 is switched at ROM `0x1C36` |
| `0x620`, `0x624–0x62A` | a 24-bit value and the start command `0xE1` (ROM `0x2BC0`–`0x2BCC`), the layout of an MC68230 timer |
| `0x71A–0x71E` | only written by the address self-test |
| `0x720/722`, `0x724/726`, … `0x738/73A`; `0x744/746`, `0x748/74A`, `0x74C/74E`; `0x770/772`, `0x774/776`, `0x778/77A` | searched at boot for cards: writes `0x8000` to the first of each pair and reads the second (ROM `0x28494`). It looks for `0xFFFB` and `0xFFF7`; which cards answer so is not known. None are fitted |
| `0x801`, `0x80B`, `0x80F` | bytes, used by the code at ROM `0x2F456`–`0x2FE2C`; not used in a normal boot |

---

## 6. Peripheral device models (detail)

### 6.1 Digital demodulator card, Option 151 (`analogbus.go`, `digitaldemod.go`)
**Corrected 2026-12-27:** this port was taken for an ADC, multiplexer and DAC on the CPU board. It is the
host port of the signal processor on the digital demodulator card.

- **It is that card:** the routines that drive the port report `DD DSP FAIL` (ROM `0x5E34A`) and
  `DD DSP ERROR` (`0x5E36E`), and the options screen lists what the presence test finds as `DD/FADC`. The
  service guide (08590-90316, chapter 10) says Option 151 supplies "fast time domain sweeps, digital
  demodulation measurements, and DSP-assisted measurements". Its limits for the negative peak detector,
  800 ms with Option 151 and 200 ms with Option 101, are the two in the firmware (ROM `0x95BE`).
- **The processor is of the Motorola DSP56001 family:** eight host registers in that chip's order, with
  its power-up values, and words clamped to signed 24 bits (ROM `0x5E378`). This is inferred: the part
  has not been read from a card or a parts list.

Writing `0x90` + *n* to `0x75C` selects host register *n* for writing, `0x98` + *n* for reading.

| Select | Host register | Status |
|---|---|---|
| `0x90` | interrupt control | stored |
| `0x91` | command vector (`0x12` at power-up) | stored |
| `0x93` | interrupt vector (`0x0F`) | stored |
| `0x95`, `0x96`, `0x97` | word to the processor, bits 23–16, 15–8, 7–0; the last one sends it | MODELED |
| `0x9A` | status (`0x06`): bit 0 = a word is waiting, bits 1–2 = ready for the next one, bits 3–4 = flags set by the processor. Bit 0 sets 8 status reads after a word was sent. Bit 4 is set while the calibration table waits to be read; the meaning of bit 3 is not known | MODELED, bit 3 always 0 |
| `0x9D`, `0x9F` | word from the processor, bits 23–16 and the low 16 bits; the second one takes it | MODELED; replies other than samples are a constant |
| `0x20` | written before the start-up handshake (ROM `0x5E33A`), probably a reset | stored |

The firmware also has remote commands for the card (`DDCMD`, `DDSEND`, `DDREAD`, `DDMEAS` and others).
**GAP:** only the fast sweeps are modelled, not demodulation.

A message is the number of parameters, the parameters, and a function code. Seen from the firmware:

| Code | Parameters | Meaning |
|---|---|---|
| `0x91` | 7: –, sample period in 0.1 µs, –, detector (0 sample, 1 positive, 2 negative peak), –, –, – | set up a sweep |
| `0x90` | – | arm |
| `0x94`, `0x95` | 2: number of samples, first sample (0 = at the trigger) | read them, 10 bits signed, one per read of `0x9F` |
| `0x20` | 4, the first is a count | that many words follow |
| `0xA7` | – | the level now, as a signed word, follows |
| `0xAC` | reference level (0.01 dB), gain setting, step number | one step of the calibration at the end of `CAL AMP`; three words follow, and 3 as the last one means "repeat" |
| `0xAD` | – | end of those steps |
| `0xAE` | – | 120 words of 24 bits follow, with status bit 4 set: the correction table |
| `0xAF` | – | the firmware sends that table back: 120 words follow |
| `0x8B`, `0x8D`, `0x8F`, `0x92`, `0x93`, `0x97`, `0x9E` | 0 to 4 | not decoded |

### 6.2 a7IOBus — A16→A7 analog I/O bus (`a7iobus.go`, embedded in MMIO)
Programs the A7 assembly (YTO/LO tune, band switch, sweep ramp, ref-level DAC, BW companding)
and reads A7/A25 status. Select word `(reg<<8 & 0x0FFF) | ($AD7C & 0xF000)`; reg = `(sel>>8)&0xF`.
- **Regs 2–4, reg 7 bits 4–7:** the frequency counter, an Intel 8254 (`locounter.go`). The firmware
  corrects its tuning from it, and waits for its status at ROM `0x22818`. The marker counter
  (`MKFC ON`) uses it too, on the LO and on the last IF. **MODELED.**
- **Reg 7 bits 0–3:** bit 0 = locked to the 10 MHz reference (clear shows `REF UNLOCK`, ROM `0x22784`), bit 1 =
  sampling oscillator locked (clear shows `SMPLR UNLCK`, ROM `0x23DFC`), bit 2 clear = oven reference fitted, bit 3 =
  hardware variant. Both are locked. **MODELED.**
- **Reg 0:** sampling oscillator for the counter. **Reg 6:** FM range and what is counted. **MODELED.**
- **Others:** last-written latches. **STUB.** Diagnostics: `A7ReadHist`/`A7WriteHist` when env `A7_LOG` set.
- Full RE: [A7_ANALOG_IO_BUS.md](A7_ANALOG_IO_BUS.md).

### 6.3 HPIB9914 — HP-IB controller (`hpib9914.go`, `NewHPIB9914()`)
The chip of §5.3 together with a bus controller: `Write` and `StartRead` queue bus traffic, `Clear`
is a device clear, `GoToLocal` returns the instrument to local, `Received` gives the reply. A device clear
also presets the instrument; the firmware does that.

### 6.4 Clock — the clock chip (`clock.go`, `NewClock()`)
An OKI MSM6242-class chip. Registers are at odd offsets, one BCD digit each: seconds `0x01/03`, minutes
`0x05/07`, hours `0x09/0B`, day `0x0D/0F`, month `0x11/13`, year `0x15/17` (units first), and control at
`0x1B`, `0x1D`, `0x1F` (`0x1B` bit 1 = busy, always clear). `SetTime` sets it; the default is 1998-06-15
12:00, and it does not advance. **MODELED.**

### 6.4b ATKeyboard — external AT keyboard receiver (`atkeyboard.go`, `NewATKeyboard()`)
Backs `0xEF8000–0xEF80FF`. The GUI sends the computer's keyboard here; the firmware gives many
front-panel functions a key on it ([KEYBOARD_MAP.md](KEYBOARD_MAP.md)). Byte-inject
AT Set-2 scan codes: `0xEF8002` bit 1 = data-ready (status); `0xEF8000` = scan-code byte (consumed
on read). `Enqueue(ATMake(k)...)`/`ATBreak(k)` push make/break sequences; `Pending()` gates IRQ4.
Full Set-2 table (`atSet2`) + `ATKey` enum (A-Z, 0-9, punctuation, F1-F12, arrows, numpad). MODELED.

### 6.5 SweepEngine — video-ADC sweep model (`sweepengine.go`, `NewSweepEngine()`)
Feeds `0xFFF200` (when `SweepActive`). Readings are 12-bit. Writes to `0xFFF200` select the converter input: bit 8 = ground,
bit 0 = +2 V reference, bits 8 and 9 = halfway, bit 9 = the A7 board's monitor line, none = video. The firmware measures these at boot to
scale the trace, so they must be right for levels to read correctly. Faithful semi-physical analog via `pkg/emu/analog`
(`SpectrumModel` = thermal noise + CAL OUT + LO feedthrough + injected tones; `Detector` = dBm→count).
- **Signals always present.** CAL OUT is connected to the input: 300 MHz at −20 dBm with a square wave's
  harmonics up to 2.7 GHz. The first LO leaks through the mixer and shows at 0 Hz, −10 dBm with 10 dB of
  attenuation and more with more attenuation. Below 0 Hz every signal appears mirrored. `CAL FREQ` needs
  all of these. The levels of the feedthrough and of the even harmonics are estimates.
- **Comb generator.** `COMB ON` clears bit 15 of `0xFFF714`, which makes lines 100 MHz apart up to 26.5 GHz.
  They reach the input when the cable is on COMB OUT instead of CAL OUT: `ConnectComb`, "In:" in the toolbar
  of `make gui` (Ctrl+K), or `gpibserver -comb`. As on the real unit, `CAL YTF` and `CAL MXR` need the cable there and
  `CAL FREQ` and `CAL AMP` need it on CAL OUT; `CAL FREQ` checks this by switching the comb on and off
  (ROM `0x4602A`). The lines' level, −8 dBm at 1 GHz and −32 dBm at 22 GHz, is an estimate.
- **Preselector** (`pkg/emu/analog/preselector.go`). Above 2.9 GHz it takes level from signals that it is not
  tuned to, but not from the noise. It is 40 MHz wide, an estimate. Its tuning follows `0xFFF70C`, `0xFFF70E`
  and `0xFFF706`; see [A7_ANALOG_IO_BUS.md](A7_ANALOG_IO_BUS.md), "Receiver settings".
- **Mixer bias** (`unit.go`). Bits 0–11 of `0xFFF714` set the bias of the mixer used above 2.9 GHz. Away from the
  best value for the band, signals lose level; how fast is an estimate. `CAL MXR` finds the best values, with the
  cable on COMB OUT and after the passcode `CF -2001HZ;`. A new machine has the firmware's own values stored.
- **Monitor line** (`ramp.go`). Bits 11–13 of `0xFFF716` choose what it carries: 0 main coil drive, 1
  preselector drive, 2 FM coil span, 3 main coil span, 4 sweep ramp (`DET SWPR`; −10 V at the bottom of the
  screen, +10 V at the top). The last three are modelled; the others read half way.
- **Settings come from the firmware's register writes** (`receiver.go`): frequency, span, bandwidth,
  reference level and log or linear detector. Registers and formulas:
  [A7_ANALOG_IO_BUS.md](A7_ANALOG_IO_BUS.md), "Receiver settings". The fields `StartHz`/`StopHz` apply
  only until the coarse tuning DAC is written.
- In zero span all 401 points are at one frequency. A span that crosses bands is mapped segment by
  segment (`Segment`), from the firmware's table of first points at `0xFFAE88` and the segment number
  `b0c8`.
- The bottom of the screen reads 0, 80 dB below the reference level on the log scale and no signal on the
  linear one (`Detector.Height`). The top reads `0xDC0`, and the converter goes on to `0xFFF`, so a signal
  above the reference level shows a little above the graticule. `CAL AMP` needs those readings to set the
  gain (ROM `0x484C2`). The exact value is an estimate: the middle of what the firmware accepts.
- Each point takes the highest level across its share of the span, so a narrow tone is not missed.
- Displayed noise: `NoiseFloorDBm` (−72) plus up to `NoiseAmpDB` (6), for a 1 MHz bandwidth and 10 dB
  of attenuation. It follows the bandwidth and the input loss.
- `SetSignals` drops tones outside the present sweep and limits levels to the screen. To inject a tone
  whatever the settings, append to `Spectrum.Signals`.
- `Machine.LoadCalDump` also gives the hardware the constants in that CAL DUMP (`SetUnit`,
  `unit.go`): tuning, bandwidths, and its gain, flatness, log-amplifier and peak-detector errors. The
  firmware's corrections then cancel them. Flatness lowers signals but not the noise, so the displayed
  noise rises with frequency.

All **MODELED**. For each sweep the firmware writes run to `0xFFF300`, waits for bit 11 (triggered),
selects its IRQ6 handler, restarts the reading timer, starts the ramp and sets `0xFFF200` bit 13
(ROM `0x188B6`, `0x18A8C`, `0x171F6`). From then on `driveSweepCycle` raises IRQ6 once per period of
the timer, so a sweep takes the time it is set to. Up to 50 ms there is one reading per point; slower
sweeps take `bf3c` readings per point, about 40 per second of sweep time. The handler ends the sweep
itself: it clears bit 13, sets `befa` bit 13 and writes "stop" to `0xFFF300`. A span that crosses
bands is swept in segments; the firmware moves `bf30` to the end of each one.

**Marker counter.** With `MKFC ON` the firmware also moves `bf30` to the marker (ROM `0x1D38C`). The ramp
stops there, and the firmware counts the LO, the signal in the 21.4 MHz IF and the LO again (ROM `0x2376C`–`0x23A5A`).
The signal is at LO − 3921.4 MHz + 21.4 MHz − IF count in the low band. Then the sweep goes on. With
no signal in the bandwidth the model's IF count is 21.4 MHz, so the result is the marker's own frequency.

**Fast converter sweeps** (`a9a0` >= 0). The firmware leaves two kinds of sweep to a fast converter:
zero span below 20 ms, and every span with `DET NEG`. It takes `a9a2` samples per point and keeps the
lowest (`DET NEG`), highest or first. Each sample holds the level of its own moment in the sweep, or
the lowest or highest one until the next sample (`FastVideo`). With `DET NEG` the firmware limits the
sweep time to 200 ms, because the fast ADC card reads as fitted; with only the digital demodulator
the limit is 800 ms (ROM `0x95BE`). In a span with several segments each has its own sweep time, in the
table at `0xFFAEA0` (at least 20 ms).

IRQ1 (`0x2AB8`) also ends a running sweep. The model raises it once, at the end of the sweep time,
for sweeps taken by a fast converter (`a9a0` >= 0): those fill the converter's own memory and get no
IRQ6. That it marks the end of the ramp is inferred from the firmware.

### 6.5a AUX IF OUTPUT — rear panel (`ifoutput.go`, `IFOutput()`)

The input moved to 21.4 MHz and mirrored (both bands mix with the LO above the signal),
after the resolution bandwidth filter; a signal at the reference level gives −10 dBm.
`pkg/emu/radio` turns it into the samples of a simulated RTL-SDR, with the modulation of
the demo signals. Between updates, every 10 ms, a sweeping LO is taken as standing still.
Test: `TestIFOutput`.

### 6.6 SystemID — strap constants (`systemid.go`)
Four `uint16` words read at `0x73C/73E/77C/77E` (§5.6): the model number (8593) and the fitted options.
Change `MMIO.SystemID` before reset to fit or remove a card.

### 6.7 Option cards

The firmware sees all of these as fitted (§5.6). Each is a field of `HP8593AMMIO`, and by
default none of them changes the trace. "Select" registers marked *low* pick a register by the
one bit that is 0. Register meanings come from the ROM drivers and from recording what the
firmware writes for each command; the hardware itself has not been measured.

| Card (option) | Select / data | Field, source | What it does |
|---|---|---|---|
| Memory card (003) | `0x75A` / `0x758` | `Card`, `memcard.go` | 2 = address low, 3 = address high, 4 = read, 5 = write (both advance the address), 8 = status in the high byte (bit 0 ready, 1 write-protected, 2 present). Insert one with `Card.Insert(NewMemoryCard(size))`. |
| Tracking generator (010) | `0x766` / `0x764` | `TG`, `trackinggen.go` | 0 = level (bits 12–14: 8 dB attenuator steps, bits 0–11: DAC, 267.6 counts/dB), 5 = control (bit 7 output on), 6 = status (non-zero shows `TG UNLVL`). Set `TG.Through` to connect it to the input. |
| Fast ADC (101) | `0x750` / `0x752` | `FastADC`, `fastadc.go` | 8-bit, 16K sample ring. Sample period = (256 − code) × 50 ns. The start word selects the detector: bit 4 = peak, with bit 15 = the lowest. |
| TV trigger (102) | `0x756` *low* / `0x754` | `TV`, `tvtrigger.go` | Bit 0 = control (standard, field, sync polarity), bit 2 = line and mode: `0x1000`, `0x5000`, `0x7000` re-arm it for each sweep and `0xA000` turns it off. Give it a signal with `TV.Signal`; without one an armed sweep never starts. |
| Quasi-peak (103) | `0x762` *low* / `0x760` | `QP`, `quasipeak.go` | Bit 0 = control (`0x0D` in the low byte puts it in circuit), bit 2 = CISPR band and ×10 gain. |
| Time gate (105) | `0x76E` *low* / `0x76C` | `Gate`, `gatecard.go` | Bit 0 = control (bypass, level/edge, polarity), bit 1 = delay in µs, bit 2 = length in µs. Set the trigger input with `Gate.Input`. |
| Digital demodulator (151) | `0x75C` / `0x75E` | `abus`, `digitaldemod.go` | Fast converter for zero span below 20 ms and for `DET NEG`, see §6.1. |
| Narrow bandwidth (130) | `0x740` | `NBW`, `narrowband.go` | Bits 14–15 both set, or bit 13 set = bypassed. Register 7 bits 3–6 select 10, 30, 100, 200 or 300 Hz. The other registers are alignment DACs, below. |

**Narrow bandwidth card: alignment DACs** (register numbers of `0xFFF740`, names at ROM `0x212D4`)

| Register | Name | Sets | Set by |
|---|---|---|---|
| 0, 8, 1, 2 | `POLE0`–`POLE3` | tuning of the four filter poles (`0xFF9F68`–`6B`) | `CAL FREQ` |
| 2 | `POLE3`, 200 Hz filter | place of the notch that flattens the top (`0xFF9F65`) | `CAL AMP` |
| 9, 0xA | `POLE2Q`, `POLE3Q` | width; in the 200 Hz filter `POLE3Q` is the depth of the notch | `CAL AMP` |
| 0xB | `GAIN` | gain, about 0.2 dB per step | `CAL AMP` |
| 4, 0xC | `DET`, `DCLOG` | detector and log amplifier offsets | `CAL AMP` |
| 3 | `VCXO` | the card's oscillator (`0xFF9F64`) | `CAL FREQ`; not modelled |

To tune the poles, the firmware clears bit 7 of register 7, which connects the card's own oscillator, and
sweeps each DAC during a zero-span sweep (ROM `0x218B2`). It keeps the setting with the highest reading.
What each DAC does follows from the firmware. How far it reaches per step is an estimate that the firmware's
searches settle with (`narrowband.go`).

Limits:

- With the straps as they are, the firmware uses the digital demodulator (`0x75C`/`0x75E`) for fast sweeps
  and only initialises the fast ADC card. Set `MMIO.SystemID[3] = 0x2000` before reset to use the card.
- The FM demodulator and audio registers of the TV and quasi-peak cards are latched only.
- The firmware's default tracking generator calibration limits the DAC, so levels in the upper part
  of each attenuator step come out up to about 4 dB low, and 0 dBm gives −6.7 dBm.

---

## 7. HD63484 ACRTC display (`pkg/emu/device/hd63484/`)

The display controller is the **HD63484 "ACRTC"** (U301 = `1820-6351`; U305/U306 = 2×256-Kbit
SRAM = 64 KB VRAM). The legacy name "SCI" persists in the code; the protocol at `0xFFF5FC/5FE`
IS the HD63484 command set.

### 7.1 Display geometry (from the firmware's init table, ROM `0xA95E`) — MODELED
- **2 bits per pixel** (`CCR` = `0x0180`), 8 pixels per word: text and graticule in colour 1, the trace in
  colour 2, so each can be erased alone.
- **Displayed raster: 512×256.** `MWR1` = 64 words per line, `SP1` = 256 lines, starting at `SAR1` + 1; the
  one word is the board's pipeline delay (`externalSkew`). The 64 KB of video RAM hold more than that.
- **Drawing origin:** the firmware sets it with ORG (`0x4003`, `0xA450`), and the chip draws with Y
  upwards from there. On screen X runs from −40 to 471 and Y from −22 to 233; the graticule is X 0–400.
- `RenderFrame` stretches the raster to 512×384, the CRT's 4:3 shape.

### 7.2 Command port `0x5FC` / status `0x5FD` / data `0x5FE`

**Port routing (`mmio.go`, measured over a full 200M-cycle boot — `0x5FC`=Word-W only,
`0x5FD`=Byte-R only, `0x5FE`=Word-R/Word-W only):**
- **Command `0x5FC` (Word-W)** → `Display.WriteCmd` (Address-Register load; AR=0 selects the
  command FIFO, AR≠0 selects a control register).
- **Status `0x5FD` (Byte-R)** → `Display.ReadStatus`: always done and ready for a word
  (bits 0, 1, 5), with bit 2 set while the read FIFO holds one. The real controller takes
  time over each command; the model finishes at once.
- **Data `0x5FE` (Word-R/W)** → `Display.WriteData` / `Display.ReadData` (command FIFO on
  write, read FIFO on read).
- A **boundary guard** (`mmio.guardDisplayPort`) panics on any non-word access to `0x5FC`/`0x5FE`
  — those would bypass the word-forwarding and be silently absorbed by the backing store.

**Faithfulness contract (`strict.go`).** The driver must never silently ignore a command or
register access. Anything not faithfully modeled hits `unimplementedf` and **panics
deterministically**. The only escape is the explicit, justified **allowlist** (`allowedUnmodeled`)
— store-only control registers and framed-but-unrendered commands, each with a written reason.
Keys: `cmd:<op>`, `ar:<0xNN>`, `wpr:<0xNN>`, `mmio:<0xNNN>`.

**Command FIFO (AR=0)** parsed by `decoder` (`parser.go`). The commands, and how a
pixel is drawn, are in [HD63484_DRAWING_COMMANDS.md](HD63484_DRAWING_COMMANDS.md). All
commands the firmware uses are MODELED. ELPS, arcs, PAINT, RPTN, SCAN, area copies and
unknown opcodes **panic**.

**Control registers (AR≠0)** decoded by `writeControlReg` (`strict.go`): display-address set
(`0xC8` RAR1, `0xCA` MWR1, `0xCC/0xCE` SAR1) set the displayed area; all other control
registers (`0x02` CCR, whose bit 15 drops a half-sent command, `0x04` OMR, `0x06` DCR, `0x82–0x8a` raster timing, `0x92–0x9c` window/cursor,
`0xe0–0xea` cursor/zoom) are **store-only latches**, each allowlisted with a reason (no observable
effect on the picture). Any un-allowlisted control register **panics**.

- **Read FIFO (`0x5FE` read)** — MODELED. RD and RPR put words in it; status bit 2 is set
  while it holds any. The POST display-RAM test (ROM `0xD6B2`) fills the frame buffer
  with CLR and reads it back with RD (POST bit `f612.7`).

### 7.3 Rendering (`scanout.go`, `render.go`) — MODELED
- `RenderScanout()` is the raster the display registers describe: `SP1` lines of `MWR1`
  words from `SAR1`+1, 512×256 at 2 bits per pixel. `RenderFrame()` stretches it to
  512×384, the CRT's 4:3 shape. The one word added is the board's pipeline delay.
- Both planes are drawn in one amber; their real brightness is unknown.

---

## 8. Known gaps (summary)

| Area | Status | Note |
|---|---|---|
| Digital demodulator (151) | partial | Fast sweeps only; no demodulation (§6.1). |
| Digital demodulator's calibration table | contents not decoded | The model returns one that passes the firmware's check (`0x5E3E2`) and corrects nothing. |
| EMI filters (9 and 120 kHz) after `CAL AMP` | approximate | The firmware sets these 6 dB down. The model's filters are Gaussian and the real ones have wider skirts, so their DACs settle 13 to 16 counts from the real unit's. The other filters agree. |
| `DET NEG` with `MKFC ON` | GAP | A single sweep (`TS`) does not end: the firmware counts at the marker again and again, because a fast converter sweep of no points does not move its pointer. Whether a real unit does this is not known. |
| Spans of 50 kHz and less without calibration data | as the firmware does | It starts with an FM coil span constant of 0 (`9F50`), so they show as zero span until `CAL FREQ` has run or data is loaded. |
| `DRTS` card (`0x768`/`0x76A`) | not fitted | The only option marked absent; see [HPIB_9914.md](HPIB_9914.md). |
| HP-IB serial and parallel poll | GAP | §5.3. |
| RS-232 interface | GAP | Only the HP-IB descriptor is used. |
| Demodulator and audio parts of the TV and quasi-peak cards | latched only | §6.7. |
| Registers in §5.8, `0x310000` | STUB | Purpose not known. |

The trace, the ADC and lock annunciators, the frequency counter, HP-IB replies and the dotted grid, listed
here before, are modelled. The ADC limits at preset: ground must read `0x005`–`0x08C` and +2 V
`0xBA4`–`0xFDF`; `ADC-TIME FAIL` means a sweep overran its timeout (ROM `0x17484`).

---

## 9. Boot & test entry points

- **`Machine.New8593A(romImage)`** wires the map above; **`CPU.Reset()`** then
  **`Machine.BootToOperating(maxCycles)`** (LoopBreaker + periodic IRQ5) is the canonical boot
  (~5.7M cycles to the operating region). **`BootToOperatingFaithful`** runs the real
  ROM-checksum + march-RAM test with no LoopBreaker.
  **`BootToOperatingWithSweep(maxCycles)`** also runs the sweep hardware, so the firmware sweeps and
  **draws the trace**. Use this for a live instrument.
- **`Machine.HPIBWrite` / `HPIBQuery`** send commands and read replies; **`Machine.LoadCalDump`** loads a
  real unit's calibration. **`PressKey` / `TurnKnob`** work the front panel.
- Phase gates (in `internal/emutest` + `pkg/emu/machine`): DiffCores (Musashi==Unicorn prologue),
  boot milestones, `TestMachineBootScreen` (pixel-compares the 512×384 golden),
  `TestPOSTSelfTestPasses` (asserts POST `0x0000`).
- Tools: see [cmd/README.md](../cmd/README.md).
