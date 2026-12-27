# Tools

Run a tool with `go run ./cmd/<name>` from the repo root, or build them all into
`bin/` with `make tools`. Each one loads the ROM from `hp8593a_eeproms/`. The
usage is in the comment at the top of each `main.go`.

To check something new, prefer a Go test or a watchpoint in the GDB server
(`make gdb`, [docs/DEBUGGING.md](../docs/DEBUGGING.md)) over another tool here.

## Run

| Tool | What it does |
|---|---|
| [gui](gui/main.go) | The live instrument in a window with its front panel (`make gui`). Keyboard: [docs/KEYBOARD_MAP.md](../docs/KEYBOARD_MAP.md). |
| [saweb](saweb/main.go) | A browser interface for the real instrument or the emulator (`make web`): [docs/WEB_UI.md](../docs/WEB_UI.md). |
| [gdbserver](gdbserver/main.go) | The running firmware as a GDB target, with watchpoints (`make gdb`). |
| [gpibserver](gpibserver/main.go) | The emulator without a window, with its HP-IB connector on a network port. `-demo` adds test signals and `-receiver` a simulated RTL-SDR on its IF output. [trace859x.py](../pkg/859x/trace859x.py) uses it. |
| [renderframe](renderframe/main.go) | Boots and saves the screen as a PNG (`make render`). |
| [tracedemo](tracedemo/main.go) | Draws a modelled spectrum on the firmware screen for a chosen centre frequency, span and signal. |

## Read the ROM (no emulation)

| Tool | What it does |
|---|---|
| [dumprom](dumprom/main.go) | Writes the 1 MB ROM image for rizin, Ghidra and others (`make rom`). |
| [disasm](disasm/main.go) | Disassembles an address range: `disasm 7340 7440`. |
| [findref](findref/main.go) | Finds code that uses a 16-bit value, such as an MMIO address: `findref 0600`. |
| [dispatch](dispatch/main.go) | Shows where a dispatch-table slot goes: `dispatch 69A`. |
| [jumptable](jumptable/main.go) | Lists the jump table at `0xC4`. |
| [cmdref](cmdref/main.go) | Regenerates the command reference: routine, script or choices of every command (`make cmdref`). |
| [softkeys](softkeys/main.go) | Lists the softkey labels. |
| [romscan](romscan/main.go) | Sorts ROM regions by kind of data. |
| [modulemap](modulemap/main.go) | Groups functions into likely source files, from `docs/rom.asm`. |

## Watch the hardware

| Tool | What it does |
|---|---|
| [hwprobe](hwprobe/main.go) | Every hardware register touched from reset through the self-test. |
| [displayprobe](displayprobe/main.go) | Histogram of MMIO writes, by address and value. |
| [scianalyze](scianalyze/main.go) | The command stream sent to the HD63484 display chip. |
| [unmapped](unmapped/main.go) | Accesses to hardware that is not modelled. |

## Follow the boot

| Tool | What it does |
|---|---|
| [tracestall](tracestall/main.go) | Runs a while, then disassembles where the firmware ended up. |
| [post](post/main.go) | The power-on self-test: its registers and results. |
| [failcode](failcode/main.go) | Where a `FAIL:` code on the boot screen comes from. |
| [naturalkey](naturalkey/main.go) | Long unforced run with a key press. `-dlptrace` follows the DLP interpreter. |
| [rendertrace](rendertrace/main.go) | Call tree of the boot status screen, through the dispatch table. |

## Removed tools

61 one-off probes were deleted on 2026-12-26, along with the `DIAG=1` tests in
`pkg/emu/machine`. Older notes in `docs/` still name them. The last commit that has
them is `0c478d2`:

```bash
git show 0c478d2:cmd/<name>/main.go          # read one
git checkout 0c478d2 -- cmd/<name>           # bring one back
```

`abusprobe`, `adcprobe`, `annbits`, `anncodemap`, `anndesc`, `annunc`, `annunchunt`, `annuncode`, `annunctest`, `annunctrace`, `befprobe`, `bf05probe`, `bootnatural`, `calgate`, `calreach`, `calstep`, `caltrace`, `clockprobe`, `crtdiag`, `dispstream`, `dlpfresh`, `dlpsched`, `exectitle`, `hotloop`, `hpibascii`, `hpibkeyprobe`, `hpibstep`, `hpibtrace`, `keyfifo`, `keymatrix`, `keymatrix2`, `keymatrix3`, `keyprobe`, `keystate`, `keysweep`, `layer2`, `linecheck`, `liveloop`, `longrun`, `looptrace`, `looptrace2`, `menudump`, `optprobe`, `probeoptions`, `reinittrace`, `ringprobe`, `rtcprobe`, `runlevel`, `specmode`, `sweepdrive`, `sweepengine`, `sweepprobe`, `sweeprender`, `sweeprun`, `sweeprun2`, `sweepstate`, `sweepstep`, `tickflags`, `tickprobe`, `tracedraw`, `tracehunt`.
