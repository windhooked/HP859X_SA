"""Tests for backup859x.py. Run with: python3 -m unittest discover -s pkg/859x"""
import contextlib
import hashlib
import io
import json
import os
import random
import socket
import tempfile
import threading
import unittest

import backup859x as b
from trace859x import BusError, Prologix


def pattern(size, seed):
    return bytearray(random.Random(seed).getrandbits(8 * size).to_bytes(size, "big"))


class FakeBus:
    """An 859x with some memory. It treats unknown commands as the real one does."""

    def __init__(self, revision="940822", known=("MRD", "MBRD")):
        self.known, self.revision = known, revision
        self.sent = []
        self.active = 10  # the value of the active function, here the attenuation
        self.entry = True  # a number is taken as its new value
        self.reply = None
        self.faults = []  # what to do to the next blocks
        self.memory = {b.ROM: pattern(0x100000, 1), b.CALIBRATION: pattern(0x10000, 2),
                       b.BATTERY: pattern(0x4000, 3)}
        self.memory[b.ROM][:8] = bytes.fromhex("00ff95ee00001aec")

    def write(self, message):
        self.sent.append(message)
        self.reply = None
        for cmd in filter(None, message.split(";")):
            name, _, rest = cmd.partition(" ")
            numbers = [int(x) for x in rest.split(",") if x]
            if name == "HD":
                self.entry = False
            elif name.endswith("?"):
                known = {"ID?": "HP8593E", "REV?": self.revision, "SER?": "42"}
                self.reply = known.get(name, str(self.active)).encode() + b"\r\n"
            elif name not in self.known:
                if numbers and self.entry:
                    self.active = numbers[-1]
            elif name == "MRD":
                v = int.from_bytes(self.at(numbers[0], 2), "big", signed=True)
                self.reply = b"%d\r\n" % v
            else:
                data = self.at(*numbers)
                fault = self.faults.pop(0) if self.faults and numbers[1] == b.BLOCK else None
                self.reply = b"#A" + numbers[1].to_bytes(2, "big") + (fault(data) if fault else data)

    def at(self, addr, n):
        base = max(x for x in self.memory if x <= addr)
        return bytes(self.memory[base][addr - base:addr - base + n])

    def read(self, size=0):
        if self.reply is None:
            raise BusError("no answer")
        r, self.reply = self.reply, None
        return r


def flip(data):
    return data[:100] + bytes([data[100] ^ 1]) + data[101:]


def quiet(f, *a):
    with contextlib.redirect_stdout(io.StringIO()):
        return f(*a)


class Check(unittest.TestCase):
    def test_works_and_leaves_the_settings_alone(self):
        bus = FakeBus()
        quiet(b.check, bus)
        self.assertEqual(bus.active, 10)

    def test_commands_that_do_not_exist(self):
        for known in ((), ("MRD",), ("MBRD",)):
            bus = FakeBus(known=known)
            with self.assertRaisesRegex(BusError, "do not work on this instrument"):
                quiet(b.check, bus)
            self.assertEqual(bus.active, 10, "an address must not become a setting")

    def test_answers_that_do_not_agree(self):
        bus = FakeBus()
        at = bus.at
        bus.at = lambda addr, n: b"\0\5" if n == 2 else at(addr, n)
        with self.assertRaisesRegex(BusError, "do not agree"):
            quiet(b.check, bus)

    def test_not_the_start_of_a_rom(self):
        for start in ("0000000000000000", "ffffffffffffffff", "00ff95ee00200000"):
            bus = FakeBus()
            bus.memory[b.ROM][:8] = bytes.fromhex(start)
            with self.assertRaisesRegex(BusError, "start of the ROM"):
                quiet(b.check, bus)

    def test_nothing_is_saved_if_the_check_fails(self):
        with tempfile.TemporaryDirectory() as d:
            with self.assertRaises(BusError):
                quiet(b.backup, FakeBus(known=()), d)
            self.assertEqual(os.listdir(d), [])


class Allowed(unittest.TestCase):
    def test_only_reads_inside_the_three_memories(self):
        for cmd in ("ID?;", "ZQZXNOTACMD?;", "HD;MRD 0;", "HD;MBRD 3129344,16384;",
                    "HD;MBRD 1044480,4096;"):
            self.assertTrue(b.allowed(cmd), cmd)
        for cmd in ("IP;", "HD;", "HD;MWR 0,1;", "HD;MBWR 0,4;", "MRD 0;", "HD;MRD 0;IP;",
                    "HD;MRD 0;\n", "HD;MRD 1048576;", "HD;MRD 1048575;", "HD;MBRD 0,0;",
                    "HD;MRD 16774656;", "HD;MBRD 3129344,16385;", "HD;MBRD 1048000,1048600;"):
            self.assertFalse(b.allowed(cmd), cmd)
            with self.assertRaises(ValueError):
                b.ask(FakeBus(), cmd)


class Backup(unittest.TestCase):
    def run_backup(self, bus):
        with tempfile.TemporaryDirectory() as d:
            folder = quiet(b.backup, bus, d)
            files = {}
            for name in os.listdir(folder):
                with open(os.path.join(folder, name), "rb") as f:
                    files[name] = f.read()
        return files, json.loads(files.pop("manifest.json"))

    def test_files_match_memory(self):
        for revision, rom_size in (("940822", 0x80000), ("950308", 0x100000)):
            bus = FakeBus(revision)
            files, manifest = self.run_backup(bus)
            self.assertEqual(files, {"calibration.bin": bus.memory[b.CALIBRATION],
                                     "battery.bin": bus.memory[b.BATTERY],
                                     "rom.bin": bus.memory[b.ROM][:rom_size]})
            self.assertTrue(manifest["complete"])
            for f in manifest["files"]:
                self.assertEqual(f["sha256"], hashlib.sha256(files[f["file"]]).hexdigest())
                self.assertEqual((f["extra_reads"], f["changed_while_reading"]), (0, []))
            self.assertTrue(all(b.allowed(c) for c in bus.sent))
            self.assertEqual(bus.active, 10)

    def test_a_block_that_was_garbled_once_is_read_again(self):
        bus = FakeBus()
        bus.faults = [None] * 40 + [flip]  # 20 blocks of RAM, twice each, then the ROM
        files, manifest = self.run_backup(bus)
        self.assertEqual(files["rom.bin"], bus.memory[b.ROM][:0x80000])
        self.assertEqual(manifest["files"][2]["extra_reads"], 1)

    def test_a_reply_that_was_cut_short_is_read_again(self):
        bus = FakeBus()
        bus.faults = [None, lambda data: data[:50]]
        files, _ = self.run_backup(bus)
        self.assertEqual(files["calibration.bin"], bus.memory[b.CALIBRATION])

    def test_memory_that_changes(self):
        rnd = random.Random(4)

        def busy(data):
            return data[:7] + rnd.getrandbits(32).to_bytes(4, "big") + data[11:]

        bus = FakeBus()
        bus.faults = [busy] * 5
        files, manifest = self.run_backup(bus)
        self.assertEqual(files["calibration.bin"][11:], bus.memory[b.CALIBRATION][11:])
        self.assertEqual(manifest["files"][0]["changed_while_reading"],
                         ["0x200007", "0x200008", "0x200009", "0x20000a"])

        bus = FakeBus()
        bus.faults = [None] * 40 + [busy] * 5
        with self.assertRaisesRegex(BusError, "rom: the block at 0x0 "):
            self.run_backup(bus)

    def test_unknown_firmware_date(self):
        with self.assertRaisesRegex(BusError, "not a date"):
            self.run_backup(FakeBus("10"))


class PrologixAdapter(unittest.TestCase):
    def serve(self, answer):
        """A Prologix adapter on a socket. answer(command) lists what to send back."""
        srv = socket.create_server(("127.0.0.1", 0))

        def adapter():
            c, _ = srv.accept()
            with c, c.makefile("r", newline="\n") as f:
                sent = ""
                for line in f:
                    if line == "++read eoi\n":
                        for piece in answer(sent):
                            c.sendall(piece)
                    elif not line.startswith("++"):
                        sent = line.strip()

        th = threading.Thread(target=adapter)
        th.start()
        self.addCleanup(srv.close)
        self.addCleanup(th.join)
        p = Prologix("127.0.0.1:%d" % srv.getsockname()[1], 7)
        self.addCleanup(p.close)
        return p

    def test_data_that_contains_the_end_marker(self):
        data = b"\4\r\n\x1b++\4" * 9 + b"\4"
        pieces = [bytes([x]) for x in b"#A\0\x40" + data + b"\4"]
        self.assertEqual(b.read_block(self.serve(lambda _: pieces), 0, 64), data)

    def test_a_late_answer_is_dropped(self):
        n = [0]

        def answer(cmd):
            n[0] += 1
            if n[0] == 1:
                return [b"garbage\4", b"7\r\n\4"]  # the second belongs to nothing
            return [b"HP8593E\r\n\4" if cmd == "ID?;" else b"-2\r\n\4"]

        self.assertEqual(b.retry(self.serve(answer), b.read_word, 0), 0xFFFE)


if __name__ == "__main__":
    unittest.main()
