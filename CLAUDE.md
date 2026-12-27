# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

A reverse-engineering and emulation project for the **HP/Agilent 859X series spectrum analyzers** (8590/8592/8593/8595/8596). The instruments run **Motorola 68000 (M68K, big-endian)** firmware stored across four byte-wide EEPROMs. The long-term goal is a full virtual HP 8593A instrument that boots the real firmware to its operating UI.

> **Assessment & modernization blueprint:** [docs/ASSESSMENT_AND_MODERNIZATION.md](docs/ASSESSMENT_AND_MODERNIZATION.md) is an adversarially-verified (2026-06-14) audit of the whole RE/emulation state (subsystem grades, the MMIO contract surface, the timing-model verdict, the hardware-driver-layer inventory) plus a five-path modernization blueprint (original-FW-on-new-HW / native reimpl / Zynq-FPGA / swap-a-block / **minimal-M68K headless-RF-front-end**) and a ground-truth capture appendix. The recipe that generated it: [docs/ASSESSMENT_PROMPT.md](docs/ASSESSMENT_PROMPT.md). **Headline (VERIFIED): boots to the operating UI, POST clean, graticule renders, the spectrum trace paints in the natural sweep-driven boot (`TestNaturalTracePaints`), and front-panel menus/softkeys work end-to-end (`TestFrontPanelMenuKeys`, [docs/KEYBOARD_MAP.md](docs/KEYBOARD_MAP.md)). HP-IB queries and commands work end-to-end through the TMS9914A at `0xFFF120–12E` (`TestHPIBQueryRoundTrip`, [docs/HPIB_9914.md](docs/HPIB_9914.md)); use `Machine.HPIBWrite` / `HPIBQuery`. The A7-bus register→DAC map is resolved by disassembly ([docs/A7_ANALOG_IO_BUS.md](docs/A7_ANALOG_IO_BUS.md)), and frequency, span, bandwidth, reference level and log/linear all follow the firmware's register writes ([pkg/emu/device/receiver.go](pkg/emu/device/receiver.go)). `LoadCalDump` also gives the hardware that unit's gain, flatness and log-amplifier errors ([unit.go](pkg/emu/device/unit.go)), so the firmware's corrections cancel them.**

## Commands

```bash
make help          # list every target
make tools         # build the cmd/ tools into bin/
make gui           # open the live instrument (CAL=<CAL DUMP file> loads calibration data)
make web           # browser interface: the emulator (CAL=<CAL DUMP file>), or PROLOGIX=COM5 / VISA=GPIB0::7::INSTR
make dist          # saweb for Windows, Linux and the Raspberry Pi, in bin/
make trace         # save the emulator's trace as CSV, JSON and PNG in traces/
make test          # every test, ~30 s; the machine tests run in SHARDS=4 processes
make test-short    # skip the long boots
make test-fast     # test-short without the packages that need libunicorn (use this on yoda)
make test-one TEST=TestNaturalTracePaints   # one machine test, with its log
make check         # gofmt, vet, build, short tests: run before a commit
make golden        # regenerate the boot screen reference picture
make rom           # write the 1 MB Rev L ROM image to bin/rom_gold.bin
```

**`cmd/` tool binaries go in `bin/` (git-ignored).** Build them with `make
tools`, then run e.g. `./bin/disasm 7340 7440`. Do **not** `go build ./cmd/x` from the repo root — that drops
a stray binary in the working dir; use `make tools` or `go build -o bin/
./cmd/x` instead. For one-off invocations `go run ./cmd/x` is still fine (it
builds to a temp dir, not the root).

Two cgo dependencies:
- **Musashi** (vendored in `third_party/musashi/`) — built by `go build` via unity build in `pkg/emu/cpu/musashi/musashi_core.c`; no separate install needed. `m68kops.c` and `m68kops.h` are generated from `m68k_in.c` but **are kept in git**, so that a fresh clone builds. After changing `m68k_in.c`, regenerate them and commit the result: `cd third_party/musashi && cc -o m68kmake m68kmake.c && ./m68kmake`. `make clean` in that directory deletes them.
- **Unicorn** — dynamically linked native library; install with `brew install unicorn` on macOS; set `DYLD_FALLBACK_LIBRARY_PATH=/usr/local/lib` when running Unicorn-linked tests.

**Second checkout on the Linux bench host** (`yoda`, where the real 8593E hangs off GPIB): `/bigdata/src/HP859X_SA`, go 1.26.2. `go build ./...` is clean and the Musashi + romloader tests pass, so the emulator runs there. Two Linux-specific things: Musashi's `m68kfpu.c` calls `sin`/`cos`/`sincos`, which link implicitly on macOS but not on Linux — hence `#cgo linux LDFLAGS: -lm` in [pkg/emu/cpu/musashi/musashi.go](pkg/emu/cpu/musashi/musashi.go); and **libunicorn is not installed there**, so `internal/emutest` (the DiffCores oracle gate) fails to link — build/test the specific packages you need rather than `./...` if that matters.

## Firmware

**Canonical image: Rev L 98.06.15** (1 MB, 4 × 27C020 EEPROMs). Sourced from `hp8593a_eeproms/*.HEX` (Intel HEX format, parsed on the fly by [pkg/emu/romloader/](pkg/emu/romloader/)). Reset vector SP=`0xFF948A`, PC=`0x1B34`.

> **Firmware-dump note (2026-05-30):** the canonical files were switched FROM the
> **Opt-027** dump TO **plain Rev L 98.06.15** because the **Opt-027 EEPROM dump is
> corrupt** — its U24 (MSB) chip is ~half unprogrammed (`0xFF`) in the DLP record
> region `0x70100–0x71FFE` (2039 bytes, all in that range; reset vector + the rest
> of the image are byte-identical to plain Rev L). The corruption blanked the
> compiled body of the factory power-up DLP routine `__PKIP` → out-of-range
> dispatch token `0x2FF` → 68000 address error → the firmware's own recovery
> **rebooted the instrument** → POST's destructive RAM test wiped live state → an
> infinite **boot/reboot loop** that masqueraded for many sessions as a "DLP
> derail / DriveOperatingTick blocker." Plain Rev L has `__PKIP` intact and boots
> straight to the operating loop with no derail. The bad Opt-027 dump is archived
> under `hp8593a_eeproms/Firmwares/extracted/Rev. L 98.06.15-Opt. 027/`; re-dump
> the U24 chip from the real instrument to restore Y2K Opt-027. Tools take a
> `ROM_DIR` env override to load any revision. Full forensics:
> [docs/DLP_STARTUP_DERAIL.md](docs/DLP_STARTUP_DERAIL.md) +
> [docs/DLP_VM_ARCHITECTURE.md](docs/DLP_VM_ARCHITECTURE.md). **Lesson: check a
> firmware dump for unprogrammed `0xFF` runs in code/data regions before deep-RE'ing
> an apparent firmware bug.**

The earlier **17.12.90** development build (4 × 27C010 = 512 KB raw .bin) is archived under [hp8593a_eeproms/legacy_17.12.90/](hp8593a_eeproms/legacy_17.12.90/). All Rev L-specific firmware facts (PCs, IRQ handler addresses) differ from 17.12.90 — see the "Stale 17.12.90 PCs" notes below.

### ROM reconstruction ([pkg/emu/romloader/](pkg/emu/romloader/))

The 16-bit M68K data bus is split across two byte-wide EEPROMs per bank, two banks. **Rev L's bank ordering** (empirically derived from the reset vector — only one ordering gives plausible SP/PC):
- Lower bank (offset 0): `U24 (MSB)` + `U7 (LSB)` — contains the reset vector
- Upper bank (offset 0x80000): `U23 (MSB)` + `U6 (LSB)`

This is **swapped** vs the 17.12.90 build (lower was U23+U6, upper was U24+U7). The chip-position-to-bank mapping on the A16 PCB changed at some point between the two revisions.

`romloader.LoadDir("hp8593a_eeproms")` parses the four .HEX files, interleaves MSB/LSB byte-by-byte per bank, concatenates both banks → 1 MB image. Intel HEX parser ([pkg/emu/romloader/ihex.go](pkg/emu/romloader/ihex.go)) handles extended-linear-address (type 04) and extended-segment (type 02) prefixes; unprogrammed bytes default to 0xFF.

### Emulator layer ([pkg/emu/](pkg/emu/))

Goal: full virtual HP 8593A — CPU + bus + memory-mapped peripherals.

> **Full register-level hardware reference: [docs/HARDWARE.md](docs/HARDWARE.md)** —
> every modeled device, its address range, each MMIO register/offset and its read/write
> behavior, the IRQ vector table, and a modeled/stub/gap status per register. Derived
> from the device code. Start there for "what does address X do".

```
pkg/emu/
  bus/          Bus + Device interfaces; 24-bit address-decode mapper; big-endian RAM/ROM
  cpu/          cpu.CPU interface (Reset, Step, Reg, SetReg, SetIRQ)
    musashi/    PRIMARY — cgo adapter over third_party/musashi; autovector IRQ support
    unicorn/    ORACLE — Unicorn-backed adapter for differential comparison only
  device/       timer, intc, keyboard, display, hpib, CalNVRAM at 0x200000
  machine/      machine.New8593A() — wires ROM/RAM/MMIO + devices
  romloader/    Intel-HEX parser + bank interleaver
third_party/musashi/    vendored Musashi M68K C sources
internal/emutest/       DiffCores, LoopBreaker, RunUntilPC harness helpers
```

**CPU core choice:** Musashi (MAME-proven) is the primary core; Unicorn is the differential oracle. The firmware uses heavy TRAPs and autovectored IRQs — requires clean IRQ injection that only Musashi provides.

**Phase-0 gate** (`internal/emutest`): `TestDiffCores_BootPrologue` runs 4 pre-`ORI SR` boot instructions identically through both cores and asserts register-exact agreement. Rev L's prologue: `0x1B34 MOVEA.L (0).w,A7 → 0x1B38 MOVEA.L A7,A6 → 0x1B3A MOVEA.L A6,A5 → 0x1B3C BRA 0x3998` then `0x3998 ORI #0x700,SR`. Unicorn's QEMU-based M68K cannot execute the `ORI #imm, SR` (a known Unicorn limitation); Musashi handles it correctly.

**Phase-1 gate** (`pkg/emu/machine`): `TestMachineBootMilestone_50` executes 50 boot instructions and asserts (a) no Step error, (b) PC stayed in the ROM body, (c) it moved past the reset vector. The original PC-target form was retired in the Rev L switch because exact landing PCs are fragile across firmware revisions; the test now functions as a smoke test for the bus-backed boot prologue. `TestMachineBootDeep` runs 1000 steps without error.

**Phase-2 gate** (`pkg/emu/machine`): `TestMachineBootBulk` runs 20M cycles (with LoopBreaker + periodic IRQ5 injection) and asserts PC ≥ 0xB000. On Rev L this passes in ~1.6M cycles (reaching PC=0xD6CC, the display-init region).

**Phase-4 gate**: `TestMachineBootScreen` boots to the operating loop at 30M cycles and pixel-matches a deterministic golden PNG. `TestMachineBootFaithful` runs the same boot at 100M cycles **without LoopBreaker** — the real ROM checksum (1 MB) and march-RAM test execute against the actual ROM/RAM, driven only by IRQ5 ticks, and still render the boot banner.

**Cal NVRAM boot access pattern (Rev L, measured 2026-05):** during a 100M-cycle faithful boot the firmware reads every byte of cal NVRAM **exactly once** (the byte-checksum sweep at ROM 0x454A) and re-reads **offset 0** three more times for the CPU integrity test at ROM 0x44AA–0x44B8 (`move.l ($200000).l, D6; move.l D6, ($200000).l; cmp.l ($200000).l, D6`). Only offset 0 is ever **written**. **No other offset is polled or compared against a constant** — Rev L has no boot-time "gate byte" of the kind the 17.12.90 build exposed at 0x200A3C. (That was a boot that stopped early; today's full boot reads the calibration data again during display setup.) `CalNVRAM.Synthesize()` is therefore a no-op under Rev L; cal data matters only AFTER boot (frequency sweeps, mode switches, correction tables — paths not yet modelled).

**IRQ5 timer tick:** the firmware's clock (`0xFFBF12`, handler ROM `0x3ECE`) counts **milliseconds**: `OVEN COLD` ends at 300,000 ticks. `pumpTimer` raises IRQ5 every 16,000 CPU cycles, counted by `CPU.Cycles()`, which includes the time spent in interrupt handlers. Without ticks the timer-wait loops never exit. To raise one by hand, run ~400 cycles after `CPU.SetIRQ(5)`, then `CPU.SetIRQ(0)`.

**Known IRQ handlers (17.12.90 — STALE; Rev L equivalents pending):** IRQ1@0x1520 (sweep update), IRQ2@0x197E (rte only), IRQ3@0x1582 (front-panel), IRQ4@0x1248 (HP-IB), IRQ5@0x19E2 (timer tick), IRQ6@0x1B58 (sweep sample capture), IRQ7@0x1980 (NMI). The autovector table at ROM offsets 0x64..0x7C still exists in Rev L; addresses there are the canonical source — re-derive from [docs/rom.asm](docs/rom.asm) when needed.

**Memory map (24-bit bus — hardware-fixed, stable across firmware revisions):**
- ROM `0x000000–0x0FFFFF` (1 MB read-only — Rev L; 17.12.90 only used 0x000000–0x07FFFF)
- **CalNVRAM** `0x200000–0x20FFFF` (64 KB battery-backed cal SRAM; selected by U114 PAL's `LCAL` = `/MA23·MA21·/MA20`; [pkg/emu/device/calnvram.go](pkg/emu/device/calnvram.go))
- **CalRAM** `0x2FC000–0x2FFFFF` (16 KB scratch RAM; firmware copies cal NVRAM here at boot then uses it as a working buffer — 490 firmware references in [docs/rom.asm](docs/rom.asm) with offsets in 0x000–0xDF5. With this mapped, the trace-buffer pointer A5 properly initialises into the region at `0x2FD508`; without it, A5 stays at a placeholder and the IRQ6 sample-capture handler at ROM 0x4088 can never store samples. The IRQ6 handler also tests `btst #4, $2fc013.l` to pick between "store sample" and "end-of-sweep" dispatch paths.)
- RTC `0xEF4000–0xEF401F` (battery-backed BCD real-time clock, OKI MSM6242-class; PAL `LRTC` select — **CORRECTED 2026-07-12: this window is EXCLUSIVELY the clock chip** (12 odd-offset BCD regs + 3 control regs); there is NO key matrix here. **Corrected 2026-12-27:** the front-panel keys are a matrix at `0xFFF400` and the knob is `0xFFF300` bits 14–15, both scanned by IRQ5 (docs/HARDWARE.md §5.1a): `device.FrontPanel`, `Machine.PressKey`, `Machine.TurnKnob`, test `TestFrontPanel`. The clock is `device.Clock`. The external keyboard at `0xEF8000/0xEF8002` is separate, docs/KEYBOARD_MAP.md)
- External keyboard `0xEF8000–0xEF80FF` (MC68230; `device.ATKeyboard`; PAL `LKBD` select; IRQ4)
- TestRAM `0xFEC000–0xFEFFFF` (16 KB; march-test target)
- RAM `0xFF0000–0xFFEFFF` (60 KB; Rev L stack SP=`0xFF948A`)
- MMIO `0xFFF000–0xFFFFFF` (4 KB; 8254 timer at +0x001–0x007, odd bytes (it starts each sweep reading), sweep registers at +0x200/+0x300, SCI/HD63484 at +0x5FC, TMS9914A HP-IB at +0x120 (**corrected 2026-12-26**; not +0x600), timer-ack at +0x634, **indirect analog-bus at +0x75C/+0x75E** — see below)

**Digital demodulator port at 0xFFF75C/0xFFF75E.** **Corrected 2026-12-27:** it is the host port of the signal processor (DSP56001-type registers) on the digital demodulator card, Option 151 (the firmware's own messages are `DD DSP FAIL` and `DD DSP ERROR`), not a mux + DAC + ADC. The firmware also uses the card as a fast converter: zero span below 20 ms, and every span with `DET NEG`. It sends messages (parameter count, parameters, function code) and reads samples back. Model: [digitaldemod.go](pkg/emu/device/digitaldemod.go); messages: [docs/HARDWARE.md](docs/HARDWARE.md) §6.1; test: `TestNegativePeakDetector`. The rest of this paragraph is the older reading, kept for its boot history: Indirect analog-control bus: classic register-select + data port pattern. The firmware writes selects to `0xFFF75C` (observed values: 0x20, 0x90, 0x91, 0x93, 0x95, 0x96, 0x97, 0x9A, 0x9D, 0x9F) then reads/writes the addressed register through `0xFFF75E` — the A16's analog-control hybrid (mux + DAC + ADC readback). In the operating loop, the firmware writes 0x9A to 0xFFF75C and polls 0xFFF75E in a tight loop at ROM 0x5E5FA. The poll body computes `(stack(-1,A6) & low_byte(read)) == stack(+9,A6)`; with instrumented stack values `0x12` and `0x02` respectively, the natural-match low byte is `0x02`. Returning the match value EVERY read fast-exits the loop and the firmware skips its background annunciator-redraw work (degrades render to ~30 lit pixels); returning it NEVER means the firmware never enters the sweep-arm code path (also stalls). **Solution**: model 0xFFF75E as a periodic-match register — return `0x0002` every `indirectMatchEveryNReads` reads (currently 256), so the firmware experiences the same "occasionally ready, mostly busy" cadence a real ADC produces. With this in place, between 30M and 100M cycles the firmware armed the sweep (`FFBF30 = 0x2FD82A`, the trace buffer end at 401 samples; `FFBF34 = 0x40B8`, the IRQ6 capture handler). Injecting IRQ6 after that point successfully fills the trace buffer (verified: A5 advances by exactly 802 bytes = 401 samples per sweep). Documented in [pkg/emu/device/mmio.go](pkg/emu/device/mmio.go). **UPDATE (2026-05-29):** the periodic-match stub was replaced by a faithful **ADC conversion state machine** in [pkg/emu/device/analogbus.go](pkg/emu/device/analogbus.go) — `0x9A` is now a status register (bit0 EOC/data-ready set after a conversion is triggered by the `0x97` DAC-low write, cleared on the `0x9F` result read; bit1 ready, bit2 settled ⇒ `0x06` idle / `0x07` data-ready). This was required because the 8593 boot's PRESET ADC cal (`fcn.5E6E8`) has **conflicting** `0x9A` poll contracts (init poll wants exactly `0x06`; conversion-done polls want bit0 set) that no constant satisfies — see [docs/ANALOG_BUS_MODEL.md](docs/ANALOG_BUS_MODEL.md). With it, the boot clears the analog gate and advances ~10× into the **startup-DLP execution** (`WININIT`/`WINOPEN`/`MENU` scripts; renders "EMPTY DLP MEM"). **UPDATE (2026-05-30): boot now renders the operating UI.** The startup DLP derailed at `0x34C94` because the DLP interpreter `jsr`s through a token-handler table with no bounds check, *relying on the 68000 address-error exception* to catch a malformed token (a global routine `__PKIP` whose record offset points past the populated records → token `0x2FF` → `jsr` to a garbage **odd** address). Our Musashi had `M68K_EMULATE_ADDRESS_ERROR` **OFF**, so the bad `jsr` executed garbage instead of faulting into the firmware's address-error handler (ROM `0x3B16`). Enabling it ([third_party/musashi/m68kconf.h](third_party/musashi/m68kconf.h)) lets the firmware recover: the boot runs the full startup DLP and **renders the operating UI** (status annunciators, ref-level/atten, graticule — `screens/boot_operating_ui.png`) and processes the front-panel key flag. Full chain + RE record: [docs/DLP_STARTUP_DERAIL.md](docs/DLP_STARTUP_DERAIL.md) (`cmd/naturalkey -dlptrace` is the tracer that cracked it). `TestMachineBootScreen` was revived with a new golden then, but is skipped again now (see the Phase-4 display gate).

**Rev L IRQ vector handlers** (from ROM longwords at 0x60–0x7C):
- IRQ1 → `0x002AB8` — **sweep stopped** (sets `befa` bit 13, writes "stop" to f300). **Never raise it per sweep point**: it ends the sweep, which cut band segments short and caused `ADC-TIME FAIL` after `IP;`. `driveSweepCycle` raises IRQ6 per reading, and IRQ1 only when a fast-converter sweep's time is up.
- IRQ2 → `0x003A94` — rte-only (noop)
- IRQ3 → `0x002B1E` — **RTC tick** (CORRECTED 2026-07-12: sets `bc67.0` + ACKs `0xEF401B`; drives the TIMEDATE clock redraw, NOT key input)
- IRQ4 → `0x002642` — HP-IB
- IRQ5 → `0x003ECE` — timer tick (Rev L equivalent of 17.12.90's 0x19E2)
- IRQ6 → `0x004088` — sweep sample capture: `move.w $f200.w, D7` (read ADC) → optional scaling → vectored dispatch via `move.l $bf34.w, -(A7); rts`. The dispatch pointer at `0xFFBF34` comes from the table at ROM `0x48`: `0x40C2` end of sweep, `0x40B8` one reading per point (sweeps up to 50 ms), and for slower sweeps `0x410A` highest, `0x412A` last, `0x4140` last above a threshold, `0x4162` average of `BF3C` readings.
- IRQ7 → `0x003A9E` — NMI

**Musashi memory routing:** Musashi's required-extern `m68k_read/write_memory_*` are Go `//export` functions in `bus_callbacks.go` that dispatch through `activeBus` (a package-level `*bus.Bus` set by `New()`). The file has no cgo preamble (cgo forbids preamble + `//export` in the same file). Disassembler stubs in `bridge.c` forward to these same callbacks. Unmapped bus reads return `0` (OnFault handler) to match flat-memory boot behaviour.

**Musashi integration:** Musashi is compiled as a unity build (`musashi_core.c` includes all `.c` TUs). `m68kconf.h` is modified in-tree (vendored — we own it): `M68K_INSTRUCTION_HOOK M68K_OPT_SPECIFY_HANDLER`, `M68K_EMULATE_PMMU M68K_OPT_OFF`, **`M68K_EMULATE_ADDRESS_ERROR M68K_OPT_ON`** (`m68kconf.h:237` — the DLP-derail recovery; see the firmware-dump note). `RESET_CYCLES` drain and `SR` normalisation to `0x2700` are required after `m68k_pulse_reset()`. `m68k_execute(1)` loop for single-step (any M68K instruction takes ≥4 cycles; 1-cycle budget guarantees exactly one instruction). **Config-file footgun (RESOLVED 2026-07-12):** the build uses `m68kconf.h` because the cgo CFLAGS set **no `-DMUSASHI_CNF`** (`m68k.h:50` only includes the alternate config when that's defined). A stale orphan `pkg/emu/cpu/musashi/musashi_config.h` set `M68K_EMULATE_ADDRESS_ERROR OFF` and was **included by nothing** — it has now been **deleted** (`git rm`; build + tests re-verified green) so a future port that flips on `-DMUSASHI_CNF` can no longer silently disable address-error and re-open the DLP-derail failure mode. If you reintroduce an alternate config, keep `M68K_EMULATE_ADDRESS_ERROR ON`.

**Musashi bulk execution and disassembly:** `CPU.Run(cycles int) int` calls `m68k_execute(cycles)` directly (single cgo call vs N calls for N instructions — essential for multi-million-cycle boot tests). `CPU.Disasm(addr uint32) (string, uint32)` calls `m68k_disassemble` through the active bus — used in `cmd/tracestall` to analyse stall points without needing a text disassembly file.

**LoopBreaker** (`internal/emutest`): breaks known firmware delay loops without corrupting functional loops. Exact PC-range based with hysteresis. Rev L entries:
- ROM checksum inner: `0x454A–0x456A` → D0=0 (8× unrolled byte adds + `dbra D0`; outer segment loop at `0x458A` bounds total work)
- March RAM test: `0x4784–0x47F6` → A2=0xFFBFFE (two sub-loops calling shared check body via `jmp (A3)`; A1=0xFFC000)

A calibration delay equivalent to 17.12.90's `0x2420` has not been needed: with the two breakers above plus periodic IRQ5 injection, the firmware reaches the display init at PC=0xD6CC in ~1.6M cycles and the operating loop at ~30M.

**Canonical boot procedure:** `Machine.BootToOperating(maxCycles)` is the single source of truth for booting the image — it runs the chunked `Run()` loop with the LoopBreaker and periodic IRQ5 injection. Tests and all `cmd/` tools call it rather than re-deriving the loop. Call `CPU.Reset()` first.

**Phase-4 (display) gate** (`pkg/emu/machine`): `TestMachineBootScreen` boots to the operating loop and pixel-compares the SCI display framebuffer against a committed golden PNG (`pkg/emu/machine/testdata/boot_screen.png`). The render is deterministic; regenerate intentionally with `UPDATE_GOLDEN=1 go test ./pkg/emu/machine/ -run BootScreen`.

**Display is the HD63484 ACRTC** ([pkg/emu/device/display.go](pkg/emu/device/display.go)). Confirmed from CLIP 5963-2591 (A16 parts list): **U301 = `1820-6351` IC63484-8S ACRTC**, with U305/U306 = 2×256-Kbit SRAM = 64 KB video RAM. The "SCI" naming in the code is a *misnomer carried over from initial RE*; the protocol decoded at `0xFFF5FC`/`0xFFF5FE` IS the **HD63484 ACRTC command set**. `HP8593AMMIO` forwards word writes at offsets 0x5FC/0x5FE to an attached `*SCIDisplay` (name retained for now), which decodes the command stream into an `image.RGBA` framebuffer.

**The display is 2 bits per pixel**: 8 px/word, 512×256, with text/graticule (colour 1) and trace (colour 2) erased separately. [pkg/emu/device/hd63484/](pkg/emu/device/hd63484/) follows the manual's pixel rules (pattern RAM → `CL0`/`CL1` → area → logical operation), and the picture agrees with the real unit's photograph (`docs/8593E_disp.jpeg`). Commands and rules: [docs/HD63484_DRAWING_COMMANDS.md](docs/HD63484_DRAWING_COMMANDS.md); faults found and ideas ruled out: [docs/DISPLAY_FINDINGS.md](docs/DISPLAY_FINDINGS.md). **If something draws wrongly, check the chip rule first; do not add an 8593-specific exception.** Every past exception (clean clear, line stipple, glyph colours, frame snapshot, 0x4400 raster) turned out to be a misread rule.

**A16 hardware architecture (from official docs):** the parts list (`docs/8590 CLIP 5963-2591.pdf` pp.172–184) + the 08590-90316 service guide (`docs/08590-90316.pdf`, 674 pp, text-searchable) document the A16 board. Key chips: **U12** M68000 16 MHz, **U301** HD63484 ACRTC, **U57** MC68230 PIT, **U47** 12-bit ADC (hybrid), **U64+U201** 8-ch analog mux (the ADC input mux), **U25** is a service-mode bus jumper (free-run mode — NOT a board-ID strap), **U114** 22V10 PAL (`08590-80159.JED/.PLD` in [hp8593a_eeproms/PAL_8590-80159.zip](hp8593a_eeproms/PAL_8590-80159.zip)) is the memory-decode PAL — its equations are what told us 0x200000 is CalNVRAM, not RF/IF. ADC input mux selects **CRD_ANLG_2 / VIDEO_IF / +2VREF / ACOM** (service guide Ch.9 p.375); the `ADC-2V`/`ADC-GND` annunciators come from the firmware's `2V REF DETECTOR` / `GND REF` service-diag routines (Ch.4 p.240–241). Full details + status: [docs/rom_analysis.md](docs/rom_analysis.md).

**Tools** (`cmd/`, 23 of them): listed by purpose in [cmd/README.md](cmd/README.md). Most used: `disasm <from> <to>`, `findref <word>`, `dispatch <slot>`, `renderframe [cycles] [out.png]`, `gdbserver`, `displayprobe`, `cmdref`. The one-off probes that older notes in `docs/` mention were deleted on 2026-12-26; they are in git at `0c478d2`. Do not add a tool per question: write a Go test, or use the GDB server.

**GPIB/DLP command reference + USTATE memory dump (2026-07-26).** `cmd/cmdref` extracts every parser command from the ROM (**802 mnemonics**; ~323 documented, ~299 `__`-prefixed DLP-internal, ~180 undocumented service/commissioning), resolves each handler (master table `0xC4+slot*6` / secondary DLP table `0x71E02`), auto-classifies it (DLP-source trampoline / constant stub / native), and merges a deep-RE behavior overlay → [docs/COMMAND_REFERENCE.md](docs/COMMAND_REFERENCE.md) + `docs/command_reference.json` (regenerate: `go run ./cmd/cmdref`). Behavior notes live in `docs/command_notes.json` (794 notes, 623 verified — 45-agent disassembly pass) with **`docs/command_notes_empirical.json` overriding** them (bench-verified on the real 8593E > disassembly inference). **Headline finding: `USTATE?` dumps user memory (downloaded DLPs, variables, saved traces) over GPIB as an HP `#A` block (bench: `#A`+~5244 B)** — `USTATE` is a DLP array variable (special-token class `type=0xc0`, array ID 12, beside the trace arrays `TRA=7..TRD=10`, shared handler slot `0x3F`), so it is read/write and the block should re-send to **restore**. There is **no arbitrary memory peek/poke** (the 8563's `ZRDWR` has no 859x equivalent; `MRD`/`MBRD`/`BRD` are Marker/Band reads, `OUTDAC` is a window-manager marker macro). Deep-RE cross-confirms hardware facts (A7-bus DACs `0xFFF700+2*idx` via `ACTDEF`/`ADCPBKT`; SCI ADC ports `0xFFF5FC/5FE` via `ADCSETUP`/`ADCXFR`). Read-only bench probe: [pkg/859x/probe859x.py](pkg/859x/probe859x.py); analysis: [pkg/859x/UNDOCUMENTED_COMMANDS.md](pkg/859x/UNDOCUMENTED_COMMANDS.md), [pkg/859x/GPIB_MEMORY_ACCESS.md](pkg/859x/GPIB_MEMORY_ACCESS.md).

**Operating loop is C; DLP runtime is its dominant tenant.** `fcn.18568` is the C-coded operating loop (entered via `slot 0x148`/post-boot fall-through; `bra.w fcn.18568` at PC 0x18A88 closes the loop). Inside each iteration it calls `slot 0x72A → fcn.34EE8` (the DLP interpreter step) twice — once on the foreground ring at `0xFFA61C`, once on the alt queue at `0xFFBBA6`. The 310 `jsr fcn.00000d18` (DLP scheduler) call sites are ALL in PC range `0x5FBEA..0x71676` (the DLP runtime + DLP source region); no C code outside that region schedules DLP. Public HP-IB commands resolve to direct C handlers (e.g. `MEASOFF → 0x3EC9A`); the 298 `__`-prefixed DLP-internal commands resolve to 16-byte trampolines (e.g. `__GTMNK → 0x614C6`) that load a ROM source pointer and call the scheduler. Full chain: [docs/DLP_RUNTIME.md](docs/DLP_RUNTIME.md). Forcing the loop with `Machine.DriveOperatingTick` never reached the key-flag clear or the parser call; natural runs do. History: [docs/DRIVETICK_BLOCKER.md](docs/DRIVETICK_BLOCKER.md).

**★ 2026-05-31 — the operating-loop freeze is CRACKED; the firmware now runs.** The 8593-strap analog-poll freeze (the `0x9A` poll above) is RESOLVED by the [analogbus.go](pkg/emu/device/analogbus.go) conversion model — the firmware now REACHES the operating loop. The new (and final) blocker was identified and solved: `fcn.18568` idle-waits in a loop at **ROM 0x188b6** that exits only when **`0xFFF300` bit 11 (sweep-complete)** is set (or a DLP/key queue has work). We modelled bit 12 (sweep-ready) but never bit 11, so the firmware idled forever. Asserting bit 11 un-sticks it → work path `0x18910` → continuous-sweep handler **`0x18a8c`** (re-arms via `bf34`/`f716`/`f70a`, processes via `fcn.171f6`, ACKs by writing `f300` at `0x1892A`). **State of the trace path** (M2): the **analog model is complete** ([pkg/emu/device/sweepengine.go](pkg/emu/device/sweepengine.go) wires `SpectrumModel`/`Detector`/`FrequencyModel` into the `0xFFF200` video-ADC — faithful, tunable, CAL peak + noise; `cmd/tracedemo` renders it on the UI). With the `f300` bit-11 sweep-clock, the **sweep cycle runs** (buffer fills → `fcn.171f6` processes → re-arm) and the **trace buffer at `0x2FD508` holds the correct spectrum** (12-bit readings; the 300 MHz CAL signal reads −20 dBm, locked by `TestQuasiPeakOption` and `TestNarrowBandwidthOption`). **The trace also PAINTS (corrected 2026-07-15)**: the C path does it (`fcn.cfbe` fills the display array, `fcn.c7ac`/`c992` draws the polyline), not the `__GTTDRW` DLP command, which earlier notes blamed. Locked by `TestNaturalTracePaints`. Do not use `EnterContinuousSpectrum` to "unlock" it: that forced path resets the amplitude scale and flattens the trace. Full trail: [docs/DRIVETICK_BLOCKER.md](docs/DRIVETICK_BLOCKER.md), [docs/TRACE_DISPLAY_PATH.md](docs/TRACE_DISPLAY_PATH.md). Tools: `cmd/rendertrace` (call-tree tracer via `CPU.RunUntil`), `cmd/gdbserver` (GDB remote stub — see below).

**★ 2026-06-04 — the sweep injection is now FAITHFUL; CAL DISP (and menus) no longer get wiped.** The GUI force-drove `DriveOneSweepChunk()` every frame, so `driveSweepCycle` injected phantom IRQ1/IRQ6 unconditionally (gated only on the `bf34` capture vector, which stays armed in cal mode). In CAL DISP mode that dragged the firmware through its sweep-redraw path — an **SCLR storm** that cleared the graph and wiped the cal table one frame after it drew (the cal display "appeared then was immediately replaced"). **Root cause** (proven headlessly): with the forced sweep off, the firmware paints the full cal table and holds it; with it on, SCLR jumps 8× and the table is erased. **Rewritten 2026-12-27:** the sweep hardware's own signals now decide this, so the program-counter guard is gone ([sweepcontrol.go](pkg/emu/device/sweepcontrol.go)). The firmware writes run (`0xFFF300` bit 3), waits for triggered (bit 11), then selects the IRQ6 handler, restarts the reading timer and enables the interrupt (`0xFFF200` bit 13). IRQ6 follows each period of the timer at `0xFFF001` (7.3728 MHz) while that bit is set, so **every sweep takes the time it is set to**. Tests: `TestSweepsTakeTheirTime`, `TestCalDispStays`. The marker counter (`MKFC ON`) and `CAL FREQ` work (`TestMarkerCounter`, `TestCalFreq`); the steps of `CAL FREQ` are in [docs/A7_ANALOG_IO_BUS.md](docs/A7_ANALOG_IO_BUS.md). CAL OUT with its harmonics and the LO feedthrough at 0 Hz are always in the spectrum, so to find the calibrator in a test, start the span above 0 Hz.

**Option cards (2026-12-26).** The memory card, tracking generator, fast ADC, TV trigger, quasi-peak, time gate and narrow-bandwidth cards read as fitted and are modelled in [pkg/emu/device/](pkg/emu/device/), one file each, as fields of `HP8593AMMIO`. Registers and limits: [docs/HARDWARE.md](docs/HARDWARE.md) §6.7. Do not mark them absent. Tests: `optioncards_test.go` in `pkg/emu/device` and `pkg/emu/machine`.

**Annunciators + POST self-test (cracked).** The boot `FAIL: DF0F` is the power-on self-test result `NOT(0xFFF612):NOT(0xFFF610)` — A16 PASS-bit latches; 15/16 bits cleared with faithful HW models (POST-bypass strap `f614/f616`, `f700↔f780` loopback, `0x320000` write-address latch). The status annunciators (REF UNLOCK=A9 ref-lock, ADC-GND/2V FAIL=preset ADC reference out of range, ADC-TIME FAIL=preset sweep overran its timeout (ROM `0x17484`), OVEN COLD=oven timer) are a SEPARATE aggregation path (`fcn.11B9A` packs hardware-status flags `0xFFB1E0/B1F0/B1F6/B1F8/B1FA` into display words); verified code map (names: table `[0xFF9566]`; OVEN COLD=0x1B, REF UNLOCK=0x2B, SMPLR UNLCK=0x2F, ADC-TIME=0x18, FREQ UNCAL=0x1E; REF UNLOCK and SMPLR UNLCK come from A7 register 7 bits 0 and 1, and OVEN COLD is a 5-minute timer, correct on a cold start) and add/remove API (`fcn.e7f0`/`fcn.e87e`). They clear by modelling each subsystem's status good during boot. Full RE: [docs/POST_SELFTEST.md](docs/POST_SELFTEST.md). Tools: `cmd/failcode`, `cmd/post`.

**GDB remote debugger + `CPU.RunUntil`.** [pkg/emu/gdb](pkg/emu/gdb) + `cmd/gdbserver` expose the running emulator as a GDB remote target (registers, memory, breakpoints, single-step, read/write/access WATCHPOINTS via the bus `OnRead`/`OnWrite` hooks). Drive with `gdb -ex 'set architecture m68k' -ex 'target remote :3333'` (gef/pwndbg) or `rizin -a m68k -b 32 -d gdb://localhost:3333` (installed; register-role mapping is i386-centric). `CPU.RunUntil(cycles, stopPC)` (Musashi instruction-hook + `m68k_end_timeslice`) stops exactly at a target PC — the basis for `cmd/rendertrace`'s shadow-stack call-tree tracer that walks table-dispatched code the A6 chain can't. See [docs/DEBUGGING.md](docs/DEBUGGING.md).

**Full disassembly + analysis** ([docs/rom.asm](docs/rom.asm), [docs/rom_analysis.md](docs/rom_analysis.md)): made with `make rom-asm` (~2.5 min, needs rizin). **rizin 0.8.2 has a bug:** it drops the top byte of 32-bit immediates (`0x2d40fffc` prints as `0x40fffc`), so a fresh run is worse than the committed file; compare with git before keeping one. The committed listing came from the corrupt Opt-027 dump; on 2026-12-26 `0x700FD–0x71FFE` and the cross-references it affects were replaced from plain Rev L, with those immediates restored. Every byte in it now matches the ROM. The listing is a whole-ROM linear disasm (`pD`), analysis-annotated. rizin's m68k entry-point/xref recovery is reliable (vector tables, the `0x200` dispatch/"syscall" jump table); its **function-boundary detection is not** (jump-table tail-call chaining inflates sizes). rom_analysis.md has the memory map, vector/TRAP/dispatch tables, main-loop structure, and per-subsystem entry points.

**Firmware facts (Rev L):**
- Reset vector (image offset 0): SP = `0x00FF948A`, PC = `0x00001B34`
- Memory map: ROM `0x000000–0x0FFFFF`; CalNVRAM `0x200000–0x20FFFF`; RAM `~0xFF0000–0xFFEFFF`; MMIO `0xFFF000–0xFFFFFF`
- Source files: load via `romloader.LoadDir("hp8593a_eeproms")` which parses the four `*.HEX` files. Never load the legacy `legacy_17.12.90/rom.bin` or any other generated artefact as authoritative.

### Generated vs. source artifacts

In `hp8593a_eeproms/`:
- **Source** (Rev L): the four `*.HEX` files (`U6/U7/U23/U24-98-06-15.HEX`).
- **Source** (PALs): `PAL_8590-80094.zip`, `PAL_8590-80159.zip` (memory-decode PAL — keep, this is what told us 0x200000 = CalNVRAM).
- **Source** (firmware archive): `Firmwares/` — the full set of revision .rar archives + extracted HEX files for Rev C/H/J/K/L (incl. Opt-027) + 08590-90324_Firmware Note.pdf.
- **Archive** (legacy 17.12.90): `legacy_17.12.90/` — the four pre-Rev-A `*top*.bin` chip dumps plus their generated `rom.bin`/`rom.hex`/`rom_dump.hex`. No code path loads these.

The reference disassembly lives at [docs/rom.asm](docs/rom.asm) (regenerated from the gold image via rizin — see the "Full disassembly + analysis" note above), with the structural writeup in [docs/rom_analysis.md](docs/rom_analysis.md). Both currently carry a "stale 17.12.90 PCs" banner pending re-derivation against Rev L.

### Real instrument (bench) — [pkg/859x/](pkg/859x/)

Ground-truth work on the actual **HP 8593E** (serial 155, firmware REV 940822, HP-IB address 7) over GPIB. **Status page + handoff: [pkg/859x/BENCH_STATUS.md](pkg/859x/BENCH_STATUS.md)** — read it before touching the instrument. Not part of the Go build.

- **Captured and versioned** in [pkg/859x/bench/data/](pkg/859x/bench/data/): the 446-value `CAL DUMP` correction-factor backup (three byte-identical reads, decoded in `data/cal/cal_constants_decoded.json`) and the full 2026-07-26 read-only sweep including **`27_diag_USTATE.txt` — the `USTATE?` user-memory block** (`#A`, length `0x147C`, 5244 B payload) that is the bench proof behind the memory-dump finding.
- **Two gotchas, each of which cost a session.** (1) The NI GPIB-USB-HS adapter comes up **not Controller-In-Charge** — it never asserts IFC, so *every* address 1–30 fails (`VI_ERROR_BERR` on Windows, `ENOL` on Linux), which misreads as "wrong address"; fix with `SendIFC(0)` / `ibrsc(1)`+`ibsic()` once per replug or power-cycle. (2) **The firmware silently ignores unknown commands** — `ERR?` stays `0,0,0,0` and the reply is whatever number is on the parser's value stack, so a plausible numeric answer proves nothing. Always interleave the impossible control command `ZQZXNOTACMD?`; both probe scripts do this automatically. This is *why* `docs/command_notes_empirical.json` overrides the disassembly notes.
- **Read-only by construction.** Never send `CAL INIT`/`CAL STORE`/`CAL FETCH`/`FACTSET`/`INIT FLAT`/`STORE FLATNESS`/`SET ATTN ERROR`; the scripts refuse them by denylist, and `CAL INIT` additionally needs CF = −37 Hz to arm, so leaving centre frequency alone keeps the destructive reinitialise blocked.
- **Reading the trace:** [pkg/859x/trace859x.py](pkg/859x/trace859x.py) saves the trace on screen as CSV, JSON and PNG, from the real unit (NI-VISA, linux-gpib, Prologix/AR488) or the emulator. How-to: [pkg/859x/TRACE_CAPTURE.md](pkg/859x/TRACE_CAPTURE.md). The emulator's HP-IB is served as a Prologix adapter by [pkg/emu/prologix](pkg/emu/prologix/prologix.go), so any Prologix program can drive it (`cmd/gpibserver`, or `make gui GPIB=127.0.0.1:1234`).
- **Browser interface:** `cmd/saweb` ([docs/WEB_UI.md](docs/WEB_UI.md)) controls the analyzer and shows, records and measures its trace. [pkg/gpib](pkg/gpib/gpib.go) is the connection (Prologix/AR488, VISA on Windows), [pkg/analyzer](pkg/analyzer/analyzer.go) the driver, [pkg/saweb](pkg/saweb/engine.go) the server and [ui/](ui/) the page (SvelteKit, Bun). **Every message passes the allowed list in [commands.go](pkg/analyzer/commands.go); keep it that way, and never add a calibration or storage command.** A device clear also presets the instrument (the firmware does this), so it is a last resort and the driver puts the settings back. `ui/build` is not in git: run `make ui-build` before `go build ./cmd/saweb`. It has not yet run on the real 8593E.
- **Scripts:** [pkg/859x/probe859x.py](pkg/859x/probe859x.py) (pyvisa read-only sweep, Windows/NI path — the one that produced the captures), [pkg/859x/gpibprobe_linux.py](pkg/859x/gpibprobe_linux.py) (drives `libgpib.so.0` through ctypes — needs only python3, for the Linux bench host which has no pyvisa/gpib bindings), [pkg/859x/bench/probe_cmd.py](pkg/859x/bench/probe_cmd.py) (is-this-command-real tester with the fake-command control).
- **`dump859x.py`/`dump.py` are dead ends, kept for their echo-guard only**: their `ZSETADDR`/`ZRDWR?` premise is an 8563 command with **no 859x equivalent** — this unit has no arbitrary memory peek. The real backup path is `CAL DUMP` + `USTATE?`; see [pkg/859x/GPIB_MEMORY_ACCESS.md](pkg/859x/GPIB_MEMORY_ACCESS.md).
- **Linux bench host (`yoda`) is not yet usable end-to-end.** The historical `0x15`/`-110` attach failure is **gone** (clean attach on linux-gpib 4.3.7 / kernel 6.8) and addressing works once IFC is pulsed, but `ibwrt` fails with `EDVR` from `ni_usb_gpib.c:816 NIUSB_ADDRESSING_ERROR` — the adapter firmware itself rejects the write, and the code is byte-identical to torvalds/master so a newer kernel cannot fix it. Remaining path is a USBPcap trace of NI-VISA's *write/addressing* sequence on Windows: [pkg/859x/LINUX_GPIB_NI_HS.md](pkg/859x/LINUX_GPIB_NI_HS.md), [pkg/859x/bench/LINUX_RESULTS.md](pkg/859x/bench/LINUX_RESULTS.md).
