# Rev L ROM annotations — PC → meaning

> **Removed tools and tests:** some `cmd/` tools and `Test…Diag` probes named below were
> deleted on 2026-12-26. They are in git at `0c478d2`; see [cmd/README.md](../cmd/README.md#removed-tools).

This file is the **canonical map of identified Rev L PCs**. Built incrementally
from emulator probes (`cmd/displayprobe`, `cmd/caltrace`, `cmd/keystate`,
`cmd/abusprobe`, …) plus targeted disassembly via `cmd/disasm` and the full
listing at [docs/rom.asm](rom.asm).

`rom.asm` is a regenerated artefact — do not edit it directly. Add discoveries
here; if a flag would help rizin's listing too, drop a `f <name> @ <addr>` line
into [scripts/rom_analyze.rz](../scripts/rom_analyze.rz) and regenerate.

Format: `PC` is a 6-hex ROM offset, `func` is one-line semantics, `notes` adds
detail (parameters, callers, observed behaviour, gates).

---

## Exception / IRQ vector table — Rev L (longwords at ROM `0x60..0x7F`)

| Vector | Target  | Func                                                  |
|--------|---------|-------------------------------------------------------|
| Reset SP | `0x00FF948A` | Initial stack pointer |
| Reset PC | `0x00001B34` | Reset entry — `movea.l 0.w, A7; bra 0x3998` |
| IRQ1   | `0x002AB8` | Sweep stopped — sets befa bit 13, writes f200/f300/f400 |
| IRQ2   | `0x003A94` | Noop (rte only) |
| IRQ3   | `0x002B1E` | Front-panel key event — `bset #0, $bc67.w` (key-available flag) |
| IRQ4   | `0x002642` | HP-IB (TMS9914A) — dispatches to fcn.1D58 path |
| IRQ5   | `0x003ECE` | Timer tick — `addq.l #1, $bf12.w`; on `bf16` overflow sets `befb.7` |
| IRQ6   | `0x004088` | Sweep sample capture — `move.w $f200.w, D7`, vectored dispatch via `bf34` |
| IRQ7   | `0x003A9E` | NMI |

---

## Key-event dispatch chain (gate C; see [[rev-l-key-consumer-chain]])

| PC      | Func                                                              |
|---------|-------------------------------------------------------------------|
| `0x002B1E` | **IRQ3 handler** — sets bit 0 of `$bc67.w` (key-available flag), clears `$ef401b.l` (FrontPanel ack) |
| `0x002B26` | The actual `bset #0, $bc67.w` instruction |
| `0x002642` | **IRQ4 handler entry** — reads `$f160.w` into `$bf05.w`, dispatches based on bf05 bits |
| `0x0026A8` | `bsr $1d58` — gated on `bf05.2` (one of several IRQ4 entries into the dispatcher) |
| `0x00277C` | `bset #7, $befd.w` then `bsr $1d58` — the path that sets befd.7 (and thus unlocks the fcn.1B40 reach via fcn.1D58's 0x1F40); reached only when 9b20 select hits this branch of the IRQ4 dispatch table at 0x2834 |
| `0x001D58` | **fcn.1D58** — the dispatch router; ORs `$f120.w` into `$befd.w`, branches based on bit tests. Contains FOUR `bsr $1B40` sites at different conditional points. |
| `0x001B40` | **fcn.1B40** — stack-rts dispatcher. bf03!=0 ⇒ cleanup+return; bf03==0, bf0a!=0 ⇒ jump to (bf0a); bf03==0, bf0a==0 ⇒ `jmp $148` (key consumer) |
| `0x001DAE` | fcn.1B40 call #1 — gated on `bf03 != 0` |
| `0x001E60` | fcn.1B40 call #2 — **always pre-sets `bf0a = 0x3AD0` first**; dispatches to sweep main loop |
| `0x001ED0` | fcn.1B40 call #3 — gated on `befe.6 set` |
| `0x001F40` | fcn.1B40 call #4 — gated on `bf03 != 0 AND bef7.0 set` |
| `0x000148` | Dispatch table entry — `jmp $18568.l` (key consumer entry) |
| `0x018568` | **Key consumer function entry** |
| `0x018F42` | `bclr #0, $bc67.w` — the actual key-flag clear (consumer's first action) |
| `0x0192C8` | **Operating handler** the firmware keeps in `bf0a`; its body ends at `0x1934C  bra $18568` so the key consumer IS reached via this chain when fcn.1B40 dispatches with bf0a still pointing here |

---

## Cal NVRAM checksum (Rev L startup)

| PC      | Func                                                              |
|---------|-------------------------------------------------------------------|
| `0x00454A` | Startup checksum sweep — 8×-unrolled byte adds across all 65536 cal bytes, dual accumulators D2/D3 (even/odd positions). Pass: each ≡ 1 mod 256. Synthesised via `CalNVRAM.SynthesizeRevL()`. |
| `0x0044AA`–`0x0044B8` | CPU integrity test on cal NVRAM offset 0 — `move.l ($200000).l, D6; move.l D6, ($200000).l; cmp.l ($200000).l, D6` |
| `0x0049FE` | `ori.b 0x30, 0xFFF610` — forcibly sets bits 4,5 of f610 (cal-valid bits) regardless of checksum |

---

## Analog-bus accesses (`0xFFF75C` select / `0xFFF75E` data)

Observed from `cmd/abusprobe` (100M post-boot cycles). All PCs in the analog
subsystem code region 0x5E000–0x5F500.

### Writes to select port `0xFFF75C`

| PC      | Select | Count | Func                                                |
|---------|--------|-------|-----------------------------------------------------|
| `0x05E600` | `0x9A` | 247,123 | Operating-loop poll — write `select=0x9A` before reading status |
| `0x05E702` | `0x9A` | 492     | Init/cal stage — write `select=0x9A` |
| `0x05E3B0` | `0x95` | 2       | Send DAC byte 1 (high byte) — `fcn.5E384` |
| `0x05E3C0` | `0x96` | 2       | Send DAC byte 2 (mid byte) — `fcn.5E384` |
| `0x05E3D0` | `0x97` | 2       | Send DAC byte 3 (low byte) — `fcn.5E384` |
| `0x05E732` | `0x90` | 2       | One-shot init |
| `0x05E744` | `0x91` | 2       | One-shot init |
| `0x05E756` | `0x93` | 2       | One-shot init |
| `0x05E340` | `0x20` | 1       | One-shot init |
| `0x05E896` | `0x9A` | 1       | One-shot |
| `0x05E8CC` | `0x9A` | 1       | One-shot |

### Reads from data port `0xFFF75E` (paired with prior select)

| PC      | After select | Count   | Observed values                  |
|---------|--------------|---------|----------------------------------|
| `0x05E604` | `0x9A` (status) | 247,123 | 246,158 × `0x0000`  +  965 × `0x0006` |
| `0x05E706` | `0x9A` (status) | 492     | 490 × `0x0000`  +  2 × `0x0006` |
| `0x05E8A0` | `0x9A` | 1       | `0x0000` |
| `0x05E8D6` | `0x9A` | 1       | `0x0000` |
| `0x05EF96` | `0x9F` (ADC result) | n/a | Range-checked against `[-0x200, 0x1FF]` |
| `0x05EEEA` | `0x9F` | n/a | 3× back-to-back reads — ADC settling pattern |

### Helper functions in the analog-bus subsystem

| PC      | Func                                                              |
|---------|-------------------------------------------------------------------|
| `0x05E5DE` | **`wait_for_adc_match(mask, target)`** — args D0=mask, stack(+8)=target. Loop body at 0x5E5FA-0x5E62E: write select=0x9A, read data, test `(mask & low_byte) == target`. 1000-tick IRQ5 timer. Returns D0 bit 0 set on match, clear on timeout. |
| `0x05E384` | **`send_dac_word(D0)`** — writes 24-bit value as 3 bytes via selects 0x95/0x96/0x97. Stores working copy in `$9492`-`$9494`. |
| `0x05E63C` | **Cal-sweep stage A** — gated on `$94E4 == 0xD2D2`. Calls `wait_for_adc_match(0x12, 0x02)`, sends 3 setup bytes, waits again, sends `0xAF`, then loops 120 times sending `table[i]` from `$948E[]`. **NOT executed in our operating loop** (sentinel never set). |
| `0x05ECDC` | **Cal-init function entry** — only reached via `jmp $5ecdc.l` at the dispatch-table slot 0x00000C4C, AND via internal tail-recursion at 0x5F062. The C4C slot has **no external callers** in ROM — cal-init is intentionally only triggered by a specific user/SCPI command (the front-panel CAL key or `:CAL:` GPIB command), not by automatic boot. The analog-bus model in `pkg/emu/device/analogbus.go` is ready to handle this path if it ever fires (mux+ADC+DAC correlation in place) but the path is dormant in normal operation. |
| `0x05EFAE` | **Cal-sweep main loop** (body of fcn.5ECDC) — writes DAC, waits, reads select=0x9F 3× (ADC settling), range-checks against [-0x200, 0x1FF], loops 120 iterations, eventually sets `$94E4 = 0xD2D2` at 0x5F046 to arm cal-sweep stage A. |

### Comparison sites against analog-bus reads (worth modelling against)

| PC      | Test                                                              |
|---------|-------------------------------------------------------------------|
| `0x05E60E` | `cmp.b (9,A6), D6` — `D6 = mask & low_byte(read)`; compares to stack target. Called from many sites with various mask/target pairs (e.g. mask=0x12 target=0x02, mask=0x02 target=0x02). |
| `0x05E708` | `cmpi.b #6, $9493.w` — exact equality, low byte == 0x06 |
| `0x05E71E` | Same — second site checking ==0x06 |
| `0x05EF9C` | `cmpi.w #0x1FF, (-$16,A6)` — bgt → fail |
| `0x05EFA6` | `cmpi.w #-0x200, (-$16,A6)` — blt → fail |
| `0x05E822` | `cmpi.w #-0x2D2E, $94e4.w` — gate for cal-sweep stage A |
| `0x05E3F6`, `0x05E53C`, `0x05F050` | Other `cmpi.w #-0x2D2E, $94e4.w` sentinel checks |

### Sentinel writes to `$94E4` (cal-state flag)

| PC      | Value  | Func                                                  |
|---------|--------|-------------------------------------------------------|
| `0x05F046` | `0xD2D2` | Sets the cal-init sentinel; **only site** that arms it |
| `0x05E438`, `0x05E46E`, `0x05E4B2`, `0x05E4EE`, `0x05E52C`, `0x05E5AE`, `0x05E5B6`, `0x05E5CC`, `0x05E5D4`, `0x05F002` | `0x0000` | Clears the sentinel |

---

## Other key RAM addresses (Rev L)

| Address    | Func                                                          |
|------------|---------------------------------------------------------------|
| `0xFFBC67` | Key-available flag (bit 0 set by IRQ3, cleared by consumer at 0x18F42) |
| `0xFFBF03` | Event-pending flag (bit 0 = key, others = mode events). `0x81` set at PC 0x731E. Cleared at 0x1BA4. |
| `0xFFBF0A` | Pending-function pointer used by fcn.1B40 stack-rts dispatch. Default in operating loop = `0x000192C8` (the sweep handler). Cleared at 0x1BA8. |
| `0xFFBF12` | IRQ5 timer counter — incremented every IRQ5 tick |
| `0xFFBF16` | Countdown timer — incremented every IRQ5; on overflow sets `befb.7` |
| `0xFFBEFA` | IRQ6 sample-capture working byte (writes at PC 0x40C8 byte=0x24) |
| `0xFFBEFB` | IRQ5/IRQ6 status byte (bit 7 set on `bf16` overflow at PC 0x3EE8) |
| `0xFFBEFD` | Dispatcher state byte — fcn.1D58 ORs `$f120` into it then branches on bits |
| `0xFFBEFE` | Dispatcher mode byte — multiple `bclr` tests in fcn.1D58 body |
| `0xFFBF05` | HP-IB status byte — IRQ4 handler reads `$f160.w` into here, dispatches on bits |
| `0xFF9B20` | Operating-mode byte (0=idle, 3=?, 0xF=?). Source for the IRQ4 dispatch-table index at 0x2778. |
| `0xFF94E4` | Cal-init sentinel (set to `0xD2D2` once, gates cal-sweep stage A) |
| `0xFFBF30` | Sweep trace-buffer end pointer (set to `0x2FD82A` when sweep is armed) |
| `0xFFBF34` | IRQ6 sample-capture vector (`0x40B8` during sweep, `0x40C2` idle) |
| `0xFFBC26` | SCI MOVE X cursor (auto-advances +8 per glyph) |
| `0xFFBC28` | SCI MOVE Y cursor |

---

## TMS9914A IEEE-488 / HP-IB controller (MMIO `0xFFF600`–`0xFFF60F`)

Texas Instruments TMS9914A talker/listener/controller. The firmware
initialises it during boot at PC 0x32A6+:

    move.b #$FF, $f606.w   ; ADR   = 0xFF (address register)
    move.b #$FF, $f604.w   ; AUXCR = 0xFF (auxiliary command)
    move.b #$FA, $f608.w   ; SPMR  = 0xFA (serial-poll mode response)

Then leaves it alone unless HP-IB activity occurs (the operating loop
doesn't touch it). Modelled in [pkg/emu/device/tms9914a.go](../pkg/emu/device/tms9914a.go).

### Register layout (32-byte window, 2-byte stride)

Same address selects DIFFERENT register for read vs write:

| Offset | Read     | Write    | Purpose |
|--------|----------|----------|---------|
| `0x0`  | IS0      | IMR0     | Interrupt Status 0 / Mask 0 |
| `0x2`  | IS1      | IMR1     | Interrupt Status 1 / Mask 1 |
| `0x4`  | ADSR     | AUXCR    | Address Status / Auxiliary Command |
| `0x6`  | BSR      | ADR      | Bus Status / Address |
| `0x8`  | —        | SPMR     | Serial Poll Mode Response |
| `0xA`  | CPTR     | PPR      | Command Pass-Through / Parallel Poll |
| `0xC`  | —        | —        | (unused) |
| `0xE`  | DIR      | CDOR     | Data In / Data Out |

### Interrupt behavior

The chip drives an IRQ line into the M68K's autovector IRQ4 whenever
`(IS0 & IMR0) != 0 OR (IS1 & IMR1) != 0`. Both IS0 and IS1 must be
explicitly set externally (via `TMS9914A.SetIS0` / `SetIS1`) — the
minimal model doesn't simulate the chip's own state-transition logic
that would normally set these bits in response to bus activity.

### IS0 bits (read-side)

| Bit | Name | Meaning |
|-----|------|---------|
| 7   | INT1 | An interrupt is pending in IS1 (cascade indicator) |
| 6   | SRQ  | Service Request — another device on the bus requested attention |
| 5   | MAC  | My Address Change |
| 4   | RLC  | Remote/Local Change |
| 3   | SPAS | Serial Poll Active State |
| 2   | END  | END message received |
| 1   | BO   | Byte Out — controller can send next data byte |
| 0   | BI   | Byte In — received byte ready in DIR |

### IS1 bits (read-side)

| Bit | Name | Meaning |
|-----|------|---------|
| 7   | GET  | Group Execute Trigger received |
| 6   | ERR  | Handshake error |
| 5   | UNC  | Unrecognised command |
| 4   | APT  | Address Pass-Through |
| 3   | DCAS | Device Clear Active State |
| 2   | MA   | My Address received |
| 1   | IFC  | Interface Clear |

### Auxiliary commands (AUXCR writes)

The minimal model handles only one of the chip's ~24 auxiliary
commands:

| Command (bits 0..4) | Name  | Effect with SET bit (7) |
|---------------------|-------|------------------------|
| `0x00`              | swrst | Software Reset — clears IS0 and IS1 |

Other commands (tcs, tca, gts, rtl, etc.) are stored in the AUXCR
register but have no modelled side effect.

### Tests

- `pkg/emu/device/tms9914a_test.go`: 5 unit tests covering read/write
  asymmetry, odd-offset access, swrst, IRQ assertion via IS0 mask,
  IRQ assertion via IS1 mask.
- `pkg/emu/machine/hpib_test.go`: chip-attached integration tests:
  - `TestHPIBChipPresent` — chip survives boot init; firmware leaves
    IMR0/IMR1 at 0/0 so no interrupt is asserted at idle.
  - `TestHPIBReadWriteRoutedThroughChip` — MMIO bus correctly routes
    reads/writes to the chip's read/write registers.
  - `TestHPIBNaturalDispatchReachesFcn1D58` — with key FIFO pushed
    and IS0.BI set + IRQ4 injected, the natural dispatch chain reaches
    `fcn.1D58` (LAYER 1 of the path-A obstruction fix; LAYER 2 still
    in place per the operating-tick early-exit branches).

### HP-IB command receive + dispatch chain

The HP 8593A's HP-IB command flow (Rev L, decoded empirically):

1. **External**: bytes arrive via either the TMS9914A chip (real bus) or
   the front-panel μC's HP-IB-bridge port at MMIO `0xFFF160`/`0xFFF140`.
   Our model: `Machine.SendHPIB(bytes, maxCycles)` pushes bytes via the
   chip's `Push(bytes)` API, which makes the f140 read return queued
   bytes one at a time and f160 read return status `0x03` (bits 0+1
   set) while bytes are pending.

2. **IRQ4 handler** at PC `0x002642`:
   - Tests `b05f.0` — must be set to take the f160 path (`SendHPIB`
     pre-arms this).
   - `move.b $f160.w, $bf05.w` — read HP-IB status into bf05.
   - `btst #0, $bf05.w` AND `btst #1, $bf05.w` — verify "data ready".
   - `move.b #$c, $f130.w` — strobe the front-panel μC.
   - `move.b $f140.w, D0` — read the data byte.
   - `lea $bc12.w, A0; jsr $42f8.w` — push the byte into the parser
     FIFO at `0xFFBC12` (data buffer at `0xFFBDB0`).

3. **Parser FIFO** at `0xFFBC12`:
   - size = 0x52 (82 bytes) at offset `0xE` = `$bc20`
   - data buffer pointer at offset `0x10` = `$bc22` = `0xFFBDB0`
   - read index at offset `0x14` = `$bc26`
   - write index at offset `0x16` = `$bc28`

4. **Parser invocation** at operating-tick PC `0x18F3E`:
   `jsr $69a.w` → slot `0x69A` → `fcn.58C2E` — the HP-IB command parser.

5. **Parser** `fcn.58C2E`:
   - Checks the FIFO via `lea $bc12.w, A0; jsr $4340.w` (count).
   - Pops bytes via `lea $bc12.w, A0; jsr $427c.w` at PC `0x58C6A`.
   - Calls a per-byte state machine `bsr $57278` to recognise
     mnemonics + collect arguments + dispatch handlers.

### `Machine.SendHPIB` API (LAYER 1 fully wired)

```go
// SendHPIB queues `bytes` for the firmware to receive over HP-IB,
// then drives the natural receive path until the chip's input
// buffer is drained. After the call, `bytes` are in the parser FIFO
// at $bc12; call DriveOperatingTick to make the operating tick's
// slot 0x69A consume them via fcn.58C2E.
func (m *Machine) SendHPIB(bytes []byte, maxCycles int) int
```

Empirically verified end-to-end (`TestSendHPIBPlusDriveOperatingTickDrainsParserFIFO`):

  - `SendHPIB("ABCDE", 5M)` returns `pending=0` (chip drained).
  - bc12 FIFO write index `$bc28` advances `0x0000 → 0x0005`.
  - Bytes at `0xFFBDB0..0xFFBDB4` = `'A','B','C','D','E'`.
  - `DriveOperatingTick(20M)` runs the parser via slot 0x69A.
  - bc12 FIFO read index `$bc26` advances `0x0000 → 0x0005` —
    **all 5 bytes consumed by fcn.58C2E**.

The parser ran end-to-end. Per-command HANDLER PCs (e.g. for CF
center-frequency, SP span) and their RAM-side effects are not yet
mapped — that's future work to verify a specific command's
observable side effect (e.g. center-frequency value written to a
RAM cell).

### Per-command execution status (empirical from `cmd/hpibtrace`)

After confirming the receive + parser chain works end-to-end
(`TestSendHPIBPlusDriveOperatingTickDrainsParserFIFO`), the next
question is whether a specific command produces an observable side
effect (e.g. `CF1GZ;` updates the center-frequency RAM cell).

`cmd/hpibtrace "CF1GZ;"` runs a baseline `DriveOperatingTick` without
a command, then a second run with `SendHPIB("CF1GZ;")` + the same
tick, and diffs the resulting RAM state — filtering out ambient
tick noise (~1135 baseline byte changes).

**Result for `CF1GZ;`** (commit `51d8ac3`+):

  11 command-specific byte changes:

    [0xFF93A5]               0x56 → 0x57   (some counter +1)
    [0xFFB05F]               0x00 → 0x01   (b05f bit 0 — our SendHPIB pre-arm)
    [0xFFBC27]               0x00 → 0x06   (bc26 read idx = 6, parser consumed 6 bytes)
    [0xFFBC29]               0x00 → 0x06   (bc28 write idx = 6, all 6 bytes pushed)
    [0xFFBDB0..0xFFBDB5]     'C' 'F' '1' 'G' 'Z' ';'  (the bytes themselves in buffer)
    [0xFFBF05]               0x00 → 0x03   (bf05 from f160 read)

**Interpretation**: the parser consumed the bytes but **the
center-frequency RAM cell did NOT update**. The handler either
didn't run, or it writes to RAM areas we haven't identified yet
(CalRAM at `0x2FC000`, or other state regions), or the firmware
needs additional state for command execution (REMOTE mode flag,
EOI handling, command-pending queue, etc.).

The mystery write at `0xFF93A5` is intriguing — it's not directly
referenced from any ROM PC (search returned 0 hits for both
`93A4` and `93A5`), so it must be accessed via an indirect
pointer (struct + offset, etc.).

**Update (commit pending)**: empirically follow-up on threads 1+2
established a critical finding — **fcn.58C2E is NOT the ASCII
mnemonic parser**. It is a binary-opcode interpreter.

Evidence collected with `cmd/hpibtrace`:

| Input          | bytes consumed | RAM changes | Notes |
|----------------|---------------|-------------|-------|
| `IP;` (3 ASCII) | 3 | 8 (bookkeeping only) | `bc26=3` |
| `IP\n` (3 ASCII)| 3 | 8 (bookkeeping only) | `bc26=3` |
| `IP` (2 ASCII)  | 2 | 44 (parser-state pattern A) | `bc26=2` |
| `CF` (2 ASCII)  | 2 | 44 — **identical bytes** to IP | shared cells |
| `XQ` (garbage)  | 2 | 44 — **identical bytes** to IP/CF | shared cells |
| `X` (1 byte)    | 1 | 5 (bookkeeping only) | no pattern A |
| `}` (0x7D, 1B)  | 1 | 5 (bookkeeping only) | binary opcode alone |
| `0xF0 0x7D`     | 2 | 44 — same shared cells | F0=bit5 prefix |
| `0xE0 0x7D`     | 2 | 44 — same shared cells | E0=bit3 prefix |

**Conclusion**: the 44-cell "pattern A" at `0xFF901A`, `0xFF9242`,
and the dense block at `0xFF92F2..0xFF93AD` fires on ANY 2-byte
input regardless of value. It is **parser state-init bookkeeping**,
not command execution. None of the inputs tested actually
dispatched a per-command handler with observable side effects.

**Walking fcn.57278 (the per-byte interpreter)** explains why:

- It is a state machine on bits in `$bc64.w`/`$bc65.w`.
- Tested literal bytes (the only ones that produce a non-`0xFFFF`
  return code): `0xE0`, `0xF0`, `0x7D`, `0x7A`, `0x4A`, `0x77`,
  `0x76`, `0x68`, `0x66`, `0x78`, `0x79`, `0x5A`, `0x59`, `0x58`,
  `0x12`, `0x14`, `0x11`, `0x7C`.
- ASCII letters `I`, `P`, `C`, `F`, `S`, `1`, `G`, `Z`, `;` do
  NOT match any branch — fall through to `0x5793a` exit with the
  default `d0=0xFFFF` → caller (`fcn.58C2E` at PC `0x58C94`)
  skips to next byte via `beq.w 0x58D6C`.
- The bytes that DO match set state bits (`bset 5,bc65` etc.) or
  call `fcn.56a6a` / dispatch via `fcn.56d1a` / `fcn.567e0`. They
  are **tokenized binary opcodes**, possibly with a prefix
  (`0xF0` → bit 5 mode, `0xE0` → bit 3 mode).

This matches the architecture of the HP 859X "DLP" (Downloadable
Programs) system: human-readable ASCII like `CF300MZ` gets
**compiled** to byte tokens by a separate tokenizer, then stored
and later replayed via fcn.58C2E. The receive path we have
plumbed feeds the **tokenized** interpreter — sending ASCII
through it is effectively a no-op.

**Update (next commit) — ASCII parser chain LOCATED, via PC-trace probe
`cmd/hpibstep`**. The earlier "fcn.58C2E is binary-only" framing was
incomplete. There IS an ASCII byte-handling branch inside the same
`fcn.58C2E` / `fcn.57278` pair — it just routes the byte through a
translation table BEFORE buffering it. Concretely (for input ASCII 'I'
= 0x49, verified with 200 000-step PC trace):

| Step | PC      | Function | Notes |
|------|---------|----------|-------|
| 1 | 0x58C2E | fcn.58c2e entry | tick parser-slot called from operating loop |
| 2 | 0x58C68 | fcn.58c2e loop top | pops byte from bc12 FIFO |
| 3 | 0x58C88 | bsr fcn.57278 | per-byte classifier |
| 4 | 0x57278 | fcn.57278 entry | state machine on bc64/bc65 mode bits |
| 5 | 0x576EC | bsr fcn.5714c | byte falls into the 0x0E..0x7D printable range |
| 6 | 0x5714C | fcn.5714c entry | **input-code → ASCII translator** |
| 7 | 0x5717A | indexed table lookup | `lea.l ROM_0x55C28(pc), a4; -3(a6) = (a4)[d1]` |
| 8 | 0x57180 | optional case-fold | gated by bc65.2 (currently SET) |
| 9 | 0x57274 | return d0 = translated byte | |
| 10 | 0x57940 | fcn.57278 returns d0 | (= translated byte for ASCII path) |
| 11 | 0x58C8C | store d0 → -6(a6) | |
| 12 | 0x58D4A | bit-13 of bc64 clear → normal dispatch | |
| 13 | 0x58D50 | mask 0xFF00 → high byte 0 (ASCII case) | |
| 14 | 0x58D60 | ASCII branch | |
| 15 | 0x58D68 | bsr fcn.567e0 | ASCII per-byte handler |
| 16 | 0x567E0 | fcn.567e0 entry | checks bc36 vs 0xF3 (buffer-full), branches on bc38 |
| 17 | 0x564BE | fcn.564be (bc38==0 path) | tests `0x9afb.7` |
| 18 | 0x56414 | fcn.56414 (9afb.7 SET) | **writes translated byte to ASCII buffer** |

After SendHPIB('I') + one parser-tick, RAM observed at:

```
0xFFBC32 = 0x0001  (ASCII buffer read idx — advanced)
0xFFBC34 = 0x0001  (long ptr seed — advanced)
0xFFBC36 = 0x0001  (ASCII buffer write idx — advanced)
0xFFBE02 = 0x2E    ('.' — the translated ASCII byte!)
0xFFBDB0 = 0x49    ('I' — the original byte in the FIFO buffer)
```

So the pipeline IS wired and the firmware DOES execute byte-by-byte
buffering. The blocker is the **translation table at ROM 0x55C28**:

| input byte | (input-0x0E)\*2 | table value | meaning |
|-----------|----------------|-------------|---------|
| 0x41 'A'  | 0x66           | 0x2C ','    | NOT identity |
| 0x49 'I'  | 0x76           | 0x2E '.'    | NOT identity |
| 0x43 'C'  | 0x6A           | 0x69 'i'    | NOT identity |

So the firmware is NOT directly accepting host-sent ASCII. The table maps
**internal-code bytes** to ASCII. The host (or a tokenizer layer between
the front-panel μC and the CPU) must convert real ASCII → internal-code
before bytes arrive at bc12, OR a mode bit bypasses the table for
plain-ASCII operation.

**Resolved**: the table is the **IBM PS/2 Keyboard Scan Code Set 2 →
ASCII translation**. The match against the PS/2 Set 2 standard is exact:

| Scancode | Output  | PS/2 Set 2 |
|----------|---------|-----------|
| 0x15 | q/Q     | Q ✓ |
| 0x1D | w/W     | W ✓ |
| 0x24 | e/E     | E ✓ |
| 0x2D | r/R     | R ✓ |
| 0x2C | t/T     | T ✓ |
| 0x35 | y/Y     | Y ✓ |
| 0x3C | u/U     | U ✓ |
| 0x43 | i/I     | I ✓ |
| 0x44 | o/O     | O ✓ |
| 0x4D | p/P     | P ✓ |
| 0x1C | a/A     | A ✓ |
| 0x1B | s/S     | S ✓ |
| 0x23 | d/D     | D ✓ |
| 0x2B | f/F     | F ✓ |
| 0x66 | BS (0x08) | Backspace ✓ |
| 0x5A | CR (0x0D) | Enter ✓ |
| 0x29 | SP (0x20) | Space ✓ |
| 0x16 | 1/!     | Number row ✓ |
| 0x1E | 2/@     | Number row ✓ |

So `fcn.5714c` is the **PS/2 keyboard driver**, and the bytes flowing
through `fcn.58c2e ← bc12 FIFO ← f140/f160` are PS/2 scancodes from
the front-panel μC — **not** raw HP-IB ASCII data.

The architectural consequence: `Machine.SendHPIB` is misnamed and
mis-routed. It injects bytes into the **keyboard input path**, which
treats them as PS/2 scancodes. Sending ASCII 'I' (0x49) produces ASCII
'.' in the buffer because PS/2 scancode 0x49 decodes to '.'.

**To actually send HP-IB ASCII**, two architectural fixes are needed:

1. **The TMS9914A chip needs its own receive route** independent of
   the μC bridge. Real HP-IB bytes arrive at the chip at MMIO
   `0xFFF600+`; the firmware reads them via the chip's DIR register
   (window offset 0xE). Either the IRQ4 handler at 0x2642 has a chip-
   direct branch we haven't located yet, OR HP-IB uses a different
   IRQ vector / polled-read path entirely. Need to find:
   - any read of `0xFFF60E` (DIR) or `0xFFF608` (BSR) in rom.asm;
   - any code that writes to TMS9914A AUXCR (offset 0x4) with the
     "listen-active" auxiliary command (0x12 — `take control` / TCA).
2. **Either**: model the front-panel μC's HP-IB → PS/2 encoding (i.e.
   the μC receives ASCII over HP-IB and emits scancodes to the CPU,
   so to send 'I' we'd push scancode 0x43 not byte 0x49); **or**:
   find the bypass mode that disables the table.

**Open mode-bit candidates** (still plausible bypasses, but each needs
to be empirically tested against the per-byte behavior):

- `bc65.5` set → fcn.57278 takes the `0x57290` path (sub-mode A);
- `bc65.4` set → similar sub-mode B at `0x57344`;
- `bc65.3` set → sub-mode at `0x5736a`;
- `bc64.13` set → fcn.58c2e bit-13 path at `0x58C9E → 0x58CA2` (the
  "PRINT/PLOT mode" — calls fcn.586ae instead of fcn.567e0).

**FINAL Enter-key behavior (traced through nested jump tables)**:

The full chain `0x5A → fcn.57278 → 0x9800 → fcn.56d1a → fcn.6862 →
0x56F2E → (bc64>>14 dispatch) → 0x56FB2 → fcn.56e12 → fcn.56cd2`
ends at **fcn.56cd2**, which does NOT execute the command — it
**copies the buffer into a 40-slot history ring at `$a634`** (10-byte
slots at `(a634)*5+3 - 0x59E4` from a0). So Enter is the "save to
recall history" key, not the run-command key.

This explains why our `IP;<CR>` test never fired Initial Preset
despite the dispatch chain running: Enter on the external-keyboard
interface stores the line for later recall, but the actual HP-IB
COMMAND EXECUTION is triggered by a different signal — most likely
EOI assertion or LF (`\n` = scancode 0x5A in our table maps to CR /
0x0D, not LF) on the real HP-IB bus, which we don't model.

**Original Enter discovery** (now superseded by the trace above):

| Input scancode sequence  | bc36 after | fcn.567e0 calls | fcn.56d1a calls |
|---------------------------|------------|-----------------|-----------------|
| `43 4D 4C` (IP;)         | 3 (buffered) | 3              | 0               |
| `43 4D 4C 5A` (IP;<CR>)  | 0 (reset!) | 3              | **1**           |

So `0x5A` (Enter) takes a *different* path through `fcn.57278`. At
PC `0x57564` the parser tests for byte `0x5A` and on match sets
`-6(a6) = 0x9800` (high byte 0x98). When fcn.58c2e reads this back,
the high-byte-non-zero test at PC `0x58D54` falls through to the
**binary dispatcher** path (`fcn.56d1a`), NOT the ASCII per-byte
handler (`fcn.567e0`).

`fcn.56d1a` extracts dispatch index from d0: `(d0 >> 8) & 0x3F - 0x10`.
For 0x9800 → 0x98 → 0x18 → 0x08. So Enter dispatches to handler #8
in the binary-code jump table at PC `0x57144`.

Empirical chain reached after Enter (cmd/hpibstep PC discovery, in
order of first sighting): `fcn.4DF34` (step 4176), `fcn.227BA`
(step 4179), `fcn.22668` (step 4181), `fcn.5E84A` (4236),
`fcn.5E6E8` (4241), `0x47FC` (4246), `0x4824` (4265). The
`fcn.227BA` → `fcn.22668` pair is reached via dispatch-table slot
`0x9A6` (`jmp fcn.227BA`).

**Located fcn.520 = the Initial Preset handler.** Its body at PC
`0x4DF72` clears at least the following cells:
`0xAD6C, 0xAD6A, 0xAD74, 0xAD72, 0xAD6E, 0xAD70, 0xA9AC, 0xB0EC,
0xB058, 0xAD64, 0xB20E, 0xBA5E, 0xA5D4, 0xBF01, 0xBAF8` — a massive
state reset consistent with Initial Preset semantics. `fcn.520` is
dispatch-table slot `0x520` (`jmp 0x4DF72`). Its only callers are
two thin wrappers, both passing a flag in d0:

- `fcn.17546` — called from `reset_pc @ 0x184B6` (boot) and from
  `fcn.1B7BE` at `+0xE5A` (PC `0x1C618`);
- `fcn.17564` — called from `fcn.1B7BE` at `+0x1230` (PC `0x1C9EE`).

So Initial Preset fires from boot OR from inside `fcn.1B7BE`.

`fcn.1B7BE` is a huge ~3 KB inline switch dispatcher spanning roughly
`0x1B1xx..0x1C9EE`, with each case starting on a different PC chosen
by a computed entry. It has no direct callers — control reaches it
by fall-through from `0x1B23A`-style branches and via internal
`bra.w 0x1b956 (fcn.1B7BE+0x198)` jumps. The IP-call at `0x1C618`
is one of many cases.

Our Enter-trigger trace ends at `fcn.4DF34` (the scheduler-gate),
which calls `fcn.9A6` (= `fcn.227BA`, a compound condition check
`fcn.22668().bit0 ? fcn.2273C().bit2 : 0`). For our buffered
"IP;<CR>" input that returned false, so `fcn.4DF34` didn't fire
`fcn.610` (the per-handler dispatcher that would jump via the table
at RAM `0x9566`).

So the remaining gap is the **command-name → fcn.1B7BE entry-point
mapping**. The firmware must:

1. Read "IP" from the buffer at `0xFFBE02`;
2. Look up the mnemonic against the `0x07E780` command-name table
   (which has entries like `30 02 'ID\0' 83 01 B2`);
3. Resolve the table entry's handler bytes (e.g. `83 01 B2`) into
   either a dispatch-table slot index or an entry offset into
   `fcn.1B7BE`;
4. Set state/d0 such that fall-through into `fcn.1B7BE` lands at the
   correct case (PC `0x1C618` for IP).

The byte values in the command-table entries are the key. For
`'ID\0 83 01 B2'`: `0x83` might be a flags byte (high bit = "use slot
dispatch"?) and `0x01B2` might be the offset into `fcn.1B7BE` from
its entry (PC `0x1B7BE + 0x01B2 = 0x1B970`). Or it could be a
dispatch-table slot index. The decoding remains to be found.

After Enter, the buffer state changes:

```
before  bc34 = 0x000003   bc36 = 3   bc2e = 0  (buffered)
after   bc34 = 0x030000   bc36 = 0   bc2e = 3  (dispatched: cursor reset,
                                                count advanced by length)
```

So Enter DOES execute the buffered command. **The IP handler still
isn't observably running its side effects** — Initial Preset would
clobber many RAM cells — so there's a final layer to find:

- Either the actual handler lookup against the `0x07E780` table happens
  inside one of these new functions and we need more steps;
- Or the firmware needs additional state (e.g., REMOTE mode flag,
  HP-IB controller-addressed-us state) before commands take effect.

`cmd/hpibstep` with a longer step budget would clarify which.

**The 0x07E780 command-name table** found earlier is still a real
artifact — it's reachable from the byte-buffer side (after a complete
command is collected at 0xFFBE02+, a separate parser must walk that
buffer and look up command names in the table). That follow-up needs
to find the buffer-consumer (likely a function that reads from bc34
and scans the 0x07E780 table on `<CR>` or `;`).

---

**Original "Open follow-up threads" (mostly superseded by the above):**

- A command-name lookup table starts at ROM `0x07E780`–`0x07F400`
  with entries like `30 02 'ID\0' 83 01 B2`, `30 08 'REV \0'
  98 03 37`, `30 03 'PRINT \0' 80 03 0B`, `30 05 'PREAMPG \0' …`,
  etc. — record format roughly `<tag><subtype><name><sep><handler>`.
  CF/SP/IP are **not** in this table (would be obvious as table
  entries; the regex sweep finds them only in user-help / DLP
  source strings). They may be in a separate fast-path or a
  second table.
- The tokeniser/ASCII-parser entry hasn't yet been located in
  rom.asm. Search candidates: any function with a string-compare
  inner loop reading from a buffer at `$bb58` or `$bdb0`, or
  cross-references from the IRQ4 handler that aren't `fcn.58C2E`.

**Open threads to resume per-command execution:**

1. Locate the ASCII command parser entry (likely separate from
   fcn.58C2E). The dispatch-table sweep at ROM `0x07E780+` is one
   handle; cross-referencing `$bb58.w` reads is another.
2. Decode the table-entry format at `0x07E780` (tag byte, subtype
   byte, handler-data layout) and map handlers to their RAM-cell
   effects.
3. Try sending the binary-token form of `IP` (Initial Preset) once
   the byte sequence is known — this should produce a wide RAM
   wipe (good signal for a "command executed" baseline).
4. Trace `0xFF93A5` access via single-step instrumentation (the
   counter has no direct ROM xref — must be accessed via a struct
   pointer; finding the pointer reveals the per-command state
   struct).

### Architectural status (post-TMS9914A)

The TMS9914A model **unblocks LAYER 1** of the natural-dispatch
obstruction documented earlier: the chip is now present, the firmware
can read non-default status, and external code can trigger IRQ4 in
ways the firmware recognises.

**LAYER 2 remains**: even after the natural dispatcher reaches the
operating tick, the tick's body has state-flag gates (b1e0, b1e4,
b07a, b07c, b0ce) that route execution AWAY from the bclrs under
steady-state RAM. `Machine.DriveOperatingTick` remains the canonical
primitive for forcing the operating tick to execute its deep path.

#### LAYER 2 empirical measurements (`cmd/layer2`)

Probe: wrap RAM with a write-tracer, boot, then run 100 chunks
(5M cycles) of operating loop with IRQ5/IRQ6/IRQ4 injection. Report
which firmware PCs touch each LAYER 2 gating address and how often.

**Naturally inert during operating loop (zero writes in 5M cycles):**

| Address | Symbol | Post-boot value | Implication |
|---------|--------|----------------|-------------|
| `0xFFB010` | sweep status snap | `0x0000` | Only written by `move.w $f300, $b010` inside the operating tick body, which doesn't run. |
| `0xFFB072` | upstream gate | `0xC0A0` | Bits 2+5 (`0x24` mask for slot 0x5C8) stay at init. |
| `0xFFB0AB` | fcn.A250 enable | `0x0000` | Never set → fcn.A250 always early-exits → `b0ce.11` never gets set naturally. |
| `0xFFB0CE` | state (bit 11 deep) | `0x8000` | Bit 11 stays clear because fcn.A250 never runs. |
| `0xFFB1F9` | service-request bits | `0x5600` | Bit 3 stays clear (needed by slot 0x5C8 fcn.40720). |

**Written during operating loop (the firmware IS doing work):**

| Address | Touch sites | Notes |
|---------|------------|-------|
| `0xFFB1E0` | PC `0x09A4E` (val 0x18), PC `0x1D318` (val 0x1820) | Bit 9 (0x0200) NEVER set; firmware writes 0x1820 = bits 5+11+12. |
| `0xFFB1F8` | PC `0x0BFA6`, `0x1D2E8`, `0x1E992`, `0x179F8` | Values 0x56 and 0x1D6 — bits 11+12 set on some paths (0x1D6 has bit 8+7+6+4+2+1+0). |
| `0xFFBEFA` | PC `0x40C8` (IRQ6 handler) ×25, PC `0x9AAE`, PC `0x17346` | IRQ6 keeps writing 0x24 (bit 2+5). Bit 13 (sweep-done) gets set by IRQ6 path 0x4088 then cleared by the sweep-done processor. |
| `0xFFBEFD` | PC `0x1D60`, `0x1D74`, `0x1F16` ×12 each | All in fcn.1D58 body — dispatcher IS running 12× per 100 chunks. |

#### Empirical conclusion

The dispatcher (`fcn.1D58`) runs naturally — it's invoked 12 times per
100 chunks via IRQ4. But the operating tick body (where `b0ab`, `b072`
bits 2+5, `b0ce.11`, `b1f9.3` would be set) never executes. So those
gating bits stay at their boot values forever.

The cascade is concrete: each gate bit's production depends on the
operating tick running its work loops, which requires earlier gates to
be set, which requires the tick to run... a chicken-and-egg
dependency that only resolves if some external stimulus (a key press
modelled end-to-end, an HP-IB command processed naturally, a sweep
completing through the firmware's expected mode handlers) causes one
of the gating bits to flip via a path the firmware DOES execute.

**This is the empirical evidence that LAYER 2 is multi-week**:
modelling enough of the firmware's state machine that ANY one path
produces a gating-bit set without the workaround. The TMS9914A model
landed in `ad73a99` is the first step — the next steps are modelling
the front-panel μC's command/response semantics and the sweep cycle's
state-transition expectations.

#### LAYER 2 investigation summary

Each state-flag gate has its own production site, and the chain is
deep. Findings from `cmd/tickflags` LAYER 2 experiment:

| Gate bit         | Production site PC | Gated on            |
|------------------|-------------------|---------------------|
| `$b0ce.11`       | `0x0A2F2` (bset)  | Inside `fcn.A250`. `fcn.A250` runs only when `$b0ab != 0`. `$b0ab = 0x12` is written at PC `0x1B310` IF dispatch slot `0x5C8` returns D0 bit 0 set. |
| `$b1f8.11`       | `0x3C960` (bset)  | Inside some display/state function. Reached only when D0 > 0 from PC `0x3C952`'s prior computation. |
| `$b1f8.12`       | `0x12290`, `0x12E0E`, `0x15154`, `0x165E8`, `0x31FE4`, `0x34B5A`, `0x34E68`, `0x34EDA`, `0x352C4`, `0x357DA` — 10 sites | Multiple display / sweep / mode-change functions. |
| `$b1e0.9`        | (no direct bset/bclr found — set via word writes to `$b1e0`) | Likely set when a key is queued for processing. |
| `$9afb.2`        | `0x56CC8` (bset), `0x568FC` (bclr) | In some operating-mode handler. |
| `$befa.10` clear | IRQ5 handler-related | Periodically set; needs to be clear when the operating tick checks it. |

The production sites depend on *each other* — many are reached only
when the operating tick has already done some prior work. So
"naturally setting LAYER 2 bits" reduces to "letting the operating
tick run far enough that it sets its own bits via its work loop" —
which is what the natural dispatch is trying to do.

**Workaround that works** (committed in `cmd/tickflags`): force PC to
`0x18ADC` (deep block) WITH the LAYER 2 probe `$b0ab := 0x12` plus
the original DriveOperatingTick pre-arms. The key bclr at `0x18F42`
fires + the sweep-done bclr at `0x17346` fires. Verified end-to-end
in `TestDriveOperatingTickClearsKeyAndSweepFlags`.

**Path to a clean LAYER 2 fix** (multi-week scope; not done):

1. Drive a tick from natural IRQ4 (TMS9914A + key FIFO non-empty —
   already works post-`ad73a99`).
2. Let the operating tick body's first iteration set the gating bits
   via its work loops.
3. The SECOND tick (and subsequent ones) would then take the deep
   path naturally because the gates are now set.
4. The complication: each iteration's state is rolled back partially
   by other handlers (IRQ5 timers, sweep handlers, etc) so subsequent
   iterations may need DIFFERENT state arming.

This is a deep model-of-the-firmware-state-machine task. The TMS9914A
model is the prerequisite that's now in place; the full LAYER 2 fix
is a separate multi-week investigation.

---

## A16 analog-bus select map (decoded via `cmd/abusprobe`, 100M-cycle survey)

Each select value written to `0xFFF75C` addresses a different sub-function
on the A16 analog-control hybrid. The data port `0xFFF75E` is the
bidirectional bus; reads return the addressed quantity and writes set it.

| Select | Direction | Function (decoded) | Evidence |
|--------|-----------|--------------------|----------|
| `0x20` | W (one-shot init) | Unknown — likely a reset / mux-init pulse | written once at PC 0x5E340 during boot AND once again at OP-loop init |
| `0x90` | W | Control register A — observed value `0x0000` | written 2× at PC 0x5E73E, sel preceded by 0x5E732 |
| `0x91` | W | Control register B — observed value `0x0012` | written 2× at PC 0x5E750 |
| `0x93` | W | Control register C — observed value `0x000F` | written 2× at PC 0x5E762 |
| `0x95` | W | DAC byte 1 (high byte of 24-bit DAC word) — observed `0x0000` | written 2× at PC 0x5E3BA inside `fcn.5E384` (send_dac_word) |
| `0x96` | W | DAC byte 2 (mid byte) — observed `0x0000` | written 2× at PC 0x5E3CA inside `fcn.5E384` |
| `0x97` | W | DAC byte 3 (low byte) — observed `0xFF93` boot, `0xFF8D` OP | written 2× at PC 0x5E3DA inside `fcn.5E384` |
| `0x9A` | R | **ADC-ready status register** — bit-mapped flags | read 247,615× at PC 0x5E604 (main poll). Tested against masks `0x12 & x == 0x02` (operating loop) and `x == 0x06` (init stage at PC 0x5E708). Returning `0x06` periodically satisfies both. |
| `0x9F` | R | **ADC result register** (12-bit signed, range `[-0x200, +0x1FF]`) | NOT read in our operating loop (cal-sweep code never runs). Used at PC 0x5EF96 (range-check) and PC 0x5EEEA (3× settling read pattern) inside cal-init `fcn.5EFAE`. |
| `0x9D` | R/W? | Unknown — listed in CLAUDE.md observed selects but not seen in 100M survey | n/a |

Cross-reference to CLIP 5963-2591 chip identification: U47 = 12-bit ADC,
U64 + U201 = 8-channel mux, DAC writes program YIG/LO tune. Select 0x9F's
range `[-0x200, +0x1FF]` matches a 12-bit signed ADC (4096 codes, ±2048
≈ ±0x800, but firmware sanity-checks a tighter ±0x200 = ±512 range).

The mux channel-select probably lives in one of selects 0x90/0x91/0x93 (the
"control register" writes). Specifically:
- `select=0x91, data=0x0012` — bit pattern `0001 0010` could be channel
  number (bits 0–2 = channel ID 2) + enable bit (bit 4)
- `select=0x93, data=0x000F` — bit pattern `0000 1111` could be ADC mode
  bits (all four conversion-control bits set: differential, bipolar, etc.)
- `select=0x90, data=0x0000` — control reset / clear

The 24-bit DAC word is composed of three byte writes:
- `select=0x95` → bits [23:16]
- `select=0x96` → bits [15:8]
- `select=0x97` → bits [7:0]

with the firmware setting initial value `(0,0,0x93)` at boot (= signed `0x000093` ≈ +147) and `(0,0,0x8D)` mid-run (= +141). These are small DAC adjustments — the YIG-tune or LO-trim DAC being nudged for thermal correction.

---

## Sweep / trace render pathway

The IRQ6 sample-capture handler at ROM `0x40C2` (idle mode) detects
end-of-sweep and sets bit 13 of RAM `0xFFBEFA`. The firmware's main
loop is supposed to detect this flag and render the captured samples
as a trace polyline.

### Sweep-done processor

| PC      | Func                                                  |
|---------|-------------------------------------------------------|
| `0x017346` | `fcn.17346` — sweep-done processor. First instruction is `bclr #13, $befa.w` (acknowledges the sweep-done flag). Calls slot `0x43C` (fcn.9A52 = first-stage sweep-done processor) then chains through slots `0x640`, `0x5A4`, `0x15A` for further processing. |
| `0x008A4`  | Dispatch table slot pointing at `fcn.17346` — `jmp $17346.l`. **Has no direct callers**: nothing in ROM does `jsr $8a4.w` or `bsr fcn.17346` via the slot. fcn.17346 is reached only via PC-relative `jsr fcn.00017346(pc)` from the 0x18000-0x18200 range of the **operating tick** body (10+ call sites). |
| `0x019088` / `0x019098` | Operating-tick call sites in `fcn.18568`'s body that lead (transitively, via slots `0x472` / `0x50E`) to the sweep-done processor. |

### The shared architectural gate

The sweep-done processor at `fcn.17346` is only reached when the
operating tick at `fcn.18568` runs FAR ENOUGH to execute PC `0x19088`+
(deep inside the function body, well past the early state-test exits).
Like the key consumer, this is blocked by:

1. The natural dispatch chain doesn't reach `fcn.18568` (path A at
   PC `0x1E60` perpetually redirects via `bf0a = 0x3AD0`).
2. Even when forced (`ForceOperatingTick`), the function exits early
   via one of its many state-flag branches (`b1e0 & 6`, `b1e4 == 0x34`,
   `b07a.b`, `b07c.d`, `b0ce.b`, etc.) before reaching `0x19088`.

**Verified by `cmd/sweeprender`** (Rev L, 80M-cycle pre-tick boot +
10M-cycle forced operating tick with IRQ5 ticks):
  - `befa.13 = 1` confirms the sweep-done flag IS set (IRQ6 fired
    1109 times, samples captured into the trace buffer at
    `0x2FD508`-`0x2FD82A`).
  - After `ForceOperatingTick`: `befa.13` STAYS set, no `lines` /
    `paints` delta — the operating tick exits before reaching either
    the sweep-done bclr at `0x17346` or any trace-drawing code.

So both gate C (key consumer) and the trace render are blocked by the
SAME architectural issue: the operating tick can't be reached or made
to run to completion. Fixing either deliverable requires either:

  - A sophisticated "tick driver" that pre-arms all the operating-tick
    state-flag conditions to take the deep paths.
  - Finding and patching the path-A obstruction at PC `0x1E60` so
    `fcn.1B40` dispatches to `0x148` (the operating tick) rather than
    `0x3AD0` (the sweep handler that never returns).
  - Building the GPIB/TMS9914A command pipe so external commands
    can drive the firmware through paths that bypass this gate.

### Where the trace actually gets drawn (when it does)

Per [docs/research.md](research.md) section 7 + the rev-l-firmware-switch
memory: the trace is NOT drawn via SCI vector commands (`0x8801` ALINE
opcode). The A/B test in `cmd/sweeprun` confirmed 7684 IRQ6 events
produced +378 extra glyphs (annunciator updates) but **zero additional
lines, rects, or dots**. The trace must go through direct HD63484
video-RAM writes via PAINT / WPTN-with-large-count / WRITE-AREA
commands — exactly the kind of raster-write the screen-background
fill at MAR=`0x4000/0x0000` uses, just targeting a different MAR in
the trace area.

### Operating-tick state machine (gate-common to gate C and trace render)

`fcn.18568` is **a continuous loop, not a one-shot function**: PC 0x18A88
is `bra $18568` — a tail-call back to entry. Each iteration tests state
flags, takes one of many branches, and either reaches a deep target
(key-flag bclr at 0x18F42, sweep-done bclr at 0x17346 via slot dispatch)
or loops back to the entry. The dispatcher's stack-rts trick into this
function is what would *start* the loop from interrupt context.

**Early-branch tests in the entry block (PC 0x18568 — 0x185D0):**

| PC      | Test                                | Default value after boot     | Pre-arm to take deep path |
|---------|-------------------------------------|------------------------------|---------------------------|
| 0x18572 | `btst #11, $b010.w` ⇒ exit 0x18ADC  | `b010 = 0x0000` ✓            | (no change needed)        |
| 0x18588 | `(b1e0 & 6) != 0` ⇒ 0x191E0         | `b1e0 = 0x1900` ✓            | `b1e0 := 0x0200`          |
| 0x18592 | `b1e4 == 0x34` ⇒ 0x185AC            | `b1e4 = 0x0000` ✓            | (no change)               |
| 0x1859A | `bc64 bit 13`                       | `bc64 = 0x8006` (bit 13 = 0) | (no change)               |
| 0x185AC | `b07a bit 11` ⇒ exit 0x18ABC        | `b07a = 0x0000` ✓            | (no change)               |
| 0x185B6 | `b07c bit 13` ⇒ exit 0x18ABC        | `b07c = 0x0011` (bit 13 = 0) | (no change)               |
| 0x185C4 | `b0ce bit 11` clear ⇒ 0x18642       | `b0ce = 0x8000` (bit 11 = 0) | `b0ce \|= 0x0800`          |

**Deep-path gates discovered (PC 0x188B6 — 0x18A88 main loop body):**

| PC      | Test                                | After pre-arm     | Needed     |
|---------|-------------------------------------|-------------------|------------|
| 0x188FC | `(b1f8 & 0x1800) == 0x1800`         | `b1f8 = 0x0056`   | `b1f8 \|= 0x1800` |
| 0x18AFC | `b1e0 bit 9` clear ⇒ 0x18FD6 (past key bclr) | `b1e0 = 0x0200` ✓ | (bit 9 set) |
| 0x18B00 | `befa bit 10` set ⇒ 0x18FD6         | befa keeps getting bit 10 set | `befa &= ~0x0400` |

**Empirical findings (`cmd/tickflags`, Rev L, 30M boot + 20M instrumented steps):**

  - WITHOUT pre-arm: 0 instructions executed inside `fcn.18568` body
    (function exits via early branches before doing any work).
  - WITH pre-arm above: **2,062,783 instructions executed inside the
    body**, deepest PC reached `0x18A88` (the loop-back instruction).
    Function ran its full main linear path.
  - PC 0x18F42 (key bclr): NOT REACHED — gated on additional state we
    haven't yet enumerated, somewhere between 0x18B14 and 0x18F30.
  - PC 0x17346 (sweep-done): NOT REACHED — same reason; this is reached
    via slot dispatches from inside the loop body.

**Next step**: enumerate the remaining conditional branches between
PC 0x18B14 and PC 0x18F42 to find the additional state gates. Use
`cmd/disasm` + `cmd/dispatch` to follow branches; pre-arm matching
RAM bits in `cmd/tickflags` and re-measure deepest PC reached.

---

### Trace buffer addresses

| Address    | Func                                                      |
|------------|-----------------------------------------------------------|
| `0x2FD508` | Trace buffer start (A5 initialises here when sweep arms)  |
| `0x2FD82A` | Trace buffer end (= start + 802 = 401 samples × 2 bytes) — held in `RAM[0xFFBF30]` |
| `0x40B8`   | IRQ6 capture handler — A5++ stores samples, compares with `RAM[0xFFBF30]` for end-of-buffer |
| `0x40C2`   | IRQ6 idle/end-of-sweep handler — sets `$befa.w` bit 13 (sweep-done) and bit 11 (=`0x2400`) |

`RAM[0xFFBF34]` holds the active IRQ6 vector: `0x40C2` at idle,
`0x40B8` when actively sweeping. The firmware arms the sweep by
switching this pointer.

---

## CalRAM working buffer (`0x2FC000`–`0x2FFFFF`)

| Offset | Func                                                              |
|--------|-------------------------------------------------------------------|
| `0x000` | Cal data working copy (firmware copies 4082 bytes from cal NVRAM here at boot) |
| `0x013` | IRQ6 sample-capture branch byte — `btst #4, $2fc013.l` at ROM 0x40D4 picks "store sample" vs "end-of-sweep" |
| `0x1508` | Trace-buffer start (A5 initialises here, advances 802 bytes per sweep) |
| `0xDF5` | Highest observed cal-data offset (490+ references in docs/rom.asm) |

---

## Firmware dispatch jump table (ROM `0x000C0`–`0x007B0+`)

The firmware's main organizational structure: a flat, contiguous table of
6-byte JMP instructions starting at ROM offset `0x0C4`. Each entry is
`4EF9 hh hh ll ll` = `jmp $longabs.l`. Entries are addressed by their
offset within the table; the firmware uses `jsr $XXX.w` (16-bit short
addressing) to invoke an entry, executing the JMP and tail-jumping to
the actual handler.

The table starts AFTER the M68K exception/IRQ vector area at
`0x000`–`0x0BF` (which is 48 longwords: initial SP/PC at 0x0/0x4, then
vectors 2..47 each as a 4-byte address). Use `cmd/dispatch` to resolve
any slot quickly — see below.

There is NO marker or boundary inside the table — earlier notes about a
`dc.w 0x0E00` marker at offset 0x200 were wrong (that byte sequence was
the low half of the JMP-target at slot 0x1FC = `jmp $030E00`).

Total entries ≈ 200+; only a small fraction has been mapped to semantics.

### Confirmed dispatch entries (used by mapped code paths)

| Slot      | Target      | Mapped via | Function |
|-----------|-------------|------------|----------|
| `0x00C0`  | `0x001B34`  | (PC-rel)   | Reset vector — also reachable via the table |
| `0x00CA`  | `0x05ECB6`  | rev-l-memo | Indirect handler pointer (RAM-resident var also points here) |
| `0x00D0`  | `0x00ABDE`  | fcn.1B40   | SCI write: `mode=0x0002, data=0x0180` (display init helper) |
| `0x00D6`  | `0x00C470`  | fcn.5E?    | Used by analog-bus init |
| `0x0124`  | `0x00ABD0`  | fcn.1B40   | SCI write: `mode=0x0002, data=0x8100` |
| `0x012A`  | `0x05FAAE`  | n/a        | Cal subsystem helper |
| `0x0148`  | `0x018568`  | **gate C** | **Operating tick (a.k.a. "key consumer" entry)** — see note below. fcn.1B40 dispatches here when bf03==0 AND bf0a==0. |
| `0x014E`  | `0x032522`  | fcn.3AD0   | Sweep handler — called from operating loop |
| `0x015A`  | `0x05ECA2`  | rev-l-memo | Indirect handler (RAM 0xCA dispatches here)|
| `0x02FE`  | `0x02FFF4`  | rev-l-memo | RAM[0x2FE] indirect handler |
| `0x0304`  | `0x05F11A`  | rev-l-memo | RAM[0x304] indirect handler |
| `0x0430`  | `0x059E2C`  | key-cons   | Called by 0x18F4A inside the operating-tick — small wrapper into the 0x59000 (DLP/display state) subsystem |
| `0x043C`  | `0x009A52`  | rev-l-memo | Sweep-done first-stage processor (called immediately after `bclr #D, $befa.w`) |
| `0x04A2`  | `0x0192C8`  | **gate C** | **Operating-loop handler** — what bf0a perpetually points to; its body ends `bra 0x18568` (key consumer) |
| `0x05A4`  | `0x0309C0`  | rev-l-memo | Indirect handler pointer |
| `0x0640`  | `0x030020`  | rev-l-memo | Indirect handler pointer |
| `0x067C`  | `0x05A0E8`  | key-cons   | Called by 0x18F84 / 0x18FA0 inside the operating-tick — DLP-state subsystem |
| `0x069A`  | `0x058C2E`  | key-cons   | Called by 0x18F3E inside the operating-tick — reads `$b05f.w`, processes input state |
| `0x06DC`  | `0x00967A`  | key-cons   | Called by 0x18FAC inside the operating-tick — tests `$b071.w` bit 6 |
| `0x0736`  | `0x059D2A`  | key-cons   | Called by 0x18F54 inside the operating-tick — DLP-state subsystem (sibling of slot 0x430) |
| `0x0C4C`  | `0x05ECDC`  | **dormant**| **Cal-init entry** — no external callers; only via user CAL command |

**Note on slot 0x148 / fcn.18568**: previously called "the key consumer".
It IS where the bclr of `$bc67.0` (the key-available flag) lives — at PC
0x18F42, deep inside the function. But the function itself is the
firmware's **main operating tick**: a long sequence that tests sweep
state (`$f300.w → $b010.w`, then bits 11), display state (`$b07a.w`,
`$b07c.w`, `$b0ce.w`), mode bits (`$b1e0.w & 6`, `$b1e4.w == 0x34`), and
calls many other dispatch slots (`$6fa`, `$640`, `$5af4`, …) to update
sub-states. Processing the key flag is just ONE of many sub-steps.

So the gate-C investigation's framing was misleading: even if fcn.1B40
dispatched here, a huge amount of sweep / display / mode work runs
before (and after) the key-flag clear. The whole function is what
the firmware would run for one "user-facing tick" cycle.

To look up any slot quickly use `cmd/dispatch` — it reads the JMP at the
slot, prints the target, and disassembles the first three instructions
there:
```bash
go run ./cmd/dispatch/ 148       # single slot
go run ./cmd/dispatch/ C4 200    # range scan
```

### Why this table matters

The dispatch table IS the firmware's high-level control flow. When tracing
a runtime decision (e.g. "what does the IRQ4 handler do next?") the answer
is almost always "jsr $XXX.w" through this table. Mapping any slot you see
in disassembly to its target tells you which subsystem you've entered,
without chasing PC arithmetic.

---

## Memory-decode PAL (`U114`, source: `hp8593a_eeproms/PAL_8590-80159.zip`)

The PAL produces chip-selects from the M68K address bus:

| Select  | Range                   | Equation                |
|---------|-------------------------|-------------------------|
| LROM    | `0x000000–0x0FFFFF`    | low addresses, /MA21    |
| LCAL    | `0x200000–0x2FFFFF`    | `/MA23·MA21·/MA20`     |
| LKBD    | `0xEF8000` (256 B)      | PIT region              |
| LRTC    | `0xEF4000` (32 B)       | Front-panel μC          |
| LMMIO   | `0xFFF000–0xFFFFFF`     | top 4 KB                |

This is what told us 0x200000 is CalNVRAM (not RF/IF) and that the cal SRAM
is 64 KB-wide despite the firmware doing 4082-byte structured reads at boot.

---

## Boot-time menu RAM initializer (resolved)

Chain reached from `reset_pc`:

```
reset_pc → fcn.358C   (RAM partitioner: stamps menu heap bases into RAM 0x9590/0x9578/0x99F4/0x99F8)
        ↓
reset_pc → fcn.5ACB2  (boot-time menu-system init, called at PC 0x3A02)
            ↓
            fcn.5AA88 (allocates + templates 5 menus × 56 entries)
                       ├─ writes 280 entry-pointers to vtable at 0xFF9594..0xFF99F4
                       ├─ writes 5 per-menu state pointers to 0xFF957C..0xFF9590
                       └─ clones ROM 0x25FD2 (165 words = default state template) into each menu state block
            ↓
            fcn.5A552 (per-entry zero-init)
            ↓
            fcn.5A4D4 + fcn.5A918  (derive + install active-vtable pointer at 0xFF9566)
            ↓
            fcn.5AB74 (d0=0xFF: clear per-entry bit flags across all menus)
```

ROM source tables used:

| ROM addr   | Role                                                          |
|------------|---------------------------------------------------------------|
| `0x000CD0` | Dispatch slot; JMP target longword (at `0x0CD2`) = `0x2611C`  |
| `0x0002E6` | Dispatch slot; JMP target longword (at `0x002E8`) = `0x25FD2` |
| `0x025FD2` | 165-word (330-byte) per-menu state default template           |
| `0x02611C` | 56 × 4-byte per-slot initializer pointers (consumed by 0x6A2E)|

All 5 menus boot with identical default state — per-menu handler-ID
differentiation happens at menu-select time via the softkey-bind path
(`fcn.6A2E` and the dispatch family it covers), not from a per-menu ROM
array. See `docs/ROM_DATA_CATALOG.md` "Per-menu position → handler-ID
table" for the full breakdown.

## Real-time clock / system time survey (2026-06-01)

Investigated whether an RTC blocks the boot/cal/operating flow. Tools:
`cmd/clockprobe`, `cmd/calreach`.

**There is NO hardware RTC chip.** The memory-decode PAL (08590-80159) exposes no
clock-chip select — the `LRTC` PAL signal is a misnomer that selects the
**front-panel** processor (0xEF4000), not a real-time clock. The 8593 keeps time
entirely in **software**, advanced by the IRQ5 timer tick.

**Time base — IRQ5 handler (ROM 0x3ECE):**
- `addq.l #1, 0xBF12` — the millisecond/tick counter. ALSO the deadline base for
  the generic timeout primitive (fcn.47fc arms `deadline = BF12 + timeout`;
  fcn.4824 fires when `BF12 ≥ deadline`). The ADC self-cal polls (fcn.5E5DE @
  0x5E5FA, init poll @ 0x5E6FC) time out against this.
- `addq.l #1, 0xBF16` — a second free-running counter (rolls → sets 0xBEFB.7).
- `subq.l #1, 0xBF1A`, `subq.l #1, 0xBF22` — settle/dwell countdown timers, SET
  positive by 0x3B3C0/0x3B3F2 and tested in the operating loop (0x18D90/0x18DAC).
- plus the f300/f400/bb6x sweep-step bookkeeping.

**Measured behaviour (cmd/clockprobe, 120M-cycle boot):**
- BF12/BF16 stay **0 for the first ~25–30M cycles**, then advance ~1 tick per
  ~10k cycles. The freeze is the **SR interrupt mask**: early boot runs at SR IPL 7
  (IRQ5 masked) — injected IRQ5 is correctly ignored until the firmware lowers the
  mask on reaching the operating loop. This is faithful, not a bug. (~18% of all
  chunks sit at IPL 7, concentrated in early boot.)
- BF1A/BF22 free-run **negative** in our boot — i.e. nothing actively sets/uses
  them as timed waits in the paths we reach (their setter 0x3B3C0/0x3B3F2 isn't on
  the boot path).

**Clock consumers and whether any blocks:**
- ADC-cal poll deadlines (fcn.47fc/4824): SAFE — once the clock ticks (post-30M),
  polls complete in 1–2 ticks, far inside the 1000–1500-tick timeouts.
- 5-minute "CAL" reminder: fcn.4DF34 @ 0x4DF4A does `cmpi.l #0x493E0(=300000), BF12`
  → adds annunciator code 0x1B ("CAL"). 300000 ticks ≈ billions of cycles →
  effectively unreachable in a normal boot. Cosmetic.
- Operating-loop periodic work (0x18E22: `cmpi.l #0x64, BF16`) — time-gated housekeeping.
- Date/time DISPLAY (the blank top-left line): formatter fcn.59718 + month-name
  table at ROM 0x5A484 ("JAN FEB … DEC"). The displayed wall-clock is a software
  value that is never SET (no time/date set command issued at boot), so it renders
  blank/default. Cosmetic.

**Conclusion — RTC ELIMINATED as a hard blocker.** The clock is software-only and
behaves correctly given the IRQ mask. The ADC auto-cal sweep that gates ADC-TIME
(see docs/POST_SELFTEST.md) is **not** time-triggered — it is gated on the
DLP/operating-loop state (the DriveTick blocker), independent of any real-time
value. No wall-clock wait stalls the boot.

### Address-coverage audit — no unmodeled RTC anywhere (cmd/unmapped)

To rule out a memory-mapped RTC chip, `cmd/unmapped` audits every bus access in a
200M-cycle boot across three categories:

1. **Truly unmapped (bus OnFault): 4 addresses, none an RTC** —
   `0x310000` (sweep-generator output latch, write-only, intentionally unmodeled)
   and `0xF00000`/`0xF80000`/`0xFBF5FE` (boot RAM-sizing probes from the
   partition code at PC 0x3430/0x344E/0x33EA). No peripheral.
2. **Mapped-but-stubbed devices** — the **MC68230 PIT timer registers
   (0xEF8020–0xEF8034) are NEVER accessed**, so the firmware does not use the
   68230's on-chip timer as a clock. Only 0xEF8000 (PGCR, 3×) and 0xEF8002
   (serial status, polled 1127×) are touched. The front panel (0xEF4000) sees
   only three control writes (0xEF401B/D/F) from the date-title code at 0x599xx.
3. **MMIO 0xFFF000–0xFFFFFF: 101 offsets, none counter-like** — tracking the count
   of distinct values each offset returns, the maximum is **7** (0xFFF618, the
   multiplexed board-ID/option register, already modeled). A live RTC/counter
   register would return dozens of monotonically-increasing values; none does.
   Every heavily-accessed offset is already modeled (sweep f200/f300/f400,
   ACRTC f5fc/5fd/5fe, HP-IB f60x, sweep DACs f70x, analog I/O f728/72a,
   ADC f75c/75e).

**Definitive: there is no hardware RTC in any address range the firmware accesses,
nor any unmodeled counting register.** The date-title formatter (fcn.59718) runs
at boot and reads no unmodeled hardware — its time source is a software date held
in RAM (never SET at boot → renders blank). Time-of-day is purely the software
IRQ5 counter (0xBF12/0xBF16). The RTC is conclusively eliminated as both a device
and a blocker.

### Deep audit: PIT serial 0xEF8000/0xEF8002 — adequately stubbed, NOT a blocker

The most heavily-polled stubbed register from the coverage audit was 0xEF8002
(MC68230 PIT, polled 1127×). Reversed fcn.2EE8 (the boot serial-transport init):

- The transport is selected by RAM flag `0xB05F`: `==0` → the **PIT** path
  (0xEF8000/8002); `!=0` → the alternate 0xFFF140/0xFFF148 controller. Our boot
  takes the PIT path (matches the audit — 0xFFF148 is never touched).
- The PIT path (ROM 0x2F96–0x2FF0) writes MC68230 control bytes (0x72/0x5D/0x10/
  0x24) to 0xEF8002 with `dbra` handshake delays, then reads **port A (0xEF8000)**
  twice into a stack local. That read is a **handshake-acknowledge side-effect** —
  the value is **discarded** (the local is `clr.w`'d at 0x31FA before any use; the
  downstream comm-config at 0x3134 reads the unrelated global 0x9AFA). So the
  zeroed stub is correct; the read value cannot divert the boot.
- The 1127 runtime reads of 0xEF8002 are serial-status polls during HP-IB/printer
  output; our RAM-backed stub returns consistent values and the firmware proceeds.

**Verdict:** the PIT/serial range is the HP-IB/serial transport, adequately
modelled as a stub, and is NOT the blocker. Eliminated. (The genuinely
blocker-relevant unmodelled surface is the analog-measurement path — the A7 I/O
bus 0xFFF728/72A and the measurement/alignment DLP flow — not any serial port.)

### CORRECTION (2026-06-01): there IS a hardware RTC — at 0xEF4001–0xEF4017 (LRTC select)

The "RTC eliminated" conclusion above was **WRONG** — it was based only on the
default-boot access trace, with timedate mode OFF. The user's physical observation
(the date is retained across a reboot) is correct: there is a **battery-backed
hardware RTC**, and it is real silicon, not a software clock.

**Location: 0xEF4001–0xEF4017 — the `LRTC` PAL select range.** "LRTC" was NOT a
misnomer (docs/rom_analysis.md's earlier "LRTC selects the front-panel chip, not
an RTC" claim is wrong): the front-panel/LRTC address space at 0xEF4000 carries a
**4-bit-bus BCD real-time clock** whose 12 nibble registers are MULTIPLEXED with
the key-matrix scan over the same addresses.

**The RTC-read routine** (fcn.59E2C, and an identical twin ending at 0x59E2A,
reached via slot fcn.430) reads 12 nibbles and packs 6 BCD bytes, then strobes
`move.b #4, 0xEF401B`:

| byte | hi-nibble @ (mask) | lo-nibble @ | field  | BCD range |
|------|--------------------|-------------|--------|-----------|
| -0x6 | 0xEF4017 (0xF)     | 0xEF4015    | year   | 00–99     |
| -0x5 | 0xEF4013 (0x1)     | 0xEF4011    | month  | 01–12     |
| -0x4 | 0xEF400F (0x3)     | 0xEF400D    | day    | 01–31     |
| -0x3 | 0xEF400B (0x3)     | 0xEF4009    | hour   | 00–23     |
| -0x2 | 0xEF4007 (0x7)     | 0xEF4005    | minute | 00–59     |
| -0x1 | 0xEF4003 (0x7)     | 0xEF4001    | second | 00–59     |

fcn.59EF0 then formats hour/min/sec as "HH:MM:SS" (BCD nibble → +0x30 ASCII, ':'
separators) — the top-left time display. The high-nibble masks (1/3/7 for the tens
of month/day-hour/min-sec) are the signature of a standard BCD calendar RTC such as
the **OKI MSM6242** / Epson RTC-62421/72421 family (4-bit registers, sec…year).

**Why the audit missed it:** the RTC read only runs when CONFIG → TIMEDATE mode is
ON (off by default), so it never executed in the instrumented boot. And our
`device.FrontPanel` already CLAIMS 0xEF4001–0xEF4017 and decodes them as the KEY
MATRIX, so even an RTC read would have been silently absorbed as key data — not
faulted, not flagged. This is the "mapped-but-stubbed within a device" blind spot.

**Status vs. the boot/cal blocker:** the RTC is NOT a boot/cal/trace blocker (it is
read only in timedate-display mode). But it is genuine unmodelled hardware — to make
the date/time display work, `device.FrontPanel` needs an RTC mode: when the firmware
selects the clock (the 0xEF401B command path) the 12 nibble registers must return
BCD time instead of key-matrix data. Battery-backed in real HW (A16A1BT1 domain) →
the retained date. Likely chip: MSM6242-class. See docs/HARDWARE.md §6.
