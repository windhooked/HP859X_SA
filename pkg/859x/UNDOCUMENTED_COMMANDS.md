# 859x undocumented GPIB/DLP command set (firmware-extracted)

> **Corrected 2026-12-27.** The routines first given for these commands were wrong, and so were the descriptions
> taken from them. The groups below come from the names only, unless a note says otherwise. For the routine, the
> script or the arguments of a command, see [COMMAND_REFERENCE.md](../../docs/COMMAND_REFERENCE.md).

The Rev L firmware has 853 commands in its command table. 253 are in the HP 8590 E-series Programmer's Guide. Of the
other 600, 300 are ordinary service and factory commands and 300 start with `__` and belong to the firmware's own
scripts.

## Memory

**The firmware has commands that read and write any memory address**: `MRD`, `MRDB`, `MBRD`, `RDDBL`, `RDREAL` and
`RDBCDL` read; `MWR`, `MWRB`, `MBWR`, `STORDBL`, `STORREAL` and `STORBCDL` write. `BRD` and `BWR` do the same for the
registers of the analog interface board. Details: [GPIB_MEMORY_ACCESS.md](GPIB_MEMORY_ACCESS.md).

## Service command families (undocumented)

### Cal / factory alignment (read + WRITE — the commissioning core)
| Cmd | Likely meaning | Notes |
|---|---|---|
| `CALMXRDATA` `CALMXRBIAS` `INITMXRDATA` | mixer bias | `CALMXRDATA <bias>,<band>;` sets one band, `INITMXRDATA;` all. Both need the passcode `CF -2001HZ;` (tested in the emulator) |
| `CALFLTDATA` `CALFLTDATAX` `CALATNDATA` `CALATN` | IF-filter / attenuator cal data | |
| `CALTGX` `CAMPCOR` | tracking-gen / amplitude-corr cal | |
| `YTFDATAR` `YTFDATAW` `YTFDAC` `DSPYTF` `DSPYTFI` | YIG-tuned-filter cal read/write/DAC | |
| `GAINTWEAK` `OFSTTWEAK` `USEROFST` `ZTGAOFST` `FMGAIN` `QPGAIN` `KFACT` | gain/offset alignment tweaks | **WRITE — de-calibrates if misused** |
| `DSPBIAS` `FACTSET` | bias set / factory preset | `FACTSET` likely a factory default |

### Direct hardware — DAC / ADC
| Cmd | Meaning |
|---|---|
| `OUTDAC` `VGDAC` `NBWDAC` `PRSDAC` `YTFDAC` | write specific DACs (video-gain, bandwidth, YTF…) |
| `ADCSHOW` `ADCSETUP` `ADCPBKT` `ADCXFR` `CTMADC` | ADC readback / setup / transfer |

### Diagnostics / status (READ — safe to try)
| Cmd | Meaning |
|---|---|
| `GSTAT` `DATASTAT` `TRSTAT` `BUFSTAT` `DDSTAT` `TVTSTAT` `WINSTAT` `WINSTATE` `PARSTAT` | subsystem status queries |
| `SHOWOPT` `IDNUM` `USTATE` `PWRUPOB` `PWRUPTIME` | option / id / state / power-up info |
| `FORCECNT` `EVNTCNT` `CTMADC` | force/read counters |

### Synth / PLL / lock
`SETPLL` `PHASELOCK` `NPHASE` `HNLOCK` `HNUNLK` `EXTOED` `SYNCMODE`

### "DD" direct-data channel & typed move
`DDCMD DDGET DDREAD DDSEND DDWRT DDRST DDSTAT DDRECS DDMEAS` — data-display/direct
channel (counter/measurement values, clamped; not raw memory).
`RDREAL RDDBL RDBCDL STORREAL STORDBL STORBCDL VRD WRNM WRNO` — typed value move
at a memory address; see Memory. `VRD`, `WRNM` and `WRNO` are scripts.

### Full 300-entry service list
The complete list is in [COMMAND_REFERENCE.md](../../docs/COMMAND_REFERENCE.md). Key ones are tabled above.

## Safe experimentation protocol (for the bench 8593E)
You have the real instrument on working GPIB — you can probe these directly. But:

**SAFE (queries / reads — no state change):** append `?` where it's a query, or send
and read the response. Try first:
`SHOWOPT;` `IDNUM?;` `GSTAT?;` `DATASTAT?;` `TRSTAT?;` `ADCSHOW?;` `USTATE?;`
`PWRUPOB?;` `SER?;` `CAL DUMP;` `AMPCOR?;`
Capture each response — this is a rich, non-destructive diagnostic dump.

**DANGEROUS (writes — can de-calibrate / brick alignment):** do **not** send casually:
`MWR MWRB MBWR BWR STORDBL STORREAL STORBCDL` (any memory or register),
`CALMXRDATA CALFLTDATA CALATNDATA GAINTWEAK OFSTTWEAK OUTDAC *DAC FACTSET
CAL INIT CALTGX YTFDATAW SERSET`. These write cal tables / DACs. If you experiment,
**`CAL FETCH;` first isn't a backup** — do a full `CAL DUMP;` + `CAL STORE` state
capture and be prepared to restore, and ideally know the factory value before writing.

## Relation to the backup goal
For a **restorable functional backup**, combine the documented + newly-found readers:
`CAL DUMP;` (correction factors, confirmed working) + `AMPCOR?;` (user amp corr) +
`SER?;` + a `SAVES`/state save. The `*DATA` cal readers (`CALFLTDATA`, `CALATNDATA`,
`YTFDATAR`, `CALMXRDATA` in its query form) may expose finer-grained factory tables —
worth capturing on the bench and comparing against `CAL DUMP` for completeness.
A **byte-exact memory image**: `MBRD`, see [GPIB_MEMORY_ACCESS.md](GPIB_MEMORY_ACCESS.md).
