"""Tests for trace859x.py. Run with: python3 -m unittest discover -s pkg/859x"""
import contextlib
import csv
import io
import json
import os
import socket
import sys
import tempfile
import threading
import types
import unittest
from unittest import mock

import trace859x as t


class FakeBus:
    """An 859x that answers from a table and records what it was sent."""

    def __init__(self, **changes):
        self.sent = []
        self.replies = {
            "ID?;": "HP8593E", "SER?;": "1", "REV?;": "980615", "CF?;": "300000000",
            "SP?;": "10000000", "FA?;": "295000000", "FB?;": "305000000", "FOFFSET?;": "0",
            "RL?;": "0", "ROFFSET?;": "0", "LG?;": "10.00", "AT?;": "10", "RB?;": "100000",
            "VB?;": "30000", "ST?;": "2.0000E-2", "AUNITS?;": "DBM", "DET?;": "POS",
            "TITLE?;": "", "TRSTAT?;": "CLRW A;BLANK B;BLANK C;",
            "TRA?;": ",".join(["-70.00"] * 200 + ["-20.04"] + ["-70.00"] * 200),
            "TRB?;": ",".join(["-50.00"] * 401), "TRC?;": ",".join(["-60.00"] * 401),
        }
        self.replies.update({k.rstrip("_") + "?;": v for k, v in changes.items()})

    def write(self, cmd):
        self.sent.append(cmd)

    def read(self):
        r = self.replies[self.sent[-1]]
        if isinstance(r, list):
            r = r.pop(0) if len(r) > 1 else r[0]
        return (r + "\r\n").encode()


def quiet(f, *a):
    with contextlib.redirect_stdout(io.StringIO()):
        return f(*a)


class Capture(unittest.TestCase):
    def test_log_scale(self):
        bus = FakeBus()
        c = t.capture(bus)
        self.assertEqual(list(c["traces"]), ["A"])
        self.assertEqual((c["x"][0], c["x"][200], c["x"][400]), (295e6, 300e6, 305e6))
        self.assertEqual(c["traces"]["A"][200], -20.04)
        self.assertEqual(c["settings"]["sweep_time_s"], 0.02)
        self.assertNotIn("TDF M;", bus.sent)

    def test_only_queries_and_trace_format_are_sent(self):
        bus = FakeBus()
        t.capture(bus, ["A", "B", "C"])
        self.assertEqual({c for c in bus.sent if "?" not in c}, {"TDF P;"})
        with self.assertRaises(ValueError):
            t.send(bus, "IP;")

    def test_reads_the_traces_on_screen(self):
        c = t.capture(FakeBus(TRSTAT="VIEW A;MXMH B;BLANK C;"))
        self.assertEqual(list(c["traces"]), ["A", "B"])
        with self.assertRaisesRegex(t.BusError, "no trace is on screen"):
            t.capture(FakeBus(TRSTAT="BLANK A;BLANK B;BLANK C;"))
        self.assertEqual(t.displayed("something else"), ["A"])

    def test_zero_span_is_against_time(self):
        c = t.capture(FakeBus(SP="0", FA="300000000", FB="300000000"))
        self.assertEqual((c["x_unit"], c["x"][0], c["x"][400]), ("s", 0, 0.02))

    def test_linear_scale_reads_measurement_units(self):
        bus = FakeBus(LG="0", TRA=",".join(["8000", "4000", "0"] + ["800"] * 398))
        c = t.capture(bus)
        self.assertEqual(c["traces"]["A"][:4], [0, -6.02, None, -20])
        order = [x for x in bus.sent if x.startswith("TDF")]
        self.assertEqual(order, ["TDF M;", "TDF P;"], "the preset format is put back")

    def test_linear_volts_and_watts(self):
        self.assertEqual(t.linear_levels([8000, 4000, 0], 0.2, "V"), [0.2, 0.1, 0])
        self.assertEqual(t.linear_levels([8000, 4000, 0], 1e-3, "W"), [1e-3, 2.5e-4, 0])

    def test_values_separated_by_line_ends(self):
        self.assertEqual(len(t.parse_trace("-70.00\r\n" * 401)), 401)

    def test_short_trace_and_wrong_instrument(self):
        with self.assertRaisesRegex(t.BusError, "401 trace points, got 2"):
            t.capture(FakeBus(TRA="-1,-2"))
        with self.assertRaisesRegex(t.BusError, "not an 859x"):
            t.capture(FakeBus(ID="HP8563E"))

    def test_frequencies_must_agree(self):
        with self.assertRaisesRegex(t.BusError, "do not agree"):
            t.capture(FakeBus(FB="10000000"))

    def test_settings_changed_during_the_read(self):
        c = quiet(t.capture, FakeBus(RL=["0", "-10.00"]))
        self.assertEqual(c["settings"]["ref_level"], -10)


class Output(unittest.TestCase):
    def test_csv_and_json(self):
        c = t.capture(FakeBus(TRSTAT="CLRW A;CLRW B;BLANK C;"))
        with tempfile.TemporaryDirectory() as d:
            p = os.path.join(d, "x")
            t.write_csv(c, p)
            with open(p, newline="", encoding="utf-8") as f:
                rows = list(csv.reader(x for x in f if not x.startswith("#")))
            self.assertEqual(rows[0], ["frequency_hz", "trace_a_dbm", "trace_b_dbm"])
            self.assertEqual(len(rows), 402)
            self.assertEqual(rows[201], ["300000000.0", "-20.04", "-50.0"])
            t.write_json(c, p)
            with open(p, encoding="utf-8") as f:
                self.assertEqual(json.load(f), c)

    def test_si(self):
        for v, want in ((0, "0 Hz"), (1.45e9, "1.45 GHz"), (3e6, "3 MHz"), (300, "300 Hz")):
            self.assertEqual(t.si(v, "Hz"), want)
        self.assertEqual(t.si(0.02, "s"), "20 ms")

    def test_png(self):
        try:
            import matplotlib  # noqa: F401
        except ImportError:
            self.skipTest("matplotlib is not installed")
        for bus in (FakeBus(), FakeBus(LG="0", TRA=",".join(["0"] + ["800"] * 400)),
                    FakeBus(SP="0", FA="300000000", FB="300000000")):
            with tempfile.TemporaryDirectory() as d:
                p = os.path.join(d, "x.png")
                t.write_png(t.capture(bus), p)
                self.assertGreater(os.path.getsize(p), 10000)


class PrologixAdapter(unittest.TestCase):
    def test_protocol(self):
        srv = socket.create_server(("127.0.0.1", 0))
        got = []

        def adapter():
            c, _ = srv.accept()
            with c, c.makefile("r", newline="\n") as f:
                for line in f:
                    got.append(line.rstrip("\n"))
                    if line == "++read eoi\n":
                        c.sendall(b"HP85")  # a reply may arrive in pieces
                        c.sendall(b"93E\r\n\x04")

        th = threading.Thread(target=adapter)
        th.start()
        p = t.Prologix("127.0.0.1:%d" % srv.getsockname()[1], 7)
        self.assertEqual(t.ask(p, "ID?;"), "HP8593E")
        p.close()
        th.join()
        srv.close()
        self.assertEqual(got[0], "++savecfg 0", "before anything is stored")
        self.assertIn("++addr 7", got)
        self.assertEqual(got[-3:], ["ID?;", "++read eoi", "++loc"])


class VisaAdapter(unittest.TestCase):
    def test_interface_clear_when_the_adapter_is_not_in_control(self):
        log = []

        class VisaIOError(Exception):
            pass

        class Dev:
            def write_raw(self, b):
                if "ifc" not in log:
                    raise VisaIOError("VI_ERROR_BERR")
                self.last = b

            def read_raw(self):
                return FakeBus().replies[self.last.decode()].encode() + b"\r\n"

            def send_ifc(self):
                log.append("ifc")

            def control_ren(self, how):
                log.append(how)

            def close(self):
                log.append("close")

        class Manager:
            def open_resource(self, name):
                log.append(name)
                return Dev()

        fake = types.SimpleNamespace(
            ResourceManager=Manager, errors=types.SimpleNamespace(VisaIOError=VisaIOError),
            constants=types.SimpleNamespace(
                RENLineOperation=types.SimpleNamespace(address_gtl="local")))
        with mock.patch.dict(sys.modules, pyvisa=fake):
            bus = quiet(t.Visa, "GPIB0::7::INSTR")
            self.assertEqual(t.capture(bus)["settings"]["id"], "HP8593E")
            bus.close()
        self.assertEqual(log, ["GPIB0::7::INSTR", "close", "GPIB0::INTFC", "ifc",
                               "GPIB0::7::INSTR", "local", "close"])


if __name__ == "__main__":
    unittest.main()
