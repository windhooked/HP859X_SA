# Measure-mode / trace-draw blocker — session handoff (2026-06-05)

> **Note, 2026-12-27:** command routines given below, such as `MEASOFF → 0x3EC9A`, and the "secondary table" at
> `0x71E02` are wrong. That is also why the `MEASOFF` routine was "never called". See
> [COMMAND_REFERENCE.md](COMMAND_REFERENCE.md).

> **Removed tools and tests:** some `cmd/` tools and `Test…Diag` probes named below were
> deleted on 2026-12-26. They are in git at `0c478d2`; see [cmd/README.md](../cmd/README.md#removed-tools).

> ## ★★★★★★ RESOLVED / CORRECTED (2026-07-15) — THE TRACE DRAWS IN THE NATURAL BOOT
>
> **The spectrum trace paints correctly with no forced state.** A sweep-driven
> boot (`BootToOperatingWithSweep`) already draws a real, amplitude-correct
> spectrum: the firmware's amplitude-scale setup `fcn.80a0` runs during boot and
> computes a valid scale (`b1c2=0x5cc0`, `b1c5=0x6` — NOT the sentinel), the
> measurement processor `fcn.cfbe` fills the display trace array `[0x9546]`
> (401/403 nonzero) from the swept capture buffer, and `fcn.c7ac`/`c992` draws
> the 401-point polyline, continuously redrawn (~1970 lines/16M cycles). Locked
> by `TestNaturalTracePaints`; rendered to `screens/trace_natural.png` (noise
> floor + amplitude-correct CAL peaks).
>
> **What was wrong:** the whole "★★★★★ amplitude residual" analysis below, and
> the `Machine.EnterContinuousSpectrum` "Gate-1 unlock", were an **artifact of a
> FORCED state**. `EnterContinuousSpectrum` dispatches CONTS + forces measure-mode
> `0x31` from the natural power-up state; that mode-change RESETS the amplitude
> scale to the degenerate sentinel (`0x7FFF/0x7F`) and ZEROES the display array →
> the flat Y=0 trace I then spent a session characterizing. Decisive A/B: natural
> boot `b1c2=0x5cc0` → after `EnterContinuousSpectrum` `b1c2=0x7FFF`, array 0/403.
> The GUI's post-boot `EnterContinuousSpectrum` one-shot (which broke its own
> trace) is REMOVED; `TestSpectrumModeDiag`/`TestTraceVisibleDiag` (which asserted
> the forced/broken state) are removed; `EnterContinuousSpectrum` carries a footgun
> warning and survives only as a CONTS-dispatch demo (`TestCONTSDispatchDiag`).
>
> **Still valid RE below:** the trace PIPELINE decode (capture→cfbe→display
> array→c7ac/c992 draw; the `0xd364` scale `(cap−d3)*b1c2<<b1c5`; the buffers
> `0x2FD508` capture vs `[0x9546]` display) is correct — it's how the natural
> trace works. Only the "residual"/"forced-unlock" framing was the artifact.
> **Lesson (again): re-baseline the NATURAL path before characterizing a
> "residual" measured through a forced/synthetic entry.**

> ## ★★★★★ EVENT→ACTION DISPATCH — the softkey/menu residual, fully decoded (2026-07-16)
>
> The convergent interactivity residual (why menu/softkey keys are RECEIVED but
> their ACTION never completes) is now decoded end-to-end and PC-cited. It is the
> **same root as the CONTS softkey** and is NOT a menu-system bug — the menu-install
> mechanism works in isolation. Do **not** force it (that repeats the
> `EnterContinuousSpectrum` half-mock mistake); the faithful fix is the **direct-C
> command dispatch**.
>
> **The chain (F9 = MKR menu key, verified):**
> 1. `fcn.57278` (AT decoder) → event `0x7533` → `fcn.56a6a` (@0x56a6a). F-keys
>    take the `≥0x3a` arm → `jsr 0xcc4` = **KEY builder `fcn.34746`** (@0x34760,
>    seed bytes spell `"KEYEXC"`) → emits the parser command **`KEYEXC 30003;`**
>    (30003 = 0x7533). (Softkeys/chars go via `0xcac` = `fcn.3480a`, seed `"SFPKEY"`.)
> 2. `KEYEXC`/`SFPKEY` are **direct-C commands** — parser-name entries
>    `KEYEXC`@0x7e1d2 `01 80 01 ea`, `SFPKEY`@0x7ef04 `01 80 01 7a`; the `0x80`
>    byte is the direct-C flag (same form as `MEASOFF`@0x7d650 `20 00 80 05 67`
>    and `CONTS`@0x7def0 `00 00 74 10`). This is the dispatch class the trace-draw
>    handoff already root-caused as broken.
> 3. The handler writes a **class-0** command word `0x0007` to `b1e4` (writer
>    `fcn.11750`@0x11798). The fork `fcn.12b10`@0x12d7c-80 splits on the HIGH byte:
>    `andi.w #0xff00,d6; beq 0x12dd6`. **Class 0 → data-entry path** (`0x12dd6` →
>    active-function table `0x1344c` index 6) — a dead end. Class ≠ 0 → class
>    dispatcher `fcn.12288` (@0x12296; case 0x27 = CONTS). **Neither branch calls
>    the menu system**, so the menu is never installed. (F10→0x08, F11→0x05, all
>    class-0.) Locked by `TestMenuDispatchDiag`.
>
> **The menu-install mechanism (SEPARATE, and it WORKS):** a menu is installed by
> `fcn.5a918(idx)`@0x5a918 — sets state base `0xFF9562 = *(0xFF957C+idx*4)`, active
> vtable `0xFF9566 = 0xFF9594+idx*0xE0`, active index `0x956a`. Reached only via
> **SHOW_MENU `fcn.5ada4` = trampoline `0xc40`** → `fcn.5aa1c` → `fcn.5a918`,
> driven by the **softkey/menu state machine `fcn.51982`** (live callers
> 0x5284e/0x528b2: `move.w <idx>,d0; jsr 0xc40; move.w d0,0x956a`). It is
> **orthogonal to the b1e4 class word** — there is no "menu class" in `fcn.12288`.
> Proven working in isolation by `TestShowMenuDiag`: calling `0xc40` directly
> changes `0x956a` (and `0x9566` for idx≥4). **But the on-screen softkey labels
> still don't repaint** — the label REDRAW (`fcn.e7a2`, gated on `b071` bit 0)
> doesn't fire, so a direct SHOW_MENU switches the menu in RAM but not on the CRT.
>
> **The minimal missing link (two gated hops, same direct-C root):**
> (a) the event→SHOW_MENU binding — `KEYEXC 30003` produces a bare class-0 word
> instead of reaching `jsr 0xc40`; and (b) the `b071.0`-gated label redraw.
> Both trace to the direct-C dispatch not driving the action. Faithfully closing it
> = fixing the direct-C command path (deep RE), NOT forcing SHOW_MENU + the redraw.
> Full agent decode + citations: this session's task output; KEYBOARD_MAP.md §"How
> an event reaches a function" / verification status.
>
> ### DYNAMIC CONFIRMATION (2026-07-16) — direct-C handlers resolve but never fire
>
> The static claim above is now confirmed live, past the >1B-cycle exec trap, with
> a working positive control. Delivering commands through the PROVEN typed path
> (`TestSendCONTSDiag` / `TestKeyExcTypedDiag`: F8 → AT scancodes → Enter → drive
> ~1.2-1.5B cyc), watching the full dispatch chain `parser 0x58c2e → resolve
> 0x320fe → secTable 0x71D76 → dlpSched 0x349b6 → handler`:
>
> | command | type | parser | resolve | action fired? |
> |---|---|---|---|---|
> | `CAL DISP;` | DLP-source | ✔ 1220 | ✔ 10411 | **YES** (`calExec`=true) |
> | `MEASOFF;` | direct-C (0x80) | ✔ 1111 | ✔ 4546 | no (handler 0x3ec9a 0×; PC unverified) |
> | `KEYEXC 30003;` | direct-C (0x80) | ✔ 1647 | ✔ 4002 | **no** (SHOW_MENU/fcn.5a918 0×, menu 0x956a unchanged) |
>
> **Conclusion:** these commands reach the parser AND resolve (the name IS
> recognized) but their handler action never fires; DLP-source commands (CAL DISP)
> run end-to-end. `fcn.12288`/`fcn.12b10` are NOT on the typed path — that fork is
> the FRONT-PANEL key path only.
>
> ### CORRECTION + VERIFIED MECHANISM (2026-07-17) — it is NOT a "0x80 flag"
>
> The "0x80 = direct-C flag" framing above (and in commit e3150f1) is **wrong** and
> is retracted. Verified against the ROM (`base=0x71D76`, all longwords checked):
> CAL (`01 80 00 5f`), KEYEXC (`01 80 01 ea`), SFPKEY (`01 80 01 7a`) **and** MEASOFF
> (`00 80 05 67`) ALL carry the 0x80 byte; only CONTS (`00 00 74 10`) lacks it. So
> 0x80 does not discriminate. **CAL DISP is CAL + the DISP keyword — there is no
> single "CAL DISP" record.**
>
> The real dispatch (sole site, NO flag test): the DLP-interpreter step `jsr (a1)`
> at **0x34C94**, `a1 = table[token]`, `table = 0x71D76`. Command records are
> `<name><descriptor>`; the descriptor's token `descTok` routes in TWO regions:
> - `descTok < 0x47D` → **direct** index `table[descTok]`. CAL `0x5f`→`0x2D448`
>   (real C fn); KEYEXC `0x1ea`→`0x68D60`; SFPKEY `0x17a`→`0x623E0`. KEYEXC's
>   `0x68D60` is a 16-byte trampoline (`link; move.w #0x73,-(a7); lea 0x68cec(pc),a0;
>   jsr 0xd18` → scheduler slot 0xd18→**0x349B6**) that pushes a DLP source.
> - `descTok in 0x47D..0x6E9` → **extended**, translated `table[descTok−0x45A]`
>   (equivalently the 0x71E02 secondary window). MEASOFF `0x567`→`table[0x10D]`=
>   **0x3EC9A** (verified real handler — 0x3ec9a is CONFIRMED, not "unverified").
>
> **The verified residual (refined):** the command's OWN action token is never
> emitted into the interpreter stream that 0x34C94 services. Live token dispatches
> at 0x34C94 are IDENTICAL background DLP work (0x7C,0x91,0x96,0x99,0x9A) across CAL
> DISP / MEASOFF / KEYEXC; **KEYEXC's token 0x1ea NEVER dispatches**, and MEASOFF's
> 0x10D never dispatches — yet CAL DISP's effect fires. So the break is UPSTREAM of
> the dispatcher: the compile/emit step that turns a resolved command into a runnable
> token+source (and applies the −0x45A translation for extended tokens) isn't
> producing the direct/front-panel command's token onto a serviced ring.
>
> **Two precise open targets (agent-flagged, not yet closed):** (1) the exact
> compile/emit branch — a bounds compare against the RAM command-table base
> **0xFFBB54** + size **0xFFA478** (set at ROM 0x33AE/0x33BC), not a literal 0x47D;
> (2) which ring the emitted source targets — operating loop services foreground
> **0xFFA61C** and alt **0xFFBBA6** (slot 0x72a at 0x18A68/0x18A80). Proposed probe:
> GDB break at 0x34C94 + read-watch 0x71E02–0x727CA (translate window) + address-error
> handler 0x3B16, feed CAL DISP then MEASOFF, and see whether MEASOFF's translate is
> attempted / a raw 0x567 reaches the dispatcher (odd addr → 0x3B16 recovery).

Single entry point for the next session on the trace-draw blocker. The deep detail
lives in the docs linked below; this is the bridge so a fresh session doesn't
re-derive — or re-try the ruled-out angles.

## TASK

Make the virtual HP 8593A draw the spectrum trace — crack the operating-loop /
measure-mode blocker so the firmware enters continuous-sweep spectrum **MEASURE**
mode (the trace + graticule then self-sustain). This is the documented multi-session
subsystem.

**DONE WHEN:** the trace-draw DLP command `__GTTDRW` (@0x65986) actually executes —
i.e. the DLP scheduler `fcn.d18` (which is `0×` during the sweep today) fires during
a sweep and a trace line lands in the framebuffer. That is the single end-to-end
success signal; everything below is in service of reaching it FAITHFULLY (no forced
cells).

## ★★★ ROOT, rigorously traced (2026-06-06) — it's CONTS, and CONTS is blocked by direct-C dispatch

A single-decision backward trace (the right method — see the meta-note in chat) converged:

1. **The boot-sweep arm gate is CONTS, NOT `b0ec`.** Read `fcn.8f04` (the sweep-point/arm
   function) instruction-by-instruction. The boot sweep is **58 ms (slow, ≥ 0x4E20=20 ms)** so it
   takes the slow path, whose arm decision is **`0x8f5a: btst #3,b0a1; beq 0x92b2`** → if CONTS
   (`b0a1` bit3) is clear, `0x92b2` writes `a9a0=-1` (disable). The `cmpi #0x31,b0ec` checks only
   affect sweep-TIME LIMITS (`0x8f22`–`0x8f48`), not the arm. So the long `b0ec→0x31` hunt was a
   RED HERRING; `b0ec` (config `0x1A`/`0x01`, never a spectrum mode) is not the arm gate. (`b0ec`
   write timeline: `TestModeTraceDiag`; mode setter `fcn.21c96` is a pure clamp `fcn.7978`, so
   `b0ec`=whatever caller passes — and no caller passes a spectrum mode at boot anyway.)
2. **CONTS (`b0a1` bit3) is set ONLY by `fcn.5f968`** (proven: 0 other writers all boot,
   `TestB0A1WritersDiag`).
3. **`fcn.5f968` is a DIRECT-C command handler that never fires** — same as typed `CONTS`/`MEASOFF`
   (`TestSendCONTSDiag`): direct-C command dispatch doesn't invoke the handler PC, while DLP-source
   commands (CAL DISP) run.

⇒ **ONE root, two symptoms:** the broken direct-C command dispatch swallows BOTH typed `CONTS` AND
the power-up CONTS that should set continuous sweep → arm the slow boot sweep → (then the
measure-mode DLP schedules `__GTTDRW`). Forcing `b0a1` bit3 arms `a9a0` (252) but draws only +570
vectors — CONTS is the FIRST gate, not the whole chain, but it is the blocking one.

**Next drill (in progress): WHY the parser never calls a resolved direct-C handler PC.** The bus
parser `fcn.58c2e` branches on the HP-IB addressing gate (`0x58c98`: `btst #13,bc64`; `0x58ca2`:
`b1ee`==`0x60/0x61`; `0x58cba`: `b1e4`==`0x34`) — addressed-as-talker ⇒ output path, else ⇒ command
dispatch (`fcn.56d1a`/`fcn.567e0`); the ASCII command executor is deeper (`fcn.580b4`↓). Differential
trace CAL DISP (works) vs CONTS (doesn't) through this to find the first divergence.

### DIFFERENTIAL RESULT (2026-06-06) — divergence pinned to command-ACTION generation

CAL DISP vs CONTS through the dispatch (`TestSendCONTSDiag` env `ATCMD`, milestone+token capture):
- **Both reach every dispatch function identically** (`fcn.58c2e`, `fcn.320fe`, the `0x71D76`
  dispatch table, the DLP interpreter token dispatch at **`0x34C94`** = `jsr (a1)`,
  `a1=table[token]`). So it's NOT control-flow divergence at the function level.
- At `0x34C94` each DLP source dispatches its tokens. Diff of token→handler:
  - CAL DISP: unique **token `0x1B` → handler `0x492EA`** (its action; leads to the cal-label read).
  - CONTS: **NO command-specific token** — only the shared background tokens
    (`0x7C/0x91/0x96/0x99/0x9A`). Its action is never generated.
- Both commands DO resolve (both in the parser-name table `0x7D500`): `CONTS` @`0x7def0`
  (`30 07 "CONTS \0"` + handler-bytes `00 00 74 10 05`); working direct-C `MEASOFF` @`0x7d64e`
  (`30 07 "MEASOFF"` + `20 00 80 05 67` → slot `0x567`, the **`0x80` = direct-C flag**). CONTS's
  handler-bytes **lack the `0x80` direct-C flag** that MEASOFF/EDITDLP (`80 01 41`) carry.

⇒ **Root locus (pinned): command-ACTION generation** — translating a resolved command's
handler-bytes into an executed dispatch token. CONTS resolves but its handler-byte form yields no
action token, so nothing is dispatched (hence `fcn.5f968` 0×).

### ★ REFRAME (2026-06-06) — CONTS is a SOFTKEY/state command (type 0x10), not a typed command

`cmd/jumptable` decodes the parser-table handler-bytes. Of 410 commands, **395 use the slot form**
(`TYPE SlotHi SlotLo`, e.g. `MEASOFF (80 05 67) → slot 0x721AA → jmp 0x03EC9A`) and only **15 are
non-slot**. CONTS/SNGLS are non-slot with the form **`00 00 7X 10`** (CONTS=`00 00 74 10`,
SNGLS=`00 00 75 10`, MKFC=`01 00 7D 10`) — the trailing **`10`** is the catalog's "**softkey
position/state ID**" handler type (ROM_DATA_CATALOG.md). So CONTS is a **type-0x10 softkey/state
command** (ID `0x74`) — on the real panel the **SWEEP→CONT softkey**. That is why typing CONTS
RESOLVES it but never dispatches the action: type-0x10 commands go through the **softkey/menu-state**
mechanism, not the typed-command slot dispatch.

**Implication for the trace:** the power-up CONTS (continuous sweep, the real-instrument default)
is set by the **menu/softkey DEFAULT STATE** selecting CONT — i.e. via the boot-menu loader
([[boot-menu-loader]]: `fcn.358C → fcn.5ACB2 → fcn.5AA88`, per-menu vtable `0xFF9594+menu*0xE0`) /
softkey-ID-`0x74` dispatch → (eventually) `fcn.12288` case `0x126d8` → `fcn.5f968` → `b0a1` bit3.
None of that runs at our boot. **Next:** RE how a type-0x10 softkey/state ID is dispatched (the
softkey/menu state machine, ID `0x74`→CONTS), and why the power-up menu default doesn't select CONT
→ set `b0a1` bit3. (Open: MEASOFF is a SLOT command yet also didn't dispatch when typed — so the
typed-command immediate dispatch may ALSO be incomplete; verify separately.)
Probe: `TestSendCONTSDiag` (env `ATCMD`, dispatch-milestone + `0x34C94` token capture); `cmd/jumptable`.

**UPDATE (2026-07-12, en route to the A7 map):** `fcn.12288` is now fully decoded — it is the
**typed-command CLASS dispatcher**: `d0 = cmdword; lsr #8; subi #0xd` → 33-case signed-offset table
at ROM `0x12754` (bounds `word@base-6 = 0x21`, dispatch helper `fcn.6862` pops the return addr
`0x1279c` as table base). Case index 26 (class `0x27`) = `0x126d4/0x126d8: move.w -0x8(a6),d0;
jsr fcn.550` → slot `0x550 = jmp 0x5f968` = CONTS. **The service softkey IDs (0x99–0xB1, menu
template ROM `0x7cc30`) can NOT enter this dispatcher as-is** — their class `(ID>>8)=0` is below
the table floor `0xd`; the `10 NN 00 00` menu-record trailer binds ID→display-label only (via
`fcn.E7A2`, RAM `0xFF9914+`). The ID→action binding is produced upstream by the softkey key-event
emit layer — the same machinery as the Gate-2 front-panel keystone. At boot the dispatcher runs
exactly once, class `0x12` (code `0x12D6`).

### ★★★ 2026-07-12 — the DISPATCH SPINE is cracked; legitimate CONTS dispatch VERIFIED in-emulator

Full decode (softkey-dispatch RE agent + verified):

1. **The spine:** operating loop `fcn.18348` drains the command-source ring (`bb96`/`bb98`
   head/tail) → dequeue+parse (`fcn.427c`→`fcn.1a6e2`) → builds a 0xE-byte record at `0xbb82`:
   `record[0..7] = (0xb03e)` context longs, `record+8 = 0xb1e4` (**the command WORD**, writer
   `fcn.11750 @0x11798`, ~14 call sites), `record+0xa = 0xb1fe` — gated on **`b1e0 < 0`**
   (command-pending) → `jsr fcn.12b10 @0x183b6`. `fcn.12b10` (sole caller of `fcn.12288`,
   @`0x12dce`): **class byte == 0 → the class-0 data-entry path (`0x12dd6`→`0x1344c`), class ≠ 0 →
   `fcn.12288`** with the record word pushed and `movem.l record,d0-d1`.
2. **Typed CONTS is a NO-OP by design:** its parser form `00 00 74 10` yields class `0x10` →
   `fcn.12288` index 3 → jump-table entry `0x1278e = 0x0000` → the `0x1279c` unlk. The differential
   result ("CONTS resolves but no action token") is root-caused: **the class-0x10 slot is
   intentionally empty**; the CONTS *action* exists only as **class 0x27**.
3. **Handler semantics:** `fcn.5f968(d0)` — arg = record[0..1] (incoming d0 HIGH word); bit0 =
   desired on/off; on state mismatch `bchg #3,b0a1` (@`0x5f980`, the sole CONTS-bit writer) then
   runs the continuous-sweep arm block (b068/b06c checks, b0a2 windows, `fcn.eca2/1ea/178/5d4`).
4. **Menu machinery** (for the emitter hunt): label vtable `0xFF9594+menu*0xE0` (56×4-byte ptrs
   to 16-byte Pascal buffers, built by `fcn.5aa88` from ROM ptr table `0x2611C`); per-menu state
   block ptr `0xFF957C+menu*4`, 6-byte per-slot records `{w0,w2,w4}` with **w4.low = softkey ID**,
   **w4.bit13 = highlight/state**, template cloned from ROM `0x25FD2` (165 words); active menu
   installed via `fcn.5a918` (`0xFF9562` state base / `0xFF9566` vtable); **`b1e4` itself is
   per-menu saved/restored state** (`fcn.5a946 @0x5aa0e`). The default template has NO ID `0x74` —
   the CONT binding appears when the SWEEP menu is built.
5. **★ VERIFIED EXPERIMENT** (`TestCONTSDispatchDiag`, pkg/emu/machine): the minimal legitimate
   dispatch — `push.w #0x2701; d0=0x00010000; d1=0; jsr fcn.12288` (exactly what the SWEEP→CONT
   softkey emit would produce) — **sets CONTS through the firmware's own dispatcher**
   (`b0a1: 0x00→0x08`). No RAM-cell forcing. **However** the sweep-arm counter `a9a0` stays `-1`
   and paints don't increase on resume: post-boot, the arm decision (`fcn.8f04 @0x8f5a
   btst #3,b0a1`) doesn't re-run without a **sweep-restart trigger** — the next link to chase
   (candidates: the `fcn.5f968` post-bchg arm block's bail conditions — `b1e4==3` check,
   `b0a2` window — and whatever re-invokes the sweep-setup path after a mode change).
6. **The remaining unknown (sharpened):** the softkey key-event EMITTER — what writes a
   class-bearing word (`0x27xx`) into `b1e4`/the record for a softkey press, and **where
   front-panel key/RPG events physically enter** (NOT `0xEF40xx` — that is the RTC, see the
   corrected [FRONTPANEL_UC_SCOPE.md](FRONTPANEL_UC_SCOPE.md); not the PPI `0xF000` (init-only);
   not the PIT beyond the AT-keyboard regs). Attack: walk `fcn.11750`'s ~14 callers and the
   ring-producer sites back to their hardware reads.
   **→ RESOLVED 2026-07-14** (both walks executed): all 135 `fcn.11750` callers pass
   constants/RAM (parser + handlers — no hardware); the ONLY operator-input ports in the
   firmware are HP-IB (`F140/F160`) and the **`EF8000/EF8002` keyboard serial channel**,
   both IRQ4-muxed (`b05f.0` route) into the raw ring `0xbc12`. **The front panel speaks
   AT Set-2 on the same line** — instrument keys are the special scan-code block
   `0x69–0x75` + IDs `0x8d00–0x9c00` decoded in `fcn.57278`. There is NO separate
   key/RPG port. Next: map the instrument scan codes (see FRONTPANEL_UC_SCOPE ★★).

### ★★★★ 2026-07-13 — GATE 1 RESOLVED: the sweep-restart trigger found; continuous sweeps run; the firmware DRAWS the trace

**The complete sweep-arm condition** (`fcn.8f04`, all abort edges mapped):

	CONTS (b0a1.3)  AND  ( b068.l|b06c.l == 0   OR   b0ec == 0x31   OR   b0e6 >= 1 )
	[plus trigger-mode windows: fcn.15a→0x5eca2 / fcn.1ea→0x2ffda checks with
	 sweep-time caps 0xc3500 (800 ms) / 0x30d40 (200 ms); arm path 0x90c8 loads
	 a9a0; abort path 0x92b2 writes a9a0 = -1]

- **`b068/b06c` is a PER-BAND ROM CONSTANT** (second float of the 16-byte/band table at
  ROM `0x20af2`, loaded at `0x20c68`; observed {0, 0x10, 0x29}) — legitimately nonzero in
  band 0. So the real instrument arms via the **`0x8fa6` rescue: `b0ec == 0x31` (SPECTRUM
  measure mode)**. The earlier demotion of `b0ec` ("red herring") missed this second check —
  the ORIGINAL b0ec→0x31 theory was right after all, via a different instruction.
- **The mode setter:** `fcn.21c96(d0=mode)` → clamp ≤0x39 → `b0ec=mode`, `b05a=1`
  (mode-changed) — wrapped by `fcn.220a0` = **jump-slot `0x65e`**. The boot's `b0ec=1`
  (CONFIG) comes from the preset init `0x4e01c`.
- **THE UNLOCK RECIPE** (`Machine.EnterContinuousSpectrum`, verified `TestSpectrumModeDiag`):
  (1) CONTS ON via class-0x27 dispatch (`push #0x2701; d0=0x00010000; jsr fcn.12288`);
  (2) spectrum mode via `fcn.220a0(d0=0x31)`. The arm fires INSIDE the mode-set call
  (`b05a=1` handling): **`a9a0 = 0xF4` (244) and HOLDS**; `befa.13` cycles, A5 cycles the
  full buffer, **~58 sweeps per 50M cycles run continuously**, and the firmware **draws the
  trace** (~1700 lines/sweep incl. 401-segment polylines, X∈[0,400]).
- **NEW HW-CONTRACT DISCOVERY — the CPU-POLLED sweep path:** in spectrum mode the firmware
  fills the trace buffer NOT via IRQ6/f200 but by **polling the indirect-ADC result `0x9F`**
  (0xFFF75C/75E bus) from tight loops at **ROM `0x5f880–0x5f910`** (neg-peak `0x5f8b8`,
  pos-peak `0x5f886`, sample `0x5f8e4`; variant selected by `94d8`), `a9a2` samples per
  point, transform **`(adc + 0x200) << 2`** (signed-12-bit video, 0V→0 / 2V→0xFFC display
  units). Our constant `latchedADC` produced the flat-`0xC00` trace; modeled now via the
  `analogBus.videoSample` hook (machine wires the SweepEngine through it, PC-region gated,
  point index paced by `a9a2`; `SweepEngine.ADCAt` uses per-point DETERMINISTIC grass so the
  firmware's draw-erase polyline cycle cancels cleanly). `driveSweepCycle` stands down while
  the polled path owns the sweep (`polledReads` counter) — double-writing mixed units.
- **Sweep-time set path** (the other natural arm trigger): slot `fcn.5d4` = `0x9568`
  (clamps 20 ms–100 s) → `0x9636 bsr fcn.8f04`.
- **Emulator surface:** `Machine.EnterContinuousSpectrum()` + the GUI's post-boot one-shot
  (`spectrumEnterCycles`), locked by `TestSpectrumModeDiag` (b0ec==0x31, CONTS set, a9a0
  armed, buffer ≥350/401 nonzero). Screen effects verified: detector annunciator PEAK→NEG,
  SWP 58.0→58.6 ms recompute, graph SCLR on mode entry.
- **Remaining polish (not gates):** the trace draws INCREMENTALLY (sweeping-pen style), so a
  static snapshot catches a partial phase — live-GUI persistence integrates it; a
  phase-locked render or draw-accumulation view is the follow-up for stills. The IRQ6-path
  units (raw 9-bit) vs polled-path units (<<3) coexist; only one path runs per mode now.

**SHARPENED (2026-07-14, persistence-composite render):** the drawn trace polyline sits at
**Y=0 regardless of the capture values** — the draw reads a **DISPLAY trace array that stays
zeroed**, not the capture buffer at `0x2FD508` (which holds real spectrum data).

### ★★★★★ 2026-07-14 — THE TRACE PIPELINE IS FULLY DECODED AND PROVEN COMPLETE; residual = the amplitude auto-scale

The whole capture→display→draw chain is mapped and **executes with real data** (static agent
+ live watchpoints, cross-verified — the agent's `b0e6≥1` root was DISPROVED live: `b0e6=−15`,
so nothing early-exits):

1. **Two buffers (the crux):** CAPTURE buffer = `[0x9552]` = **`0x2FD508`** (401 words, 401/401
   nonzero, real spectrum). DISPLAY trace arrays = `[0x9546]`/`[0x954a]`/… (base `[0x99f4]`,
   in DLPRAM `0xFC0002`, 403 words each) — **separate**, and **0/403 nonzero** = the flat trace.
2. **Draw:** `fcn.c7ac` (+ helper `fcn.c992` @`0xc996` `move.w (a1)+,d6; muls d1; add d2; swap`,
   and the APLL emitter `fcn.ca5a` @`0xca6e`/`0xca84`) reads Y from the DISPLAY array and emits a
   401-pt APLL polyline (`0x9841`) to the HD63484 **data port `0xFFF5FE`** (AR=0; `0xFFF5FC` is
   just the AR selector — commands ride the data port).
3. **Processor `fcn.cfbe`** (slot `0x568`) DOES run: `0xd364 move.w (a3)+,d6` reads the capture
   buffer (802×), scales, and `0xd446/0xd448` stores into the display array (3208 writes) — **but
   stores 0**. The scale at `0xd364–0xd374` is `((capture − d3) × b1c2) << b1c5`, +round, >>16.
4. **ROOT (live-pinned):** **`b1c5 = 0x7F = 127`** is the left-shift (`0xd368 move.b 0xb1c5,d0;
   0xd370 lsl.l d0,d6`) — shifting a 32-bit value left by 127 (mod 64 = 63) **zeroes every
   point**. `b1c2/b1c5 = 0x7FFF/0x7F` is the **stale power-up default** of the longword at
   `0xB1C2` (`move.l d0,0xb1c2` sets both). The amplitude-scale setup **`fcn.80a0`** (slot
   `0x1af8`; the only writer of `0xB1C2` @`0x860c/0x8620/0x863a`) **never runs** in the forced
   continuous-spectrum state (0 writes; `b20a=0` confirms), and even when invoked directly it
   branches around the scale computation because the ref-level/log-scale inputs (`a582` ref,
   `b204` 3rd-conv DAC, dB/div, log mode) aren't established.
5. **PIPELINE PROVEN COMPLETE** (`TestTraceVisibleDiag`): forcing a sane shift **`b1c5:=0`** (a
   DIAGNOSTIC, not shipped) → the display array fills **401/403 nonzero** and the trace paints a
   real (amplitude-compressed) spectrum — `screens/trace_visible.png`. So the ENTIRE trace path
   works; the only residual is the amplitude auto-scale factor.
6. **`fcn.171f6` is NOT the copy** (per the agent, verified): it's the per-step sweep/LO hardware
   primitive (DAC writes, ramp spin-wait). **`__GTTDRW`** (`0x65986`) is a DLP FFT-stop tweak, not
   the vector draw — the polyline is the **C path** `fcn.cfbe→fcn.c7ac`, not DLP.

**RESIDUAL (well-characterized, not a control-flow gate):** the amplitude auto-scale `fcn.80a0`
must compute `b1c2`(mantissa)/`b1c5`(shift) from the ref-level/log-scale/dB-div state.

**SHARPENED (2026-07-15, live path-trace of `fcn.80a0`):** it is NOT merely "never called" —
when invoked in the continuous-spectrum state it **runs the full scale computation and reaches
the `0x8620 move.l d0,0xb1c2` write, but writes `0x7FFF007F` — the SATURATED sentinel**
(`0x7FFF` = a saturated float→int conversion via `fcn.64f0`; `0x7F` exponent = a blown-up scale
factor). So the scale MATH is fine; its INPUTS are degenerate — the reference-level float, the
log-scale reference (`fcn.7dde`/`fcn.7d84`), and dB/div aren't established by the synthetic
mode-entry (`b20a` ref-intermediate = 0). This is the **amplitude analogue of the DAC→Hz
residual**: a calibration/state gap. Closing it = reverse-engineering + establishing the
reference-level / log-amplitude setup (a582 ref float, the log cal, dB/div) — a separate
multi-session effort, NOT a one-flag fix. **Do NOT ship a forced `b1c5`** (half-mock). The
pipeline proof + instrumentation live in `TestTraceVisibleDiag`.

## READ FIRST (canonical, already committed)

- [docs/TRACE_DISPLAY_PATH.md](TRACE_DISPLAY_PATH.md) — esp. "WHY a9a0 SETTLES -1" + the 2026-06-05 CORRECTION
- [docs/DRIVETICK_BLOCKER.md](DRIVETICK_BLOCKER.md) — the Gate 1+2 map
- [docs/A7_ANALOG_IO_BUS.md](A7_ANALOG_IO_BUS.md), [docs/ANALOG_BUS_MODEL.md](ANALOG_BUS_MODEL.md)
- [docs/DISPLAY_FINDINGS.md](DISPLAY_FINDINGS.md) — the "don't re-derive disproven ideas" ledger
- Probes (run with `DIAG=1`): `pkg/emu/machine/sweeparm_diag_test.go` + `pkg/emu/machine/oploop_diag_test.go`.
  The decisive ones for the corrected model: `TestIdleStackScanDiag` (fcn.18568 IS on the stack —
  not a derail), `TestADCCadenceSweepDiag` (analog timing is NOT the trace gate), `TestIdleStackDiag`
  (the analog idle's call chain → DLP-RAM 0xFC9A32).
- Branch: `display-clean-clear-graticule`

## CURRENT STATE (measured 2026-06-05 — supersedes the earlier "derail / boot-measurement" model)

> **MODEL CORRECTION.** The earlier framing — "the firmware idles in a boot-measurement
> analog loop and never transitions to the operating loop" — is WRONG. The operating loop
> `fcn.18568` is **running the whole time**; it is simply in the wrong measurement MODE. The
> blocker is narrower than "complete the boot self-cal": it is purely **CONTS command delivery**.
> Evidence below, all from `pkg/emu/machine/oploop_diag_test.go` (DIAG=1).

- **`fcn.18568` is RUNNING, not derailed/stuck.** `TestIdleStackScanDiag`: a raw-A7-stack scan
  at the analog-poll idle finds an `fcn.18568` (0x18568..0x18B00) return address on the stack in
  **200/200** samples; the DLP interpreter `fcn.34EE8`, DLP scheduler, and command dispatcher are
  **ABSENT**. So the firmware is inside the operating loop, calling the boot-default analog
  measurement DIRECTLY (the compiled routine at DLP-RAM `0xFC9A32` → analog ops `fcn.5e88c` /
  `fcn.5f0c4` → poll `fcn.5e5de`). NOT a DLP derail, NOT a DLP-step block.
- **The analog idle is a SECONDARY cycle-sink, NOT the trace gate.** `fcn.5e5de` waits for
  `(0x9A_status & 0x12) == 0x02` with a ~1000-unit timeout. Our `0x9A` model
  (`analogbus.go statusReadyEveryNReads=256`) presents real status (`0x06`/`0x07`, bit1 set) only
  every 256th read and returns `0x00` (bit1 **clear**) the other 255 — so the poll mostly times
  out, burning ~19k reads/window and starving the loop. `TestADCCadenceSweepDiag` A/B (cadence
  256→1): analog reads `18997→735`, op-loop entries `71→547` — **but `b0ec`, `a9a0`, `b0a1` are
  byte-identical at every cadence.** So analog timing is real (and the `0x00` busy return is
  unfaithful — bit1/bit2 are static-on when powered) but does NOT gate the trace.
- **The trace gate is CONTS (`b0a1` bit 3), pinned to ONE instruction.** Sweep-arm `fcn.8f04`
  gates on `btst #3, b0a1`. `b0a1` bit 3 has **exactly one writer in the whole ROM** —
  `0x5f980 bchg.b #3,b0a1` inside `fcn.5f968` (`b0a1` is NEVER wholesale-written, only bit-poked).
  `fcn.5f968` has **exactly one call site** — `0x126d8 jsr fcn.00000550`, the CONTS *case* of the
  command dispatcher `fcn.12288` (`move.w -0x8(a6),d0` = command arg → `jsr` handler → set CONTS
  to arg bit0). So CONTS can be set ONLY by the command executor processing a CONTS opcode+arg;
  at power-up none is delivered ⇒ bit3 stays 0 ⇒ `a9a0=-1` ⇒ no sweep ⇒ no trace.
- Mode `0xB0EC = 0x01` (PRESET default) also never becomes spectrum (`0x2D/0x31/0x36`), set by
  `fcn.21c96` from the measurement state machine — but the IMMEDIATE sweep-arm lever is CONTS
  (`fcn.8f04` keys only on `b0a1` bit3, confirmed by `TestSweepArmDiag`).

## GATE CHAIN (corrected)

```
trace not drawn / graticule eroded
  ← sweep never arms (a9a0 = -1; fcn.8f04 btst #3,b0a1 = clear)
  ← CONTS (b0a1 bit3) never set
  ← fcn.5f968 (its ONLY writer, bchg @0x5f980) never called
  ← its ONLY call site — the CONTS case @0x126d8 in dispatcher fcn.12288 — never runs
  ← no CONTS command opcode is ever delivered to the command executor at power-up
  ← (the power-up default-config that should issue CONTS — NOT YET FOUND; see NEXT STEPS)
```

The operating loop `fcn.18568` IS running (it just lacks the CONTS command); this is a
COMMAND-DELIVERY gap, not a measurement-completion or DLP-derail gap.

DRIVETICK Gate 2: even forcing the sweep, the continuous-sweep DLP source
(slot 0x12CA → `0x5ECEE` → `__GTTDRW` @0x65986) that paints the trace is never
scheduled (DLP scheduler `fcn.d18` = 0× during the sweep).

## RULED OUT — DO NOT RE-TRY (proven this session, evidence in the docs)

- **CRT-controller sync of the sweep** — the HD63484 has NO frame/vsync MPU interrupt
  (datasheet §2.3.3). Disproven.
- **Plane separation (`GraticuleToUpper`) + CRT phosphor/persistence** — disproven
  (DISPLAY_FINDINGS.md "DISPROVEN").
- **Cal data / cal-validity gating the measure mode** — PROVEN irrelevant: A/B boot
  (blank vs valid NVRAM) is BYTE-IDENTICAL (b0ec=0x1, a9a0=-1, b0a1=0, vectors=21310);
  cal NVRAM read only by the 0x454A checksum (`TestCalGatesMeasureModeDiag`).
- **Forcing leaf cells** (a9a0 / befa / b0a1 bit3 / b0ec=0x31) — renders the operating
  UI but does NOT schedule `__GTTDRW`. The DLP scheduling needs the firmware to
  NATURALLY enter measure mode. Per the project rule "a half-mock is worse than the
  clean screen", do not ship forced cells.
- **Analog-timing / boot-measurement completion gates the trace** — DISPROVEN this session.
  `TestADCCadenceSweepDiag`: at every cadence (even 1, op-loop free-running) `b0ec/a9a0/b0a1`
  are byte-identical. The analog `0x9A` cadence is worth fixing for FAITHFULNESS (it's a
  cycle-sink and the `0x00` busy return is wrong), but it is NOT the trace gate. Don't chase
  the PRESET ADC cal `fcn.5E6E8` as the trace blocker — it COMPLETES (returns `0xFFFF` uncal;
  the `fcn.5e63c` sub-poll is only on the cal-VALID path), it does not infinite-loop.

## NEXT STEPS (hypotheses, in order)

1. **(DO THIS) Find what should DELIVER the CONTS command at power-up.** The whole chain
   reduces to: the CONTS case `@0x126d8` in dispatcher `fcn.12288` never runs because no CONTS
   opcode reaches the command executor. **Newly measured (this session):**
   - The dispatcher `fcn.12288` runs **exactly ONCE** in the whole 260M-cycle boot — one command,
     code `0x12D6` (class `0x12`, index `(0x12D6>>8)-0xd = 5`), NOT CONTS (`TestCmdDispatchDiag`).
     So the power-up does **not** replay a default-config command BURST; the command engine is
     essentially idle. CONTS is not "omitted from a list that runs" — the list/burst never runs.
   - There is **no default-STATE path** either: `TestB0A1WritersDiag` logs every `b0a1`/`b0a0`
     writer across the boot — bit3 is set **0×** by anyone (no block-copy / state-template / RAM-
     init seeds it). So CONTS genuinely requires the command-dispatch path, which is idle.
   - PRESET `fcn.4df34` DOES run (it sets `b0ec=0x01`, writes the `b0a0` region @0x4E300/0x4E508)
     but does NOT issue CONTS — so either this firmware's power-up isn't a full IP, or the
     CONTS-issuing step is gated.

   Next: find the power-up default-configuration routine (instrument-preset sequence or the
   startup DLP) that should ENQUEUE the CONTS command record into `fcn.12b10`'s queue, and why it
   doesn't run / doesn't reach the enqueue. The command CODE for the CONTS case is reachable by
   decoding `fcn.12288`'s PC-relative jump table after `0x12798 jsr fcn.6862` (table data at
   `0x127a4+`); grep where that code is moved into a command record (`0x8(a4)`).

   **★★ DEFINITIVE CORRECTION (2026-06-05) — commands DO execute; my "blocked" conclusions were
   HARNESS ARTIFACTS.** Two earlier reconciliations this session ("0x18F3E never reached", then
   "resolve→dispatch gap / `fcn.349b6` never fires") were BOTH WRONG — artifacts of a bad test
   harness, not a firmware gap. Proven by replicating the GUI keyboard path that actually runs
   CAL DISP (`TestSendCONTSDiag`, now a positive assertion):
   - **Match the GUI EXACTLY**: NO `InstallHPIB` (it routes IRQ4 to the HP-IB path via `b05f` bit0
     and STARVES the AT keyboard at `0xEF8000`); deliver the command as **AT scancodes** (F8 remote
     mode → type chars → Enter) over IRQ4; drive **GUI-style** (`driveHPIB` = Run+IRQ4+IRQ5+sweep);
     and **drive LONG** (command execution takes many operating-loop ticks — >>30M cycles).
   - With that: typing `CAL DISP;` **EXECUTES** — the cal-display routine reads its label region
     (`0x5057c`/`0x50620`), the command echoes on screen ("CAL DISP: Entr→Command"),
     `fcn.320fe` + `fcn.349b6` both fire. Asserted green; screen `screens/cal_disp_kbd.png`.
   - So the operating loop, parser, name-lookup, DLP scheduler, and command HANDLERS all work. The
     trace also draws (grass + peaks visible in the renders). The prior "never executes" findings
     came from (1) wrong input path (InstallHPIB), (2) wrong terminator, (3) drives far too short.

   **CONTS specifically** still does NOT reach its handler `fcn.5f968` (b0a1 bit3 stays 0) when typed
   the same way that runs CAL DISP — a NARROW open question, NOT a general command-execution gap. It
   may not be a keyboard-typeable remote command in the current menu context, or the firmware's
   visible sweep isn't gated on `b0a1`/`a9a0` the way assumed.

   **THE TRACE BLOCKER, re-confirmed CORRECTLY (long 2B-cycle natural run, not short/forced):**
   `TestTraceLongRunDiag` — over 2e9 cycles of GUI-style sweep-driven run, the firmware's own
   trace-paint command **`__GTTDRW` (`0x65986`) fires 0×** and the trace buffer (`0x2FD508`, which
   HOLDS the CAL peak max=0x17F) is **never paint-read**. `b0ec=0x1` (not spectrum `0x31`), `a9a0=-1`.
   The 235k vectors drawn are graticule/labels/menus; the flat noise-floor "trace" at the bottom is
   NOT painted from the buffer. So the trace blocker is REAL (not a harness artifact like the command
   stuff): the firmware never enters the continuous-sweep spectrum MEASURE state that schedules
   `__GTTDRW`. Steady-state render: `screens/trace_longrun.png` (full SA UI, no CAL peak).

   The gate is **`b0ec`→`0x31`** (spectrum measure; `fcn.8f04` arms the sweep only when `b0ec==0x31`).
   `b0ec` is written by: PRESET `0x4E01C` (→`0x01`), the mode setter `fcn.21c96` (`0x21CD8`, clamps
   its caller's `d0`), and restores from `b058`/`b248` (`0x11C1A`/`0x11CB8`). The mode setter's caller
   `fcn.220a0` is invoked from `0x1a2xx` (boot, passes `0x01`/`0x1A`) and `0x1c2xx` (command handlers,
   pass `0x0`/`0x1`) — **none pass `0x31`**. Typed commands TS / CONTS / CAL DISP do NOT move `b0ec`
   to `0x31`.

   **REFINED (2026-06-06) — typed DIRECT-C command handlers never fire; only DLP-source commands do.**
   Tested several commands the same way that runs CAL DISP (`TestSendCONTSDiag ATCMD="…"`):
   - `CAL DISP` (public command, DLP-source handler) — **EXECUTES** (cal-label region read).
   - `MEASOFF` (public, direct-C handler `0x3EC9A`) — handler fires **0×**.
   - `CONTS` (direct-C, `fcn.5f968`) — **0×**. `TS` (take sweep) — no `__GTTDRW`, no mode change.
   All reach `fcn.320fe` (lookup) + the DLP scheduler, but the **public direct-C handler PC is never
   CALLED** by the parser, while DLP-source commands schedule + run. This CONFIRMS HPIB_E2E_FLOW.md's
   old "MEASOFF `0x3EC9A` ×0" finding (which was right) — the broader "no commands execute" was the
   wrong part (CAL DISP, a DLP command, runs). Since CONTS and the sweep/measure commands are all
   DIRECT-C, that is exactly why they don't take effect. ⇒ **Bounded next target: RE the parser
   `fcn.58C2E`'s DIRECT-C dispatch** — why a resolved public command's direct-C handler PC (from the
   secondary table `0x71E02`, e.g. MEASOFF→`0x3EC9A`, CONTS→slot 0x550→`fcn.5f968`) is never invoked,
   while the DLP-trampoline path is. Fixing that should let CONTS / the measure-mode commands run.
   Probes: `TestSendCONTSDiag` (env `ATCMD`, tracks CAL-DISP/MEASOFF/CONTS handlers + `__GTTDRW`);
   `TestTraceLongRunDiag` (`__GTTDRW` over a long natural run).
2. **DONE (2026-06-05) — `0x9A` status cadence fixed.** `analogbus.go` now presents the
   ready/settled bits (`0x06`) statically on every read and pulses only EOC (bit0) via the
   conversion state machine (the `statusReadyEveryNReads=256` "busy 0x00" hack is removed). Frees
   ~8× loop time; the old "ready-every-read collapses render" justification was disproven. Locked
   by `TestADCStaticStatusDiag` + device `TestAnalogBus_StatusStatic`/`_ConversionLifecycle`.
   SIDE EFFECT: the faster boot shifts the boot-screen trace snapshot (CAL-peak feature out of
   frame) — `TestMachineBootScreen` + `TestTraceSolid` are SKIPPED (deferred), to be regen'd /
   retuned after this trace-paint task settles the render. Capture is intact (buffer max=0x17F).
3. **Once CONTS fires**: verify the sweep state machine end-to-end — `a9a0` armed 0→401 in
   lock-step with IRQ6 buffer fill + `befa` bit13 + the sweep-complete handshake. SweepEngine
   (`pkg/emu/device/sweepengine.go`) is data-ready and waiting on that handshake; then confirm
   `__GTTDRW` (@0x65986) is finally scheduled (the DONE-WHEN signal).

## RELATED, NOT THIS TASK (same branch — don't collide)

There is a separate display-clearing plan on THIS branch
(`display-clean-clear-graticule`): the `CAL DISP;` cal-table overlay + the per-sweep
trace pile-up — fixed by area-def-clipped foreground SCLR in
`pkg/emu/device/hd63484/area_ops.go`, then optional GUI-only colorization. That is
DOWNSTREAM cosmetics: it only matters once the trace actually draws. Do NOT interleave
it with this measure-mode work — finish the trace-draw blocker first. (Plan file:
`~/.claude/plans/vivid-jingling-raccoon.md`.)

## CONSTRAINTS

- **Faithful, not forced** — the firmware must reach measure mode via its own logic.
- Commit only when asked.
- Probes = DIAG-gated Go tests in `pkg/emu/machine` (not `cmd/` tools).
- Firmware commands are `;`-terminated.
