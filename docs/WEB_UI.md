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

The emulator gets test signals on its input: radio stations that play a tune, a
transmitter that keys on and off, and a hopping signal. A simulated radio receiver is
connected to its IF output, so everything under
[Listen to a signal](#listen-to-a-signal) works too.

| Option | What it does |
|---|---|
| `make web CAL=pkg/859x/bench/data/cal/cal_dump.txt` | Loads a `CAL DUMP` capture. The emulated hardware then has that instrument's errors, and the firmware corrects them. |
| `make web LISTEN=127.0.0.1:9000` | Serves the page on another port. |
| `make web RECEIVER=usb` | Uses a real RTL-SDR instead of the simulated receiver. |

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

## Listen to a signal

The analyzer measures signals but cannot play them. An RTL-SDR, a small radio receiver
for USB, can. "Receiver" at the top of the page shows what it receives, as a spectrum
and a waterfall, plays it, and records it.

![The receiver on a radio station](../screens/web_receiver.png)

There are two ways to connect it:

| Input | How it works | Range |
|---|---|---|
| Analyzer, IF output | The analyzer stands still at a frequency and moves the 2 to 3 MHz around it to 21.4 MHz, where the receiver listens. | that of the analyzer |
| Antenna | The receiver works by itself, and the analyzer keeps sweeping. | 0.5 to 1766 MHz |

The analyzer is about 30 dB noisier than a good receiver, so use an antenna on the
receiver for weak signals below 1766 MHz.

### Use it

1. In the analyzer view, put the signal at the center and press "Receive at the
   center". The sweep stops, and the page changes to the receiver.
2. Set "Reference" just above the level of the signal. The IF output is then strongest.
3. Choose the mode, click on the signal in the spectrum, and press "Listen".
4. Press "Switch off" when done. The analyzer gets its frequencies and bandwidth back
   and sweeps again.

| Mode | For |
|---|---|
| FM, wide | broadcast stations, in mono |
| FM, narrow | two-way radios |
| AM | aircraft, medium and short wave |
| Upper and lower sideband | amateur radio, ships |

- "Squelch" keeps silence while there is no signal.
- "Turn the band around" is on for the IF output, because the IF is a mirror image: a
  signal above the center comes out below 21.4 MHz. If signals move the wrong way when
  you tune, switch it off.
- For sideband, tune by ear: neither the analyzer nor the receiver is exact to a few Hz.
- "Record" keeps the whole band as received, up to 288 MB a minute and at most 3 GB.
  The download is one file in the [SigMF](https://sigmf.org) format, with the
  frequencies the right way around.

### Connect it

You need an RTL-SDR; this was made for the RTL-SDR Blog V4. For the IF output also:

- a cable from `AUX IF OUTPUT` on the rear panel (BNC) to the receiver (SMA);
- an attenuator of 20 dB, 50 Ω. The output gives up to −10 dBm for a signal at the
  reference level, and more above it, which is too much for the receiver;
- a DC block. The receiver can put 4.5 V on its connector to power an antenna
  amplifier. `saweb` switches that off and never on, but another program could switch
  it on, and a receiver that was set to force it on ignores `saweb`.

On the computer that runs `saweb`, install
[the driver from RTL-SDR Blog](https://github.com/rtlsdrblog/rtl-sdr-blog). The V4 needs
that version; follow its README, which also has the steps for a Raspberry Pi. Then:

```bash
saweb -prologix /dev/ttyUSB0 -receiver usb
```

`saweb` starts the driver's `rtl_tcp` program when you switch the receiver on, and ends
it when you switch it off. For a receiver on another computer, start `rtl_tcp` there and
give its address, such as `-receiver 192.168.1.51:1234`.

**What has been tried:** the simulated receiver only, on both inputs and in all modes. No
RTL-SDR has been connected yet, and `saweb` has not run on a Raspberry Pi. That the IF of
a real analyzer is mirrored follows from its frequency plan and still needs a check. On
an Apple M3 Pro the receiver takes about 5% of one processor core at the full width; a
Raspberry Pi 4 or 5 should keep up. If the sound breaks up, choose a smaller width.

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

A recording from the receiver is in the folder `iq`: the samples in a `.sigmf-data` file
(a byte for I and one for Q, 127.5 being zero) and their description in a `.sigmf-meta`
file. The page downloads both as one `.sigmf` archive.

## How it is made

| Part | Job |
|---|---|
| [pkg/gpib](../pkg/gpib/gpib.go) | Sends and receives messages: Prologix and AR488, or VISA on Windows |
| [pkg/analyzer](../pkg/analyzer/analyzer.go) | Settings and sweeps; the list of allowed commands |
| [pkg/rtltcp](../pkg/rtltcp/rtltcp.go) | Starts and controls the RTL-SDR; also a simulated one |
| [pkg/sdr](../pkg/sdr/sdr.go) | Turns the receiver's samples into spectra and sound |
| [pkg/saweb](../pkg/saweb/engine.go) | Sweeps continuously, sends each trace to the page, records, scans |
| [ui](../ui/src/routes/+page.svelte) | The page. All calculations are in [ui/src/lib/sa](../ui/src/lib/sa/) and have tests |

`make test-ui` checks the page. While working on it, run `make web` and, in `ui/`,
`bun run dev`, which passes requests on to the running `saweb`.
