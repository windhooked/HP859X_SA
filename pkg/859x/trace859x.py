#!/usr/bin/env python3
"""trace859x.py - save the trace on an HP/Agilent 859x screen as CSV, JSON and PNG.

Reads what the instrument is showing now, with the settings that go with it. It
works on the real instrument and on the emulator in this repository.

    python3 trace859x.py --visa GPIB0::7::INSTR         # NI adapter on Windows
    python3 trace859x.py --linux-gpib                   # NI adapter on Linux
    python3 trace859x.py --prologix COM5                # Prologix or AR488, USB
    python3 trace859x.py --prologix 192.168.1.50        # Prologix, Ethernet
    python3 trace859x.py --emulator                     # start the emulator, read it
    python3 trace859x.py --emulator 127.0.0.1:1234      # an emulator already running

Needs Python 3.8. Extra packages, only for what you use:
    pyvisa      --visa
    pyserial    --prologix on a serial port
    matplotlib  the PNG (without it you still get CSV and JSON)

It cannot change a measurement or the calibration. It sends only the queries in
SETTINGS and `TRA?`, plus `TDF`, which picks the format of trace replies and is
left at its preset value, TDF P. Any other command is refused. The instrument
goes back to front-panel control at the end.
"""
import argparse
import csv
import datetime
import json
import math
import os
import re
import subprocess
import sys

POINTS = 401
FULL_SCALE = 8000  # the reference level in measurement units (TDF M)
TOP_DIVISIONS = 8

# name -> query. All documented, except TRSTAT?, which the bench confirmed.
SETTINGS = {
    "center_hz": "CF?;", "span_hz": "SP?;", "start_hz": "FA?;", "stop_hz": "FB?;",
    "freq_offset_hz": "FOFFSET?;",
    "ref_level": "RL?;", "ref_offset_db": "ROFFSET?;", "db_per_div": "LG?;",
    "attenuation_db": "AT?;", "rbw_hz": "RB?;", "vbw_hz": "VB?;", "sweep_time_s": "ST?;",
    "units": "AUNITS?;", "detector": "DET?;", "title": "TITLE?;", "trace_modes": "TRSTAT?;",
    "id": "ID?;", "serial": "SER?;", "firmware": "REV?;",
}
TEXT = {"units", "detector", "title", "trace_modes", "id", "serial", "firmware"}
# Read again after the traces: if one changed, somebody turned a knob meanwhile.
RECHECK = ("start_hz", "stop_hz", "ref_level", "db_per_div", "units")
ALLOWED = set(SETTINGS.values()) | {"TDF P;", "TDF M;", "TRA?;", "TRB?;", "TRC?;"}


class BusError(Exception):
    pass


# --- connections: each has write(str), read(size) -> bytes and close() ---------
# size is the least number of bytes to expect. Only the Prologix adapter needs it,
# for binary data: there the byte that marks the end can also occur in the data.

class Visa:
    """NI-VISA (or any VISA library) through pyvisa."""

    def __init__(self, resource):
        try:
            import pyvisa
        except ImportError:
            raise BusError("--visa needs pyvisa: python -m pip install pyvisa")
        self.pyvisa = pyvisa
        self.rm = pyvisa.ResourceManager()
        self.resource = resource
        self.dev = None
        try:
            self._open()
            self.write("ID?;")
            self.read()
        except (pyvisa.errors.VisaIOError, BusError):
            # The NI GPIB-USB-HS does not take control of the bus by itself.
            # Every address then fails, until an interface clear.
            print("no answer: sending an interface clear and trying again")
            board = resource.split("::")[0]
            if self.dev:
                self.dev.close()
            try:
                self.rm.open_resource(board + "::INTFC").send_ifc()
                self._open()
            except pyvisa.errors.VisaIOError as e:
                raise BusError(f"cannot open {resource}: {e}")

    def _open(self):
        self.dev = self.rm.open_resource(self.resource)
        self.dev.timeout = 10000
        self.dev.read_termination = None  # a reply ends with EOI, not a line feed

    def _do(self, f, *a):
        try:
            return f(*a)
        except self.pyvisa.errors.VisaIOError as e:
            raise BusError(str(e))

    def write(self, cmd):
        self._do(self.dev.write_raw, cmd.encode("ascii"))

    def read(self, size=0):
        return self._do(self.dev.read_raw)

    def close(self):
        try:
            self.dev.control_ren(self.pyvisa.constants.RENLineOperation.address_gtl)
        except Exception:
            print("could not return the instrument to local: press LOCAL on it")
        self.dev.close()


class LinuxGpib:
    """linux-gpib, through the ctypes wrapper of gpibprobe_linux.py."""

    def __init__(self, addr):
        sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
        import gpibprobe_linux
        try:
            self.g = gpibprobe_linux.Gpib()
        except OSError as e:
            raise BusError(f"linux-gpib is not installed: {e}")
        if not self.g.setup():
            raise BusError("the adapter did not take control of the bus: " + self.g.decode())
        self.ud = self.g.open(addr)

    def _check(self, what):
        if self.g.sta & 0x8000:
            raise BusError(f"{what} failed: {self.g.decode()}")

    def write(self, cmd):
        b = cmd.encode("ascii")
        self.g.lib.ibwrt(self.ud, b, len(b))
        self._check(f"sending {cmd}")

    def read(self, size=0):
        import ctypes
        out = b""
        while True:
            buf = ctypes.create_string_buffer(16384)
            self.g.lib.ibrd(self.ud, buf, len(buf))
            self._check("reading the reply")
            out += buf.raw[:self.g.cnt]
            if self.g.sta & 0x2000:  # END
                return out

    def close(self):
        self.g.lib.ibloc(self.ud)
        self.g.lib.ibonl(self.ud, 0)


class Prologix:
    """Prologix GPIB-USB, GPIB-ETHERNET, AR488, or the emulator."""

    EOT = 4  # the adapter adds this byte where the instrument asserted EOI

    def __init__(self, where, addr):
        port = re.fullmatch(r"([\w.-]+|\[[0-9a-fA-F:]+\]):(\d+)", where)
        network = port or re.fullmatch(r"\d+(\.\d+){3}", where)
        try:
            if network:
                import socket
                host, tcp = (port[1].strip("[]"), int(port[2])) if port else (where, 1234)
                self.sock = socket.create_connection((host, tcp), timeout=10)
                self.recv, self.sendall = self._recv_net, self.sock.sendall
                self.shut = self.sock.close
            else:
                self._open_serial(where)
        except OSError as e:
            raise BusError(f"cannot open {where}: {e}")
        # savecfg 0 first: the rest must not wear out the adapter's memory.
        for c in ("savecfg 0", "mode 1", "auto 0", f"addr {addr}", "eoi 1", "eos 3",
                  "read_tmo_ms 3000", f"eot_char {self.EOT}", "eot_enable 1", "ifc"):
            self._adapter(c)

    def _open_serial(self, name):
        try:
            import serial
        except ImportError:
            raise BusError("a serial adapter needs pyserial: python -m pip install pyserial")
        import time
        self.port = serial.Serial(name, 115200, timeout=10, write_timeout=10)
        time.sleep(2)  # Arduino-based adapters restart when the port opens
        self.port.reset_input_buffer()
        self.recv, self.sendall = self._recv_serial, self.port.write
        self.shut = self.port.close

    def _recv_net(self):
        import socket
        try:
            return self.sock.recv(65536)
        except socket.timeout:
            return b""

    def _recv_serial(self):
        return self.port.read(max(1, self.port.in_waiting))

    def _adapter(self, cmd):
        self.sendall(f"++{cmd}\n".encode("ascii"))

    def write(self, cmd):
        self.sendall(cmd.encode("ascii") + b"\n")

    def read(self, size=0):
        self._adapter("read eoi")
        out = bytearray()
        while len(out) <= size or out[-1] != self.EOT:
            got = self.recv()
            if not got:
                raise BusError("no answer: check the address, the cable and the power"
                               if not out else f"the reply stopped after {len(out)} bytes")
            out += got
        return bytes(out[:-1])

    def flush(self):
        """Drop what is left of an earlier reply."""
        import time
        time.sleep(0.5)
        if hasattr(self, "sock"):
            self.sock.setblocking(False)
            try:
                while self.sock.recv(65536):
                    pass
            except BlockingIOError:
                pass
            finally:
                self.sock.settimeout(10)
        else:
            self.port.reset_input_buffer()

    def close(self):
        self._adapter("loc")
        self.shut()


class Emulator(Prologix):
    """The emulator: one that is running, or a new one for this capture."""

    def __init__(self, where, addr):
        self.proc = None
        if where == "start":
            where = self._start()
        try:
            super().__init__(where, addr)
        except BaseException:
            self._stop()
            raise

    def _start(self):
        root = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..")
        exe = os.path.join("bin", "gpibserver" + (".exe" if os.name == "nt" else ""))
        print("starting the emulator...")
        try:
            subprocess.run(["go", "build", "-o", exe, "./cmd/gpibserver"], cwd=root, check=True)
        except (OSError, subprocess.CalledProcessError) as e:
            raise BusError(f"cannot build the emulator: {e}")
        self.proc = subprocess.Popen([os.path.join(root, exe), "-addr", "127.0.0.1:0"],
                                     cwd=root, stderr=subprocess.PIPE, text=True)
        said = []
        for line in self.proc.stderr:
            m = re.search(r"listening on (\S+)", line)
            if m:
                return m[1]
            said.append(line)
        raise BusError("the emulator did not start: " + "".join(said).strip())

    def _stop(self):
        if self.proc:
            self.proc.terminate()
            self.proc.wait()
            self.proc.stderr.close()

    def close(self):
        super().close()
        self._stop()


# --- the capture ----------------------------------------------------------------

def ask(bus, cmd):
    send(bus, cmd)
    return bus.read().decode("ascii", "replace").strip()


def send(bus, cmd):
    if cmd not in ALLOWED:
        raise ValueError(f"refusing to send {cmd!r}")
    bus.write(cmd)


def number(text, what):
    try:
        return float(text)
    except ValueError:
        raise BusError(f"{what}: expected a number, got {text[:40]!r}")


def parse_trace(text):
    """Split a trace reply. Firmware versions use commas or line ends."""
    v = [number(x, "trace") for x in re.split(r"[,\s]+", text.strip()) if x]
    if len(v) != POINTS:
        raise BusError(f"expected {POINTS} trace points, got {len(v)}")
    return v


def linear_levels(raw, ref, units):
    """Convert measurement units to levels for the linear (LN) scale, where the
    screen shows voltage: 0 at the bottom and the reference level at the top."""
    out = []
    for r in raw:
        x = r / FULL_SCALE
        if units == "V":
            out.append(float(f"{ref * x:.6g}"))
        elif units == "W":
            out.append(float(f"{ref * x * x:.6g}"))
        else:  # the dB units; no signal at all has no level
            out.append(round(ref + 20 * math.log10(x), 2) if x > 0 else None)
    return out


def x_axis(s):
    """Position of each point: frequency in Hz, or time in seconds at zero span."""
    n = POINTS - 1
    if s["span_hz"] == 0:
        return [round(i * s["sweep_time_s"] / n, 9) for i in range(POINTS)]
    step = (s["stop_hz"] - s["start_hz"]) / n
    return [round(s["start_hz"] + i * step, 1) for i in range(POINTS)]


def displayed(modes):
    """Letters of the traces on screen, from e.g. 'CLRW A;BLANK B;BLANK C;'."""
    found = re.findall(r"(\w+) ([ABC])\b", modes)
    return [t for mode, t in found if mode != "BLANK"] if found else ["A"]


def read_settings(bus, names):
    s = {}
    for name in names:
        r = ask(bus, SETTINGS[name])
        s[name] = r if name in TEXT else number(r, SETTINGS[name])
    return s


def capture(bus, traces=None):
    """Read the settings and traces. Returns a dict that json can write."""
    ident = ask(bus, SETTINGS["id"])
    if not re.search(r"859\d", ident):
        raise BusError(f"this is not an 859x: ID? returned {ident[:40]!r}")
    for _ in range(3):
        s = read_settings(bus, SETTINGS)
        # The 859x ignores a command it does not know and returns some other
        # number, so check that the frequencies agree with each other.
        if abs(s["stop_hz"] - s["start_hz"] - s["span_hz"]) > max(1e-3 * s["span_hz"], 10):
            raise BusError("start, stop and span do not agree: "
                           f"{s['start_hz']}, {s['stop_hz']}, {s['span_hz']}")
        linear = s["db_per_div"] == 0
        which = traces or displayed(s["trace_modes"])
        if not which:
            raise BusError("no trace is on screen (all are blanked): choose one with --traces")
        levels = {}
        # The manual allows TDF P only on the log scale.
        send(bus, "TDF M;" if linear else "TDF P;")
        try:
            for t in which:
                v = parse_trace(ask(bus, f"TR{t}?;"))
                levels[t] = linear_levels(v, s["ref_level"], s["units"]) if linear else v
        finally:
            send(bus, "TDF P;")
        if read_settings(bus, RECHECK) == {k: s[k] for k in RECHECK}:
            break
        print("the settings changed while reading: trying again")
    else:
        raise BusError("the settings keep changing while the trace is read")
    return {
        "captured": datetime.datetime.now().astimezone().isoformat(timespec="seconds"),
        "settings": s,
        "scale": "linear" if linear else "log",
        "x_unit": "s" if s["span_hz"] == 0 else "Hz",
        "x": x_axis(s),
        "level_unit": s["units"],
        "traces": levels,
    }


# --- output -----------------------------------------------------------------------

def write_csv(cap, path):
    with open(path, "w", newline="", encoding="utf-8") as f:
        f.write(f"# captured: {cap['captured']}\n# scale: {cap['scale']}\n")
        for k, v in cap["settings"].items():
            f.write(f"# {k}: {int(v) if isinstance(v, float) and v.is_integer() else v}\n")
        w = csv.writer(f)
        unit = cap["level_unit"].lower()
        w.writerow(["time_s" if cap["x_unit"] == "s" else "frequency_hz"]
                   + [f"trace_{t.lower()}_{unit}" for t in cap["traces"]])
        for row in zip(cap["x"], *cap["traces"].values()):
            w.writerow(["" if v is None else v for v in row])


def write_json(cap, path):
    with open(path, "w", encoding="utf-8") as f:
        json.dump(cap, f, indent=1)
        f.write("\n")


def si(v, unit):
    """1450000000, 'Hz' -> '1.45 GHz'."""
    if v == 0:
        return f"0 {unit}"
    for scale, prefix in ((1e9, "G"), (1e6, "M"), (1e3, "k"), (1, ""), (1e-3, "m"), (1e-6, "µ")):
        if abs(v) >= scale * 0.9999999:
            break
    return f"{v / scale:.9g} {prefix}{unit}"


UNIT_NAMES = {"DBM": "dBm", "DBMV": "dBmV", "DBUV": "dBµV"}
# Checked for colour blindness as a set, in this order.
COLOURS = {"A": "#257de0", "B": "#f47230", "C": "#00b894"}
INK, MUTED, GRID = "#191919", "#666666", "#e3e3e3"


def write_png(cap, path):
    import matplotlib
    matplotlib.use("Agg")
    import matplotlib.pyplot as plt

    s, linear = cap["settings"], cap["scale"] == "linear"
    unit = UNIT_NAMES.get(cap["level_unit"], cap["level_unit"])
    ref = s["ref_level"]
    x = cap["x"]

    fig, ax = plt.subplots(figsize=(10, 6.4), dpi=130)
    fig.subplots_adjust(left=0.085, right=0.97, top=0.84, bottom=0.15)
    if linear:
        # Voltage as on the instrument's screen, in percent of the reference level.
        def height(v):
            if v is None:
                return 0
            if unit in ("V", "W"):
                return 100 * (v / ref) ** (1 if unit == "V" else 0.5)
            return 100 * 10 ** ((v - ref) / 20)
        top, per_div, ylabel = 100, 100 / TOP_DIVISIONS, "Voltage, % of reference level"
    else:
        height = float
        top, per_div, ylabel = ref, s["db_per_div"], f"Level, {unit}"

    peak = None
    for t, levels in cap["traces"].items():
        ax.plot(x, [height(v) for v in levels], color=COLOURS[t], linewidth=1.5,
                solid_joinstyle="round", label=f"Trace {t}", zorder=3)
        i = max(range(POINTS), key=lambda k: height(levels[k]))
        if peak is None or height(levels[i]) > peak[1]:
            peak = (i, height(levels[i]), levels[i], t)

    ax.set_xlim(x[0], x[-1])
    ax.set_ylim(top - TOP_DIVISIONS * per_div, top)
    ticks = [x[0] + (x[-1] - x[0]) * k / 10 for k in range(11)]
    label = "s" if cap["x_unit"] == "s" else "Hz"
    ax.set_xticks(ticks, [si(round(v, 9), label) if k in (0, 5, 10) else ""
                          for k, v in enumerate(ticks)])
    for text, side in zip((ax.get_xticklabels()[0], ax.get_xticklabels()[10]), ("left", "right")):
        text.set_horizontalalignment(side)
    yt = [top - k * per_div for k in range(TOP_DIVISIONS + 1)]
    ax.set_yticks(yt, [f"{v:g}".replace("-", "\u2212") for v in yt])
    ax.set_ylabel(ylabel, color=MUTED)
    ax.grid(True, color=GRID, linewidth=0.8)
    ax.set_axisbelow(True)
    ax.tick_params(length=0, colors=MUTED, pad=7)
    for side in ax.spines.values():
        side.set_color(GRID)

    # Name the highest point. Skip it if it is off the screen.
    i, h, level, t = peak
    bottom = top - TOP_DIVISIONS * per_div
    if level is not None and bottom < h <= top:
        right = i < POINTS * 0.7
        near_top = h > top - 0.7 * per_div
        ax.plot([x[i]], [h], "o", ms=8, mfc=COLOURS[t], mec="white", mew=1.5, zorder=4)
        ax.annotate(f"{level:.4g} {unit} at {si(x[i], label)}".replace("-", "\u2212"), (x[i], h),
                    xytext=(10 if right else -10, -12 if near_top else 8),
                    textcoords="offset points", ha="left" if right else "right",
                    va="top" if near_top else "bottom", color=INK, fontsize=10, zorder=5,
                    bbox={"fc": "white", "ec": "none", "alpha": 0.8, "pad": 1.5})
    if len(cap["traces"]) > 1:
        ax.legend(loc="lower right", bbox_to_anchor=(1, 1), ncols=3, frameon=False,
                  labelcolor=INK)

    when = cap["captured"][:19].replace("T", " ")
    scale = "linear" if linear else f"{s['db_per_div']:g} dB/div"
    fig.text(0.085, 0.945, s["title"] or s["id"], color=INK, fontsize=14, weight="bold")
    fig.text(0.97, 0.945, f"{s['id']}  {when}" if s["title"] else when, color=MUTED,
             ha="right", fontsize=10)
    fig.text(0.085, 0.885, f"Ref {ref:g} {unit}   {scale}   Atten {s['attenuation_db']:g} dB   "
             f"Detector {s['detector']}".replace("-", "\u2212"), color=MUTED, fontsize=10)
    where = (f"Center {si(s['center_hz'], 'Hz')}   Span {si(s['span_hz'], 'Hz')}   "
             f"RBW {si(s['rbw_hz'], 'Hz')}   VBW {si(s['vbw_hz'], 'Hz')}   "
             f"Sweep {si(s['sweep_time_s'], 's')}")
    fig.text(0.085, 0.04, where, color=MUTED, fontsize=10)
    fig.savefig(path)
    plt.close(fig)


def add_connection_options(ap):
    src = ap.add_mutually_exclusive_group(required=True)
    src.add_argument("--visa", metavar="RESOURCE", help="for example GPIB0::7::INSTR")
    src.add_argument("--linux-gpib", action="store_true", help="linux-gpib, board gpib0")
    src.add_argument("--prologix", metavar="PORT", help="serial port, IP address or host:port")
    src.add_argument("--emulator", nargs="?", const="start", metavar="HOST:PORT",
                     help="this repository's emulator (default: start one)")
    ap.add_argument("--addr", type=int, help="bus address (default 7, or 18 for the emulator)")


def connect(a):
    """Open the connection that the options of add_connection_options name."""
    if a.visa:
        if a.addr is not None:
            raise BusError("with --visa the address is part of the resource name")
        return Visa(a.visa)
    if a.linux_gpib:
        return LinuxGpib(7 if a.addr is None else a.addr)
    if a.prologix:
        return Prologix(a.prologix, 7 if a.addr is None else a.addr)
    return Emulator(a.emulator, 18 if a.addr is None else a.addr)


def main():
    try:
        sys.stdout.reconfigure(encoding="utf-8", errors="replace")  # Windows consoles
    except AttributeError:
        pass
    ap = argparse.ArgumentParser(description="Save the trace on an 859x screen as CSV, JSON and PNG.")
    add_connection_options(ap)
    ap.add_argument("--traces", type=str.upper, metavar="ABC",
                    help="traces to read (default: those on screen)")
    ap.add_argument("--out", default="traces", metavar="DIR", help="folder for the files")
    a = ap.parse_args()
    if a.traces and not re.fullmatch("[ABC]+", a.traces):
        ap.error("--traces takes the letters A, B and C")

    try:
        bus = connect(a)
        try:
            cap = capture(bus, sorted(set(a.traces)) if a.traces else None)
        finally:
            bus.close()
    except (BusError, OSError) as e:
        sys.exit(f"error: {e}")

    os.makedirs(a.out, exist_ok=True)
    base = os.path.join(a.out, datetime.datetime.now().strftime("trace_%Y%m%d_%H%M%S"))
    write_csv(cap, base + ".csv")
    write_json(cap, base + ".json")
    print(f"{cap['settings']['id']}: trace {', '.join(cap['traces'])}, {POINTS} points")
    print(f"wrote {base}.csv\nwrote {base}.json")
    try:
        write_png(cap, base + ".png")
        print(f"wrote {base}.png")
    except ImportError:
        print("no PNG: python -m pip install matplotlib")


if __name__ == "__main__":
    main()
