# Saving the trace

[trace859x.py](trace859x.py) reads the trace that is on the screen, with its
settings, and writes three files: CSV, JSON and a PNG plot. It works on the real
8593E and on the emulator.

To watch the trace live, change settings and measure, use the browser interface
instead: [docs/WEB_UI.md](../../docs/WEB_UI.md).

## Real instrument

| Connection | Install | Command |
|---|---|---|
| NI GPIB-USB-HS on Windows | `python -m pip install pyvisa matplotlib` | `python trace859x.py --visa GPIB0::7::INSTR` |
| Prologix or AR488 on USB | `python -m pip install pyserial matplotlib` | `python trace859x.py --prologix COM5` |
| Prologix on Ethernet | `python -m pip install matplotlib` | `python trace859x.py --prologix 192.168.1.50` |
| NI GPIB-USB-HS on Linux | `python3 -m pip install matplotlib` | `python3 trace859x.py --linux-gpib` |

Address 7 is assumed; use `--addr` for another one. On a Mac or Linux the serial
port looks like `/dev/cu.usbserial-A1` or `/dev/ttyUSB0`.

**What has been tried:** on 2026-07-26 the 8593E answered `TRA?;` with 401 points
through the NI adapter on Windows, using `probe859x.py`. This script has not yet
run on the real instrument. The Prologix path is tested against the emulator
only. On Linux the NI adapter still refuses to send data, see
[BENCH_STATUS.md](BENCH_STATUS.md).

## Emulator

```bash
make trace                          # start one, save its trace in traces/
make gui GPIB=127.0.0.1:1234        # or open the window with its HP-IB on a port,
make trace GPIB=127.0.0.1:1234      # and save what it shows
```

The port speaks the Prologix command set, so other programs written for that
adapter work too. The emulator is at address 18.

## What it reads

- The traces on screen, or those named with `--traces AB`.
- 401 points per trace. Point *n* (from 0) is at start + *n* × span / 400. At zero
  span the first column is time.
- Levels in the unit set on the instrument. On the linear scale the script reads
  raw units and converts them, because the manual allows `TDF P` only on the log
  scale. The plot then shows percent of the reference level, as the screen does.
- Frequency and level offsets are already included.

It does not stop the sweep. During a slow sweep, the points right of the sweep
position are from the previous one.

## Is it safe for the instrument?

It sends only queries, plus `TDF`, which sets the format of trace replies. `TDF`
is left at its preset value. The script refuses to send anything else, so it
cannot reach the calibration commands. When it finishes, the front panel works
again.

## Other ways out

- **Plot output:** `GETPLOT` sends the whole screen as HP-GL. Not tried.
- **User memory:** `USTATE?` includes the saved traces, see
  [GPIB_MEMORY_ACCESS.md](GPIB_MEMORY_ACCESS.md).
- **RS-232:** needs option 023 or 043 in place of the HP-IB board. The same
  commands should work, but nothing here supports it.
