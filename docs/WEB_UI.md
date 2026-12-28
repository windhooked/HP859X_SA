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
transmitter that keys on and off, digital transmitters, sensors, aircraft and a pager
transmitter with made-up messages, and a hopping signal. A simulated radio receiver is
connected to its IF output, so everything under
[Listen to a signal](#listen-to-a-signal) works too.

| Transmitter | At |
|---|---|
| BPSK, 9600 symbols per second | 401.5 MHz |
| QPSK, 72,000 | 137.1 MHz |
| π/4-DQPSK, 18,000 | 392.5 MHz |
| 8PSK, 50,000 | 1545 MHz |
| 16QAM, 100,000 | 860 MHz |
| 64QAM, 200,000 | 855 MHz |
| 2FSK, 38,400 | 915 MHz |
| 4FSK, 4800 | 446.1 MHz |
| OOK, 2000 | 315 MHz |
| Two outdoor sensors | 433.92 and 433.95 MHz |
| An indoor sensor | 868.3 MHz |
| Three aircraft | 1090 MHz |
| Pagers | 439.9875 MHz |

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

### Measure a digital signal

The "Digital" tab on the right shows how good a digital signal is, as a vector signal
analyzer does.

![A 16QAM signal](../screens/web_digital.png)

1. Click on the signal in the spectrum, or enter its frequency.
2. Press "Identify". It needs half a second of the signal, sets the modulation, symbol
   rate, filter and frequency, and starts to measure. If you know these already, enter
   them and switch on "Measure the signal".
3. For the IF output, set "Reference" just above the signal, as for listening.

| Modulation | What is shown |
|---|---|
| BPSK, QPSK, π/4-DQPSK, 8PSK, 16QAM, 64QAM | constellation, with crosses where the symbols should be; eye diagrams of I and Q; error vector; symbol rate; frequency offset |
| 2FSK, 4FSK | eye diagram of the frequency; error; symbol rate; frequency offset; deviation |
| On-off keying (OOK) | eye diagram of the level; error; symbol rate; how far "off" is below "on" |

- The error is in percent: for the PSK and QAM kinds of the average symbol, for the
  others of the outer symbols' distance from the middle.
- Symbol rates go from 300 per second up to 960,000 for PSK and QAM and 300,000 for the
  others, at the full width of the band.
- "Roll-off" is a property of the transmitter's filter. "Identify" tries 0.2, 0.25, 0.35
  and 0.5 and takes the nearest. With another value, such as 0.6, enter it yourself, or
  the error reads a little too high.
- The signal must be sending all the time. Short bursts, spread spectrum and signals with
  many carriers, such as OFDM (Wi-Fi, LTE, digital television), are not recognised.
- This measures the signal and does not show its data. For that, see
  [Decode data](#decode-data).
- The analyzer and the receiver add errors of their own, so a small error says that all
  three are good. How large theirs is with real hardware is not known yet.

### Decode data

The "Data" tab on the right turns known kinds of transmissions into messages.

![Aircraft at 1090 MHz](../screens/web_data.png)

Choose what to decode and press one of the frequencies there, or tune yourself and press
"Start decoding". The messages appear below the spectrum. "Save as CSV" keeps them; the
server forgets them when it ends.

| Kind | What it decodes | Needs |
|---|---|---|
| Sensors | weather stations, thermometers, tyre pressure sensors, remote controls and other small devices, anywhere in the band on display | [rtl_433](https://github.com/merbanan/rtl_433) |
| Aircraft | flight, place, height and speed that aircraft report at 1090 MHz (ADS-B) | [dump1090-fa](https://github.com/flightaware/dump1090) |
| Pagers | POCSAG messages at 512, 1200 and 2400 bit/s, at the frequency listened to | nothing |

The programs must be on the computer that runs `saweb`, where it finds them by name:

- **Raspberry Pi:** `sudo apt install rtl-433`. For `dump1090-fa`, first add
  [FlightAware's package source](https://www.flightaware.com/adsb/piaware/install), then
  `sudo apt install dump1090-fa`. That package also starts its own service, which would
  take the RTL-SDR for itself: `sudo systemctl disable --now dump1090-fa`.
- **Mac:** `brew install rtl_433 dump1090-fa`.

Good to know:

- The antenna input receives sensors and aircraft better than the analyzer does. Use the
  IF output for signals on the bench.
- With the IF output, set "Reference" just above the signal. `rtl_433` needs signals that
  are not more than about 25 dB below full scale.
- `rtl_433` can report one sensor under two names, because it cannot tell some models
  apart. It can also miss the first messages while it adapts to the level.
- Pager messages can be private, and in many countries you may not listen to, keep or
  pass on messages for others. The laws about aircraft and sensors differ too.

### Follow satellites

Satellites in low orbits are above the horizon for about 5 to 20 minutes at a time, and
their speed moves their frequency: by up to 3 kHz at 137 MHz and 10 kHz at 435 MHz. The
"Satellites" tab on the right shows when they pass and takes that shift away.

![A pass of a test satellite](../screens/web_satellites.png)

1. Enter the position of your antenna. A tenth of a degree is close enough.
2. Press "Get them" for the orbits and frequencies. `saweb` fetches them from
   [CelesTrak](https://celestrak.org) and [SatNOGS DB](https://db.satnogs.org), only
   when you press that; it takes about half a minute. Your position stays on your computer. Get new ones every few
   days, because orbits change.
3. Choose a pass in the list below the spectrum. The search box takes a name, a kind of
   signal or a frequency, such as `iss` or `lrpt 137.9`. The circle shows the way of the
   satellite over the sky, with straight up in the middle.
4. With the receiver on, press one of the signals. The receiver tunes there and follows.
   Sound, digital measurements, decoders and recordings all get the corrected signal.
5. "Record this pass" waits for the satellite to rise, records until it sets, and then
   switches itself off.

Good to know:

- Use the antenna input with a suitable antenna. The analyzer is too noisy for most
  satellites; its IF output is for strong signals and for frequencies above 1766 MHz.
- The clock of the computer that runs `saweb` must be right to about a second. The page
  warns if it differs from yours. A Raspberry Pi has no clock of its own without a
  network, except for a model 5 with a battery.
- Choose a width of 240 kHz for a recording: a pass of 15 minutes then takes 430 MB. At
  2.4 MHz it reaches the limit of 3 GB after 10 minutes.
- The list has the satellites in CelesTrak's groups for space stations, weather and
  amateur radio that have a known frequency. SatNOGS DB is made by volunteers, so some
  signals in it are no longer sent.
- Satellites that need more than 225 minutes for a turn, such as the geostationary ones,
  are not listed. Those stand nearly still: tune to them as to any other signal.
- The analog weather pictures of NOAA-15, 18 and 19 at 137 MHz ended in 2025. The
  METEOR-M satellites send digital ones (LRPT). `saweb` does not make pictures of them;
  [SatDump](https://www.satdump.org) should do that from a recording (not tried yet):

  ```bash
  satdump meteor_m2-x_lrpt baseband sadata/iq/NAME.sigmf-data pictures --samplerate 240000 --baseband_format cu8
  ```

The emulator has eight satellites of its own, TEST-1 to TEST-8, one of which is always
up. They send a tune or data, and are received at 0° N, 0° E, which is the emulator's
position until you enter another.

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

**What has been tried:** the simulated receiver only, on both inputs, in all modes and with
all digital modulations, and with simulated sensors, aircraft, pagers and satellites.
The passes of 160 real satellites agree with another program within 0.2 seconds. No
RTL-SDR has been connected yet, and `saweb` has not run on a Raspberry Pi. That the IF of
a real analyzer is mirrored follows from its frequency plan and still needs a check. On
an Apple M3 Pro `saweb` takes 5 to 8% of one processor core for the receiver at the full
width, and about 12% while it measures a digital signal; a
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

The folder `satellites` has the position of the antenna and the last orbits and
frequencies. To use `saweb` where there is no internet, copy `satellites.json` there.

## How it is made

| Part | Job |
|---|---|
| [pkg/gpib](../pkg/gpib/gpib.go) | Sends and receives messages: Prologix and AR488, or VISA on Windows |
| [pkg/analyzer](../pkg/analyzer/analyzer.go) | Settings and sweeps; the list of allowed commands |
| [pkg/rtltcp](../pkg/rtltcp/rtltcp.go) | Starts and controls the RTL-SDR; also a simulated one |
| [pkg/sdr](../pkg/sdr/sdr.go) | Turns the receiver's samples into spectra and sound; [measures](../pkg/sdr/digital.go) and [identifies](../pkg/sdr/identify.go) digital signals |
| [pkg/decode](../pkg/decode/decode.go) | Decodes pagers, and runs `rtl_433` and `dump1090` for sensors and aircraft |
| [pkg/orbit](../pkg/orbit/sgp4.go) | Predicts where satellites are and when they pass |
| [pkg/saweb](../pkg/saweb/engine.go) | Sweeps continuously, sends each trace to the page, records, scans |
| [ui](../ui/src/routes/+page.svelte) | The page. All calculations are in [ui/src/lib/sa](../ui/src/lib/sa/) and have tests |

`make test-ui` checks the page. While working on it, run `make web` and, in `ui/`,
`bun run dev`, which passes requests on to the running `saweb`.
