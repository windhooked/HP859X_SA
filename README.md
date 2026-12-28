# HP 859x spectrum analyzer: emulator, browser interface and firmware notes

The HP/Agilent 8590 series are spectrum analyzers from the 1980s and 1990s, built
around a Motorola 68000. This project has three parts:

- **An emulator** that starts the original firmware (98.06.15 or 94.08.22) and runs it: the
  screen, the menus, the sweeps and the HP-IB (GPIB) connector.
- **A browser interface** that controls the analyzer and shows, records and measures
  its trace. It works with the emulator, and is made for the real instrument too.
- **Documentation** of the hardware and the firmware, worked out from the ROMs, the
  service manuals and a real 8593E.

![The browser interface with the emulator](screens/web_ui.png)

## Try it

You need [Go](https://go.dev) 1.25 or newer, a C compiler and [Bun](https://bun.sh).

```bash
git clone https://github.com/windhooked/HP859X_SA
cd HP859X_SA
make web        # then open http://127.0.0.1:8593
```

This starts the emulator with test signals on its input.
[docs/WEB_UI.md](docs/WEB_UI.md) describes everything the page can do. With an RTL-SDR
radio receiver on the analyzer's IF output it can also
[play and record signals](docs/WEB_UI.md#listen-to-a-signal) and
[measure digital modulation](docs/WEB_UI.md#measure-a-digital-signal),
[decode sensors, aircraft and pagers](docs/WEB_UI.md#decode-data) and
[follow satellites](docs/WEB_UI.md#follow-satellites); the emulator simulates all of
these.

To see the instrument's own screen in a window and press its keys, run `make gui`
(no Bun needed). To run the older firmware 94.08.22 instead of 98.06.15, add
`ROM_DIR="hp8593a_eeproms/Firmwares/extracted/Rev. H 94.08.22"` to any `make` command. On Linux, first install the
[libraries for Ebitengine](https://ebitengine.org/en/documents/install.html). Click the
keys beside the screen, and turn the mouse wheel for the knob. Your keyboard works as the
instrument's external keyboard: [docs/KEYBOARD_MAP.md](docs/KEYBOARD_MAP.md).

![The instrument's screen, drawn by the original firmware, and its front panel](screens/gui_panel.png)

## Use it with a real analyzer

The browser interface connects through a Prologix or AR488 adapter, or through a
National Instruments adapter on Windows:
[how to connect](docs/WEB_UI.md#connect-the-real-analyzer). It sends only normal
settings, sweeps and queries, never calibration or storage commands.

**It has not run on a real instrument yet**, only on the emulator. If you try it, watch
the instrument's screen and check a known signal first.

To save one trace as CSV, JSON and a picture, there is also a Python script:
[pkg/859x/TRACE_CAPTURE.md](pkg/859x/TRACE_CAPTURE.md).

To save the calibration memory and firmware ROM of an instrument, see
[pkg/859x/GPIB_MEMORY_ACCESS.md](pkg/859x/GPIB_MEMORY_ACCESS.md).

## What works in the emulator

| Part | State |
|---|---|
| Start-up | The self-test passes and the firmware reaches its normal screen |
| Screen, menus and softkeys | Work |
| Sweeps | Follow frequency, span, bandwidth, reference level and scale, and take the time they are set to |
| HP-IB | Commands and queries work, through a network port that acts like a Prologix adapter |
| Calibration data | A `CAL DUMP` from a real instrument can be loaded |
| Option cards | Memory card, tracking generator, fast ADC, TV trigger, quasi-peak, time gate and narrow bandwidths are modelled |

`OVEN COLD` shows for the first 5 minutes, as it does on a real instrument.

## Documentation

| Read this | For |
|---|---|
| [docs/HARDWARE.md](docs/HARDWARE.md) | Every register and address the firmware uses |
| [docs/COMMAND_REFERENCE.md](docs/COMMAND_REFERENCE.md) | All 853 commands in the ROM's command table, including the undocumented ones, with their routines and scripts |
| [docs/A7_ANALOG_IO_BUS.md](docs/A7_ANALOG_IO_BUS.md) | How the firmware sets the analog hardware |
| [docs/HPIB_9914.md](docs/HPIB_9914.md) | The HP-IB interface |
| [docs/HD63484_DRAWING_COMMANDS.md](docs/HD63484_DRAWING_COMMANDS.md) | The display chip |
| [docs/rom_analysis.md](docs/rom_analysis.md) | The structure of the firmware |
| [docs/DEBUGGING.md](docs/DEBUGGING.md) | Running the firmware under GDB |
| [docs/ASSESSMENT_AND_MODERNIZATION.md](docs/ASSESSMENT_AND_MODERNIZATION.md) | Ways to modernize the instrument |

Some notes in `docs/` record earlier attempts and have since been corrected.
[CLAUDE.md](CLAUDE.md) has the current state in most detail.

## Work on the code

`make help` lists every target. `make check` runs the formatting check, the build and
the short tests; `make test` runs everything. Both need the
[Unicorn](https://www.unicorn-engine.org) library (`brew install unicorn` on a Mac).
Without it, use `make test-fast`. The tools in `cmd/` are listed in
[cmd/README.md](cmd/README.md).

The 68000 core is [Musashi](https://github.com/kstenerud/Musashi) by Karl Stenerud, in
`third_party/musashi`.

## License

You may use, change and share this project for any noncommercial purpose, under the
[PolyForm Noncommercial License 1.0.0](LICENSE.md). For commercial use, ask first by
opening an [issue](https://github.com/windhooked/HP859X_SA/issues).

The HP firmware and manuals are not covered: they belong to their owners. Musashi and
the parts taken from MAME and shadcn-svelte have their own licenses.
[NOTICE.md](NOTICE.md) has the details.
