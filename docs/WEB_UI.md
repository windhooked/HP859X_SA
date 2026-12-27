# Browser interface

`saweb` is one program that connects to an HP/Agilent 859x over HP-IB and serves a
page to control it. It also works with the emulator in this repository.

![The interface with the emulator](../screens/web_ui.png)

## Try it with the emulator

```bash
make web        # then open http://127.0.0.1:8593
```

This needs Go, a C compiler and [Bun](https://bun.sh); a fresh clone needs no other
preparation. The page connects by itself once the emulator has started, after about
10 seconds. Ctrl+C stops both programs.

The emulator gets test signals on its input: radio stations, a transmitter that keys
on and off, and a hopping signal.

| Option | What it does |
|---|---|
| `make web CAL=pkg/859x/bench/data/cal/cal_dump.txt` | Loads a `CAL DUMP` capture. The emulated hardware then has that instrument's errors, and the firmware corrects them. |
| `make web LISTEN=127.0.0.1:9000` | Serves the page on another port. |

## Connect the real analyzer

| Adapter | Install | Start |
|---|---|---|
| Prologix or AR488 on USB | nothing on most systems | `saweb -prologix COM5` or `saweb -prologix /dev/ttyUSB0` |
| Prologix on Ethernet | nothing | `saweb -prologix 192.168.1.50` |
| NI GPIB-USB-HS on Windows | NI-488.2 and NI-VISA, 64-bit | `saweb.exe -visa GPIB0::7::INSTR` |

`make dist` builds `saweb.exe` for Windows, `saweb-linux`, and `saweb-pi` for a
64-bit Raspberry Pi. Copy the one file to the computer at the bench; nothing else is
needed. From this repository, `make web PROLOGIX=COM5` builds and starts it.

- The address is taken as 7. Use `-addr` for another one with `-prologix`. With
  `-visa` the address is in the resource name.
- Recordings and saved items go to the folder `sadata`, or to the one named with
  `-data`.
- To use the page from another computer or a tablet, start with `-listen :8593`.
  **There is no password: anyone on that network can then operate the analyzer.**

**What has been tried:** everything here has run against the emulator, which speaks
the Prologix commands. The Windows VISA connection has been compiled but never run.
Nothing has run on the real 8593E yet. For the first try, watch the instrument's
screen and compare a signal of known level, such as `CAL OUT` (300 MHz, −20 dBm).

## What it can do

| Where | What |
|---|---|
| Left | Frequency, level, attenuator, bandwidths, sweep time, detector and preset. Type a value with its unit, or use the arrow keys. A bare number is in MHz or ms. |
| Spectrum | Click for a marker and drag it to move it. Drag across the plot to look closer, then "Sweep this range" to measure that part. |
| Waterfall | The last sweeps, newest at the top. |
| Traces | Max hold, min hold and average, a reference trace to compare with, and formulas such as `A - R`. |
| Markers | Up to 6, with differences and noise per hertz, and a table of peaks. |
| Limits | Upper and lower limit lines with pass or fail, and editable band labels. |
| Measure | Channel power, occupied bandwidth, signal bandwidth and harmonics. |
| Scan | Joins up to 250 sweeps into one spectrum of up to 100,001 points. |
| Files | Records every sweep, and plays recordings back with all the same tools. |

"Read from" chooses the trace that markers, peaks, limits and measurements use.

## Is it safe for the instrument?

- It sends only the commands listed in
  [commands.go](../pkg/analyzer/commands.go): normal settings, a sweep, and queries.
  It cannot send calibration or storage commands. It refuses negative frequencies,
  because a center frequency of −37 Hz unlocks the calibration commands.
- It never sets the attenuator below 10 dB on a real instrument. That does not make
  every signal safe: keep to the input limits on the front panel.
- Connecting switches to single sweeps, a cleared trace A and levels in dBm. Your
  other settings stay.
- Changing a setting during a sweep with more than 2 seconds left stops that sweep.
  The analyzer can only do that with a preset, so the program then restores the
  settings on the left. Others, such as the instrument's own markers, are lost.
- "Use the front panel" gives control to the knobs and keys. Stopping the program
  with Ctrl+C does the same.

## Accuracy

- One sweep has 401 points, so a frequency reading is only as exact as the distance
  between them. Narrow the span, or use a wide scan.
- Levels are what the analyzer reports, in steps of 0.01 dB.
- Channel power assumes a noise bandwidth of 1.128 × the resolution bandwidth. Use
  the sample detector for noise and modulated signals. With the peak detector they
  read too high.
- The average is of power, not of decibels.
- The band labels show common uses in ITU Region 1. Check them against the national
  table.

## Files

A recording is text, one JSON object per line: a header, a line with `settings` when
they change, and a line with `t` (milliseconds since 1970) and `levels` (dBm) for
each sweep. A sweep takes about 3 kB.

## How it is made

| Part | Job |
|---|---|
| [pkg/gpib](../pkg/gpib/gpib.go) | Sends and receives messages: Prologix and AR488, or VISA on Windows |
| [pkg/analyzer](../pkg/analyzer/analyzer.go) | Settings and sweeps; the list of allowed commands |
| [pkg/saweb](../pkg/saweb/engine.go) | Sweeps continuously, sends each trace to the page, records, scans |
| [ui](../ui/src/routes/+page.svelte) | The page. All calculations are in [ui/src/lib/sa](../ui/src/lib/sa/) and have tests |

`make test-ui` checks the page. While working on it, run `make web` and, in `ui/`,
`bun run dev`, which passes requests on to the running `saweb`.
