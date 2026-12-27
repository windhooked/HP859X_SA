# HP 8593A — Emulated Hardware Reference

Full register-level reference for the hardware modeled by this emulator, derived
from the Go device code (`pkg/emu/...`). Each device/register is marked:

- **MODELED** — faithful behavior (real state machine / data path).
- **STUB** — constant / always-ready override / backing-store-only (enough to keep
  the firmware moving, not faithful).
- **GAP** — unmodeled / known-incomplete (reads return 0 or a placeholder).

Cross-references: the real A16 board is documented in
[rom_analysis.md](rom_analysis.md); calibration/self-test architecture in
[POST_SELFTEST.md](POST_SELFTEST.md); display geometry in
[CRT_GEOMETRY_DIAGNOSIS.md](CRT_GEOMETRY_DIAGNOSIS.md); the trace blocker in
[DRIVETICK_BLOCKER.md](DRIVETICK_BLOCKER.md).

---

## 1. System overview

- **CPU:** Motorola 68000, 16 MHz, **big-endian**, 24-bit address bus (`AddrMask =
  0xFFFFFF`; upper byte ignored). Firmware: **Rev L 98.06.15**, 1 MB across 4×27C020.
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
| `0x200000–0x20FFFF` | 64 KB | **CalNVRAM** (A16A1 battery-backed cal SRAM; U114 PAL `LCAL`) | `device.CalNVRAM` | MODELED (blank+checksum) |
| `0x2FC000–0x2FFFFF` | 16 KB | **CalRAM** (cal-data working buffer / scratch) | `bus.RAM` | MODELED (RAM) |
| `0x320000–0x32000F` | 16 B | **A16 write-address latch** (POST address-decoder readback) | `mmio.AddrLatch()` | MODELED |
| `0xEF4000–0xEF401F` | 32 B | **FrontPanel** µC (keys + RPG + **BCD RTC** at `0x01–0x17`; PAL `LRTC`; IRQ3) | `device.FrontPanel` | partial (see §6.4) |
| `0xEF8000–0xEF80FF` | 256 B | **ATKeyboard** / MC68230 PIT (AT scan codes; external keyboard; PAL `LKBD`; IRQ4) | `device.ATKeyboard` | MODELED (byte-inject) |
| `0xFC0000–0xFEBFFF` | 176 KB | **DLPRAM** (DLP heap + symbol table; `$bb4e`/`$bb54`) | `bus.RAM` | MODELED (RAM) |
| `0xFEC000–0xFEFFFF` | 16 KB | **TestRAM** (lower half of the march-test range) | `bus.RAM` | MODELED (RAM) |
| `0xFF0000–0xFFEFFF` | 60 KB | **RAM** (stack `SP=0xFF948A` + firmware variables) | `bus.RAM` | MODELED (RAM) |
| `0xFFF000–0xFFFFFF` | 4 KB | **MMIO** window (§5) | `device.HP8593AMMIO` | mixed |
| `0x310000` | — | sweep-generator output latch (write-only) | *unmapped* | GAP (OnFault→0) |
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
| IRQ3 | `0x002B1E` | front-panel | key/RPG event; sets RAM `bc67.0` / `bd77.0` |
| IRQ4 | `0x002642` | HP-IB | TMS9914A service |
| IRQ5 | `0x003ECE` | timer tick | increments RAM timer counter (`$bfca`); **must be injected periodically** by tests/tools or timer-wait loops never exit |
| IRQ6 | `0x004088` | sweep sample capture | reads ADC (`$f200`) → store-to-`(A5)+` (capture, dispatch `0x40B8`) or end-of-sweep (`0x40C2`), vectored via `$bf34` |
| IRQ7 | `0x003A9E` | NMI | |

**IRQ injection protocol:** `CPU.SetIRQ(level)` → run ~400 cycles to service → `CPU.SetIRQ(0)`.
The device models do **not** assert IRQs themselves; the run loop drives them (e.g.
FrontPanel raises IRQ3 while `Pending()`; TMS9914A exposes `IRQAsserted()` as a predicate).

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
  startup checksum sweep at ROM `0x454A`, clearing "CAL: USING DEFAULTS". **GAP:** real
  per-band correction tables are all-zero (defaults substituted).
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
are relative to `0xFFF000`. Multi-chip: 8254 timer, sweep registers, HD63484 ACRTC, TMS9914A
HP-IB, the two indirect analog buses, and the A16 strap/POST registers.

### 5.1 Sweep / detector

| Offset | Name | Read | Write | Status |
|---|---|---|---|---|
| `0x200` | **converter** | word, **only when `SweepActive`**: the reading (§6.5); else backing store | input and detector select; bit 13 = each reading raises IRQ6 | MODELED (`sweepcontrol.go`) |
| `0x300` | **sweep control and status** | bit 12 = reading ready (always set); bit 11 = triggered, sweep in progress | bit 3 = run (arm the trigger); clear = stop | MODELED (`sweepcontrol.go`) |
| `0x400` | ADC / sweep-DAC output | backing store | written by IRQ5 handler | STUB |
| `0x634` | timer interrupt ack | backing store | write 1 to ack IRQ5 | STUB |
| `0x700–0x718` | LO, span, bandwidth, gain and attenuator controls | backing store | set up the sweep model (§6.5) | MODELED |

### 5.2 HD63484 ACRTC display (offsets `0x5FC–0x5FF`) — see §7

| Offset | Name | Read | Write | Status |
|---|---|---|---|---|
| `0x5FC` | command register | — | word → `Display.WriteCmd` | MODELED |
| `0x5FD` | **status byte** | overridden to `sciStatusReady = 0x27` (bits 0,1,2,5 all "ready") | re-asserts ready bit | STUB (always ready) |
| `0x5FE` | data / FIFO port | word → `Display.ReadData()` (block read-back; §7) | word → `Display.WriteData`: AR=0 → command/parameter FIFO; AR 0xC8..0xCF → display-address register (RAR1/MWR1/SAR1, page-flip — §7.1) | MODELED |

### 5.3 TMS9914A HP-IB (offsets `0x600–0x60F` + FP data path) — §6

| Offset | Read (R regs) | Write (W regs) | Status |
|---|---|---|---|
| `0x600` | IS0 | IMR0 | STUB |
| `0x602` | IS1 | IMR1 | STUB |
| `0x604` | ADSR | AUXCR (only `swrst` honored) | STUB |
| `0x606` | BSR | ADR | STUB |
| `0x608` | — | SPMR | STUB |
| `0x60A` | CPTR | PPR | STUB |
| `0x60E` | **DIR** (drains 1 byte from input buf; clears IS0.BI) | CDOR (not transmitted) | MODELED in / GAP out |
| `0x160` | `0x03` if `PendingInput()>0` else `0` (FP-port HP-IB status) | — | MODELED |
| `0x140` | `HPIB.ReadByte(0xE)` (pops DIR; FP-port HP-IB data) | — | MODELED |

Byte-width only; odd offsets / idx≥8 ignored. `0x610–0x61F` not routed.
The firmware's actual HP-IB **TX** register is **`0x122`** (the option-board parallel
interface, *not* the TMS9914A CDOR) — hooked via `MMIO.HPIBTx` (and `TMS9914A.OnTX`
for the chip path) to capture responses.

**HP-IB / RS-232 option board (Option 041/043) — `device.HP8593AMMIO.InstallHPIB()`.**
HP-IB is an *add-on option*, detected via the I/O-board descriptor at `0x110`
(16 bytes; byte `0x11E` → RAM `bf09`: 4=HP-IB, 8=RS-232, 0=none; read at ROM 0x2EA4).
The option board has its own serial-interface chip at `0x120–0x14F`. When installed,
the boot runs a handshake against it (ROM 0x3004+): writes command bytes to `0x148`
and polls bit 0 "ack" (waits SET, e.g. 0x300A) + bit 1 "busy" (waits CLEAR, e.g.
0x3070). Models (only when `HPIBInstalled`):

| Offset | Behavior | Note |
|---|---|---|
| `0x11E` | `0x04` (HP-IB present) | sets `bf09=4` |
| `0x148` | `0x01` (bit0 set "ack", bit1 clear "busy") | satisfies both poll types → handshake completes |
| `0x142` | `HPIB.ReadByte(0xE)` | HP-IB data-in, IRQ4 receive path |
| `0x120` | bit 0 forced clear | transmitter-ready |
| `0x122` | `MMIO.HPIBTx(b)` | TX data out |

Default OFF (bare instrument; golden boot unaffected). With it installed the boot
reaches the operating loop (bf09=4, UI renders — the old "HP-IB regresses boot" issue
is fixed). RECEIVE works; query RESPONSE (CAL DUMP/ID? output) still emits nothing —
GAP. Uses IRQ4. See memory `hpib-option-board`.

### 5.4 Indirect analog ADC bus `0x75C` (select) / `0x75E` (data) — §6 analogBus

Word-only. `0x75C` write → `abus.writeSelect`; `0x75E` read → `abus.readData`; `0x75E`
write → `abus.writeData`. Select `0x9A`=ADC status (conversion state machine), `0x97`=DAC-low
(triggers conversion), `0x9F`=12-bit result. **MODELED** (ADC conversion state machine);
+2VREF channel is a GAP.

### 5.5 A16→A7 analog-interface I/O bus `0x728` (select) / `0x72A` (data) — §6 a7IOBus

Word-only. `0x728` write → `a7bus.writeSelect`; `0x72A` read → `a7bus.readData`; `0x72A`
write → `a7bus.writeData`. 16-register file: regs 2, 3, 4 and part of 7 are the LO counter, the others
are last-written latches.

### 5.6 A16 system-ID / strap registers — §6 SystemID

| Offset | Const | Value | Status |
|---|---|---|---|
| `0x73C` | `SystemIDWord73C` | `0x0018` → board_id 3 → **IDNUM 0x2191 (8593)** | MODELED (IDNUM only) |
| `0x73E` | `SystemIDWord73E` | `0x0000` | MODELED |
| `0x77C` | `SystemIDWord77C` | `0x0100`: option bits, **0 = fitted**. Bit 8 = DRTS card absent; bits 0–3 (CARD, FADC, TV, QPD), 7 (TG), 9 (GATE) and 10 (NBW) read as fitted and are modelled, see §6.7 | MODELED |
| `0x77E` | `SystemIDWord77E` | `0x0000`: bit 13 = fast converter on the CPU board (tested at ROM `0x5ECA2`), reads as fitted | MODELED |

`HP8593AMMIO.SystemID` holds the four words; change it before reset to fit or remove an option.

**GAP:** installed-option bits (Opt 026/027/041/043) and the I/O-board descriptor at
`0xFFF110`/`0x11E` (HP-IB presence) are **not wired** — option-detection reads them absent.
See [option-detection memory note].

### 5.7 POST / self-test hardware models

| Offset | Behavior | Status |
|---|---|---|
| `0x614`,`0x616` | preset to `0xFF` at construction — POST-bypass strap (ROM `0x49A0` "mark all pass" branch) | STUB (faithful bypass) |
| `0x700–0x77F` | writes update `addrLatch` (read back at `0x320000`) | MODELED |
| `0x780–0x7FF` | read **mirrors** `0x700–0x77F` (low addr bit 7 undecoded) — the f700↔f780 data-path loopback the POST `0x4A0E` test verifies | MODELED |
| `0x001–0x007`, odd bytes | Intel 8254 timer on 7.3728 MHz, control at `0x007`. Counter 0 (`0x001`) starts each reading. | MODELED (counter 0) |

POST result word = `NOT(0xFFF612):NOT(0xFFF610)`; with the bypass strap + loopback mirror +
address latch + the HD63484 read-back (§7), the result is **`0x0000`** (clean — no FAIL line).
Full RE: [POST_SELFTEST.md](POST_SELFTEST.md).

---

## 6. Peripheral device models (detail)

### 6.1 analogBus — A16 analog-control hybrid (`analogbus.go`, embedded in MMIO)
U47 12-bit ADC + 8-ch mux + DACs. Select-then-data via `0x75C`/`0x75E`.

| Select (`sel&0xFF`) | Read | Write | Status |
|---|---|---|---|
| `0x9A` ADC status | ready-pulse: `0x0000` busy except every **256th** read → `0x06` idle (ready bit1 + settled bit2) / `0x07` when conversion done (EOC bit0, self-clears after one pulse). A converting sample → done after **8** status reads. | stored | MODELED |
| `0x9F` ADC result | `uint16(latchedADC)&0x1FFF`; consumes conversion | stored | MODELED |
| `0x9D` ADC hi | `0x0000` (so 32-bit value = `0x9F` word); consumes conversion | stored | STUB |
| `0x97` DAC[7:0] | reg passthrough | store + **trigger conversion** (`sampleADC`) | MODELED |
| `0x96`/`0x95` DAC[15:8]/[23:16] | reg passthrough | store | MODELED (store) |
| `0x91` ctrl (mux ch) | reg passthrough | store; low 3 bits = mux channel | STUB |
| `0x90`/`0x93`/`0x20` ctrl/init | reg passthrough | store | STUB |
| other | `regs[sel&0xFF]` | store | STUB |

`sampleADC()` per mux channel (`regs[0x91]&7`): ch0 CRD_ANLG_2→0, ch1 VIDEO_IF→32, ch2
+2VREF→`0x100`, default→`int16(dac&0x1FF)`. **GAP:** ch2 +2VREF transfer function is a
placeholder — PRESET ADC cal (`fcn.5E6E8`) not fully satisfied → ADC-TIME/GND/2V annunciators
remain cosmetically. See [ANALOG_BUS_MODEL.md](ANALOG_BUS_MODEL.md).

### 6.2 a7IOBus — A16→A7 analog I/O bus (`a7iobus.go`, embedded in MMIO)
Programs the A7 assembly (YTO/LO tune, band switch, sweep ramp, ref-level DAC, BW companding)
and reads A7/A25 status. Select word `(reg<<8 & 0x0FFF) | ($AD7C & 0xF000)`; reg = `(sel>>8)&0xF`.
- **Regs 2–4, reg 7 bits 4–7:** the LO counter, an Intel 8254 (`locounter.go`). The firmware corrects
  its tuning from it, and waits for its status at ROM `0x22818`. **MODELED.**
- **Reg 7 bits 0–3:** bit 0 = locked to the 10 MHz reference (clear shows `REF UNLOCK`, ROM `0x22784`), bit 1 =
  sampling oscillator locked (clear shows `SMPLR UNLCK`, ROM `0x23DFC`), bit 2 clear = oven reference fitted, bit 3 =
  hardware variant. Both are locked. **MODELED.**
- **Reg 0:** sampling oscillator for the counter. **Reg 6:** FM range and fine counting. **MODELED.**
- **Others:** last-written latches. **STUB.** Diagnostics: `A7ReadHist`/`A7WriteHist` when env `A7_LOG` set.
- Full RE: [A7_ANALOG_IO_BUS.md](A7_ANALOG_IO_BUS.md).

### 6.3 TMS9914A — HP-IB controller (`tms9914a.go`, `NewTMS9914A()`)

> **Corrected 2026-12-26:** the HP-IB chip is at `0xFFF120–0xFFF12E`, modelled in
> `hpib9914.go`, not at `0x600`. See [HPIB_9914.md](HPIB_9914.md). The text below
> describes the earlier `0x600` model.
8 registers (`wregs[8]`/`rregs[8]`), `inputBuf`. **MODELED:** input drain (`DIR`/offset `0x60E`
pops one byte, clears IS0.BI), `Push([]byte)` (sets IS0.BI), `PendingInput()`, `IRQAsserted()`
= `(IS0&IMR0)|(IS1&IMR1) != 0`. **AUXCR** (offset `0x604`): only `swrst` (cmd 0, set bit) honored
(clears IS0/IS1); other aux commands stored, not executed. **GAP:** talker/listener state machine,
handshake, faithful IS0/IS1/ADSR/BSR semantics, CDOR transmit.

### 6.4 FrontPanel — front-panel µC (`frontpanel.go`, `NewFrontPanel()`, implements `bus.Device`)
Keys + RPG; IRQ3 on event. `regs[0x20]`, `pending`/`consumed` flags. Offset = `addr & 0x1F`.

| Offset | Read | Write | Status |
|---|---|---|---|
| `0x1B` status | `regs[0x1B] &^ 0x02` — always clears busy bit1 ("data ready") | store | STUB |
| `0x17` | `regs[0x17]`; **read sets `consumed=true`** (run loop drops IRQ3) | store | MODELED |
| `0x01,0x03…0x15,0x17` | matrix nibble regs | store | MODELED |
| `0x1D`/`0x1F` | control strobes | store | STUB |

API: `InjectMatrix([6]byte)` packs the 6-byte physical matrix into the 12 nibble regs (mirrors
ROM `0x3AB52`), sets `pending`; `SetBit(byteIdx,bit)` presses one bit; `Release()` clears regs
`0x01–0x17`; `Pending()`=`pending && !consumed`. **GAP:** the semantic key-code map (which matrix
bit = which physical key) is not decoded — injection is by raw bitmap.

**RTC (multiplexed on the same nibble regs `0x01–0x17`).** The 12 nibble registers carry a
battery-backed BCD real-time clock (LRTC = literal name; OKI MSM6242-class) read by ROM fcn.59E2C
in timedate mode: hi/lo nibble pairs for year(`0x17/15`)/month(`0x13/11`)/day(`0x0F/0D`)/hour(`0x0B/09`)/
min(`0x07/05`)/sec(`0x03/01`). When **no key is pending** the regs return `rtcNibble()` (BCD time);
when a key event is pending they return the injected matrix. `SetRTC(time.Time)` sets the clock;
default = Rev L build date 1998-06-15 12:00. MODELED. See memory `hardware-rtc-frontpanel`.

### 6.4b ATKeyboard — external AT keyboard receiver (`atkeyboard.go`, `NewATKeyboard()`)
Backs `0xEF8000–0xEF80FF` (MC68230 PIT serial), replacing the old zeroed-RAM PIT stub. Byte-inject
AT Set-2 scan codes: `0xEF8002` bit 1 = data-ready (status); `0xEF8000` = scan-code byte (consumed
on read). `Enqueue(ATMake(k)...)`/`ATBreak(k)` push make/break sequences; `Pending()` gates IRQ4.
Full Set-2 table (`atSet2`) + `ATKey` enum (A-Z, 0-9, punctuation, F1-F12, arrows, numpad). MODELED.
See memory `keyboard-dual-path`.

### 6.5 SweepEngine — video-ADC sweep model (`sweepengine.go`, `NewSweepEngine()`)
Feeds `0xFFF200` (when `SweepActive`). Readings are 12-bit. Writes to `0xFFF200` select the converter input: bit 8 = ground,
bit 0 = +2 V reference, bits 8 and 9 = halfway, none = video. The firmware measures these at boot to
scale the trace, so they must be right for levels to read correctly. Faithful semi-physical analog via `pkg/emu/analog`
(`SpectrumModel` = thermal noise + 300 MHz CAL + injected tones; `Detector` = dBm→count).
- **Settings come from the firmware's register writes** (`receiver.go`): frequency, span, bandwidth,
  reference level and log or linear detector. Registers and formulas:
  [A7_ANALOG_IO_BUS.md](A7_ANALOG_IO_BUS.md), "Receiver settings". The fields `StartHz`/`StopHz` apply
  only until the coarse tuning DAC is written.
- In zero span all 401 points are at one frequency. A span that crosses bands is mapped segment by
  segment (`Segment`).
- The converter's range is the height of the screen: 80 dB below the reference level on the log
  scale, 0 to the reference level on the linear one (`Detector.Height`).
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

**GAP:** `DET NEG` uses the fast converter during a frequency sweep. `FastVideo` only covers zero
span, so the trace is flat.

IRQ1 (`0x2AB8`) also ends a running sweep. The model raises it once, at the end of the sweep time,
for sweeps taken by a fast converter (`a9a0` >= 0): those fill the converter's own memory and get no
IRQ6. That it marks the end of the ramp is inferred from the firmware.

### 6.6 SystemID — strap constants (`systemid.go`)
Four `uint16` constants read at `0x73C/73E/77C/77E` (§5.6). MODELED for IDNUM=8593. The I/O-board
descriptor at `0x110`/`0x11E` (HP-IB/RS-232 option) is now modeled via `MMIO.InstallHPIB()` (§5.3,
default OFF). Other option bits not separately wired.

### 6.7 Option cards

The firmware sees all of these as fitted (§5.6). Each is a field of `HP8593AMMIO`, and by
default none of them changes the trace. "Select" registers marked *low* pick a register by the
one bit that is 0. Register meanings come from the ROM drivers and from recording what the
firmware writes for each command; the hardware itself has not been measured.

| Card (option) | Select / data | Field, source | What it does |
|---|---|---|---|
| Memory card (003) | `0x75A` / `0x758` | `Card`, `memcard.go` | 2 = address low, 3 = address high, 4 = read, 5 = write (both advance the address), 8 = status in the high byte (bit 0 ready, 1 write-protected, 2 present). Insert one with `Card.Insert(NewMemoryCard(size))`. |
| Tracking generator (010) | `0x766` / `0x764` | `TG`, `trackinggen.go` | 0 = level (bits 12–14: 8 dB attenuator steps, bits 0–11: DAC, 267.6 counts/dB), 5 = control (bit 7 output on), 6 = status (non-zero shows `TG UNLVL`). Set `TG.Through` to connect it to the input. |
| Fast ADC (101) | `0x750` / `0x752` | `FastADC`, `fastadc.go` | 8-bit, 16K sample ring. Sample period = (256 − code) × 50 ns. |
| TV trigger (102) | `0x756` *low* / `0x754` | `TV`, `tvtrigger.go` | Bit 0 = control (standard, field, sync polarity), bit 2 = line and mode: `0x1000`, `0x5000`, `0x7000` re-arm it for each sweep and `0xA000` turns it off. Give it a signal with `TV.Signal`; without one an armed sweep never starts. |
| Quasi-peak (103) | `0x762` *low* / `0x760` | `QP`, `quasipeak.go` | Bit 0 = control (`0x0D` in the low byte puts it in circuit), bit 2 = CISPR band and ×10 gain. |
| Time gate (105) | `0x76E` *low* / `0x76C` | `Gate`, `gatecard.go` | Bit 0 = control (bypass, level/edge, polarity), bit 1 = delay in µs, bit 2 = length in µs. Set the trigger input with `Gate.Input`. |
| Narrow bandwidth (130) | `0x740` | `NBW`, `narrowband.go` | Bits 14–15 both set, or bit 13 set = bypassed. Register 7 bits 3–6 select 10, 30, 100, 200 or 300 Hz. |

Limits:

- With the straps as they are, the firmware uses the fast converter on the CPU board (`0x75C`/`0x75E`)
  and only initialises the fast ADC card. Set `MMIO.SystemID[3] = 0x2000` before reset to use the card.
- The FM demodulator and audio registers of the TV and quasi-peak cards are latched only.
- The firmware's default tracking generator calibration limits the DAC, so levels in the upper part
  of each attenuator step come out up to about 4 dB low, and 0 dBm gives −6.7 dBm.

---

## 7. HD63484 ACRTC display (`pkg/emu/device/hd63484/`)

The display controller is the **HD63484 "ACRTC"** (U301 = `1820-6351`; U305/U306 = 2×256-Kbit
SRAM = 64 KB VRAM). The legacy name "SCI" persists in the code; the protocol at `0xFFF5FC/5FE`
IS the HD63484 command set.

### 7.1 Display geometry (from firmware init table ROM `0xA95E`) — MODELED
- VRAM 1024×512 bits (`PaintRowPixels=1024`, `PaintHeight=512`, 64 KB).
- **Displayed raster = 512×256** (MWR1=`0x40` → 512 px/line; VWW=`0x100` → 256 lines; ZFR=0,
  no zoom; single base layer). `VisibleWidth=512`, `VisibleHeight=256`.
- **Output framebuffer = 512×384** (`DisplayWidth=512`, `DisplayHeight=384`): the 256 raster
  lines are upscaled ×1.5 vertically — the analog CRT's 4:3 stretch. Off-screen VRAM (rows ≥256,
  e.g. the `0x4400` back-buffer fill at MAR `0x4000`) is not displayed.
- **Display-start / page-flip:** RenderFrame scans VRAM from `displayStartRow()` = `RAR1/MWR1`
  (the base raster-read address, decoded via the AR protocol — §7.2). The firmware sets RAR1=0
  in the boot and never page-flips, so the display-start is static at row 0 (front buffer) and the
  render is unchanged; if the firmware ever re-points RAR1 at the back-buffer the displayed buffer
  follows. There is **no `CPY` / back-buffer→front copy** in the firmware stream — the back-buffer
  content is prepared but never selected. MODELED (static here); locked by `TestDisplayStartPageFlip`.
- **Y-axis flip:** the firmware draws **Y-up** (Cartesian, bottom-left origin: REF/AT at large Y,
  CENTER/SPAN at small/negative Y). The pixel-write path flips it to raster Y-down:
  `vramY = drawYOrigin - firmwareY` (`drawYOrigin=219`), mapping firmware Y[-22,~205] into the
  visible window with both annotation blocks on-screen. So REF/AT renders at the top, CENTER/SPAN
  at the bottom — matching the real instrument.
- **X-axis origin:** the firmware lays its UI out across X ∈ [−40, +472] — the graticule box at
  X=0..400, the **left-margin labels** (`LOG`/`dB/`/`REF .0`) at NEGATIVE X, and the right labels
  out to X≈464: `vramX = firmwareX + drawXOrigin` (`drawXOrigin=42`). Without it the entire left
  margin clipped off-screen and the box sat hard against the left edge. The lit-pixel extent is
  X ∈ [−39, +469] (glyphs carry 1 px left / 2 px right cell padding), so the offset must satisfy
  39 ≤ off ≤ 42 to fit the 512-px window; 42 gives the left margin a clean ~3 px gap. (The chip's
  horizontal display origin; derived from the firmware's content span.) Symmetric with `drawYOrigin`.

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
(`0xC8` RAR1, `0xCA` MWR1, `0xCC/0xCE` SAR1) drive display-start/page-flip; all other control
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
| Spectrum **trace draw** | **MODELED** (sweep-driven boot) | `BootToOperatingWithSweep` raises IRQ6 for each reading → real sweep cycles complete, `befa` bit13 fires the firmware's own way, the trace **draws**. `cmd/gui` uses it. The plain `BootToOperating` still doesn't sweep (golden boot unchanged). Full trail: [TRACE_DISPLAY_PATH.md](TRACE_DISPLAY_PATH.md). |
| ADC-TIME / ADC-GND / ADC-2V FAIL | **MODELED** | Preset measures ground and +2 V with timed sweeps (`0x4E602`–`0x4E730`). ADC-TIME FAIL means a sweep overran its timeout (`0x17484`); GND must read `0x005`–`0x08C` and +2 V `0xBA4`–`0xFDF`. |
| LO counter | MODELED | `locounter.go`; clears LOCK OFF. |
| HP-IB / RS-232 option board | **MODELED in** / RESPONSE GAP | `MMIO.InstallHPIB()` installs Option 041 (descriptor `0x11E`=4 → bf09=4) + the option-board serial-chip handshake (`0x148`) so the boot completes; RECEIVE works (IRQ4). Query **RESPONSE** (CAL DUMP/ID? output) still emits nothing. §5.3. |
| HP-IB bus protocol | MODELLED | Addressing, data with EOI, device clear, remote/local (`hpib9914.go`). Serial and parallel poll are not modelled. |
| Front-panel key-code map | GAP | Matrix injection by raw bitmap; named keys in `device.FrontPanelKeys` but (byte,bit) positions are stubs. |
| PIT regs | STUB | Backing-store only; enough to pass boot polls. |
| Display ORG | GAP | Drawing-origin (ORG command) not applied; minor left-margin X offset. |
| Dotted grid | MODELED | Per-line WPTN stipple applied in drawLine (0x1111 dotted minor lines, frame solid). |

---

## 9. Boot & test entry points

- **`Machine.New8593A(romImage)`** wires the map above; **`CPU.Reset()`** then
  **`Machine.BootToOperating(maxCycles)`** (LoopBreaker + periodic IRQ5) is the canonical boot
  (~5.7M cycles to the operating region). **`BootToOperatingFaithful`** runs the real
  ROM-checksum + march-RAM test with no LoopBreaker.
  **`BootToOperatingWithSweep(maxCycles)`** additionally drives the two-IRQ sweep cycle so the
  firmware runs real sweeps and **draws the trace** + reaches the live operating UI (use this for an
  interactive/sweeping instrument; budget ≥150–250M cycles). Optionally `m.MMIO.InstallHPIB()` for
  the HP-IB option before booting.
- Phase gates (in `internal/emutest` + `pkg/emu/machine`): DiffCores (Musashi==Unicorn prologue),
  boot milestones, `TestMachineBootScreen` (pixel-compares the 512×384 golden),
  `TestPOSTSelfTestPasses` (asserts POST `0x0000`).
- Diagnostic tools in `cmd/`: `crtdiag` (CRT geometry), `dlpsched` (DLP/trace blocker),
  `optprobe` (option straps), `caltrace` (cal NVRAM), `dispstream` (HD63484 command stream),
  `tracedemo` (analog-trace overlay), `post`/`failcode` (POST), `gdbserver` (GDB remote stub).
