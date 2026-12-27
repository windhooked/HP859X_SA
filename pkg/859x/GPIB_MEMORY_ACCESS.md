# 859x GPIB memory/cal access — what's actually supported (firmware-verified)

> **Corrected 2026-12-27: the firmware can read any memory address over GPIB.** Earlier versions of this page said
> that it cannot. They had looked at the wrong routines, because the lookup rule for commands was wrong; see
> [COMMAND_REFERENCE.md](../../docs/COMMAND_REFERENCE.md). Tested on the emulator with the Rev L firmware
> (`TestMemoryCommands`). **Not yet tried on the real 8593E**, whose firmware is older (940822).

## Reading memory

| Command | Routine | Returns |
|---|---|---|
| `MRD <address>;` | `0x3D2C8` | 16-bit word, as a signed decimal number |
| `MRDB <address>;` | `0x3D380` | byte, as a decimal number |
| `RDDBL <address>;` | `0x3D30C` | 32-bit integer |
| `RDREAL <address>;` | `0x3D31C` | real number (24-bit fraction, 8-bit exponent) |
| `RDBCDL <address>;` | `0x3D2FA` | 64-bit BCD number, usually a frequency |
| `MBRD <address>,<length>;` | `0x3D3B0` | block: `#A`, the length in two bytes, then the bytes; at most 32,767 of them |
| `BRD <n>;` | `0x3D28A` | register `0xFFF700 + 2n` on the analog interface board |

Addresses are decimal. Examples from the emulator:

```
MRD 4096;       20217                    the ROM holds 4EF9 at 0x1000
MBRD 4096,16;   #A <00 10> 4E F9 ...     the 16 bytes from 0x1000
```

What is worth reading (addresses from the Rev L firmware; the memory map is the same for all revisions):

| Memory | Command |
|---|---|
| Battery-backed calibration and state, `0x2FC000–0x2FFFFF` | `MBRD 3129344,16384;` |
| Calibration SRAM, `0x200000–0x20FFFF` | `MBRD 2097152,16384;` and three more, 16384 further each |
| Firmware ROM, `0x000000–0x0FFFFF` | `MBRD 0,16384;` and 63 more |

**On the real unit, read before trusting it.** The firmware ignores commands that it does not know, and then answers
with whatever number is left over. So first read a word of the ROM whose value is known: the first eight bytes hold
the start-up stack pointer and address. Compare with the impossible command `ZQZXNOTACMD?`. Do not read
`0xFFF000–0xFFFFFF`, where the hardware registers are, or use `BRD`: reading some of them changes their state.

**Writing.** `MWR`, `MWRB`, `MBWR`, `STORDBL`, `STORREAL`, `STORBCDL` and `BWR` write to any address, or register,
without a check or a passcode. **Never send them to the real unit**: a wrong address can destroy its calibration. The
probe scripts refuse them.

`ZSETADDR` and `ZRDWR` do not exist in this firmware. They belong to the 8563 family.

## The KE5FX GPIB Toolkit
`ke5fx.com/gpib` (John Miles' toolkit, works on the user's Windows setup) has **no
memory/EEPROM/cal dumper for the 8590 family**. Its 8590-relevant tools are
`7470.EXE` (HP-7470A **plotter-emulation screen capture** — the standard way to
grab an 8590 screen), `SATRACE.EXE` (**trace** capture), and `BINQUERY.EXE` (send
a query, grab the returned binary block — e.g. `CAL DUMP;` or `TRA?;`). Its cal
state save/load (`VNA.EXE`) is **only** for the 8753/8510/8720 VNAs, not the 8590.

## Goal A — restorable cal/state backup: SUPPORTED (documented commands)
These read back ASCII you can store and later re-send to restore. Address 7:

| Command | Read (query) | Restore | What it captures |
|---|---|---|---|
| **AMPCOR** | `AMPCOR?;` → freq,amp pairs | `AMPCOR f,a, f,a, …;` | USER amplitude-correction table |
| **SER** | `SER?;` | `SERSET <n>;` | serial number |
| **State** | `SAVES <n>;` (to internal reg) / to card | `RCLS <n>;` | full instrument state (settings) |
| **Card** | `MSI` + `STOR`/`SAVED`/`SAVET` | `MSI` + `RCLS`/`LOAD` | state + traces + DLPs to a RAM card |
| **CORREK** | `CORREK?;` (on/off) | `CORREK ON/OFF;` | correction-factors enable |
| **Trace** | `TRA?;`/`TRB?;` (+ `TDF`) | — | current trace data |

### The CAL correction factors ARE GPIB-readable (CORRECTION 2026-07-25)
The factory/self-cal correction factors (frequency + amplitude corrections in the
A16A1 NVRAM) **can** be read and restored over GPIB via the `CAL` command family
(verified on the real 8593E — `CAL DUMP` returned the data):

| Command | Direction | What it does |
|---|---|---|
| **`CAL DUMP`** | **read → controller** | **returns the correction factors over GPIB** (the backup) |
| `CAL DISP` | screen | displays *some* factors on the analyzer screen (subset) |
| `CAL STORE` | working → NVRAM | saves working corrections to the power-on area (only if valid; else SRQ 110) |
| `CAL FETCH` | NVRAM → working | recalls stored corrections into working RAM |
| `CAL INIT` | reset | sets cal data to defaults (needs CF −37 Hz first; re-run `CAL YTF` after) |
| `CAL ALL`/`FREQ`/`AMP`/`YTF` | run | self-cal routines (need CAL OUT / COMB OUT cabled) |

Notes: the guide warns `CAL DISP` **and** `CAL DUMP` may not return *every* factor
(historically a screen-char limit) — capture `CAL DUMP` output and check it looks
complete. Restore workflow: get the corrections back into working RAM, then
`CAL STORE` to commit to NVRAM. `AMPCOR?` (user amplitude corrections) is a
SEPARATE, additional dataset — back that up too.

## Goal B — memory dump over GPIB: USER MEMORY *is* dumpable (USTATE?) — BENCH-VERIFIED

**CORRECTION (2026-07-26): there IS a GPIB command that dumps a whole memory region — `USTATE?`.**
Running the read-only probe on the real 8593E surfaced it:

| Query | Bench response | Meaning |
|---|---|---|
| `USTATE?` | `#A` + ~5244 bytes | **entire user-memory region** (downloaded DLPs, user variables, saved traces) as an HP `#A` binary block |
| `TRSTAT?` | `CLRW A;BLANK B;BLANK C;` | trace display state, as re-sendable commands |
| `IDNUM?` | `8593` | numeric model code |
| `GSTAT?`/`DATASTAT?`/`BUFSTAT?`/`EVNTCNT?` | `1`/`2`/`0`/`0` | subsystem status scalars |
| `WINSTAT?` | `-9999` | window status sentinel (no active window) |

**Why `USTATE?` works** (firmware): `USTATE` is a **DLP array variable** — special-token
class `type=0xc0`, array ID **12**, sitting immediately after the trace arrays
`TRA=7 TRB=8 TRC=9 TRD=10`. The trace arrays are read/write (`TRA?` reads, `MOV TRA,…`
writes); `USTATE` is of the same kind, so:
- **Backup:** `USTATE?` → capture the `#A` block = full user-memory image.
- **Restore (very likely):** re-send the block (bare `USTATE <#A block>` or via `MOV`) —
  symmetric with the trace arrays. **Test on the bench** (it does NOT touch cal NVRAM;
  worst case corrupts user DLP memory, which `USTATE?` itself just backed up).

It covers the user memory only; for the rest use `MBRD`.

### Exact image of any memory

`MBRD`, above. If the real unit turns out not to have it, the calibration memory can be read from the SRAM on the
A16A1 memory card (or chips U5 and U22) with an external reader.

## Bottom line for the two goals

- **Restorable calibration backup (A):** `CAL DUMP;` + `AMPCOR?` + `SER?` + a saved state.
- **Raw memory image (B):** `MBRD`, once a test read on the real unit has confirmed it. `dump859x.py` and the Windows
  prompt use the 8563's `ZSETADDR` and do not work here.
