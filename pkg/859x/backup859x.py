#!/usr/bin/env python3
"""Save the calibration memory and the firmware ROM of an HP 859x over GPIB.

    python backup859x.py --visa GPIB0::7::INSTR --check     only test the commands
    python backup859x.py --visa GPIB0::7::INSTR             test, then back up
    python backup859x.py --prologix COM5                    Prologix or AR488
    python backup859x.py --emulator                         try it without an instrument

It only reads. The memory commands are not in HP's manuals, and the 859x says
nothing about a command that it does not know: it answers a query with some
left-over number. So the script first reads the start of the ROM in two ways, and
goes on only if the answers agree and look like the start of a 68000 program.

A number after an unknown command is worse: the 859x takes it as the new value of
the active function, for example the attenuation. HD; (hold) before each memory
command prevents that by ending data entry. It changes no setting.

Everything is read twice. The files go to a new folder in backups/, with a
manifest.json that has the addresses and checksums. They hold the data of that one
instrument, so git ignores the folder.

Needs Python 3.8 and trace859x.py, which has the connections and what they need.
"""
import argparse
import datetime
import hashlib
import json
import os
import re
import sys

from trace859x import BusError, add_connection_options, connect

BLOCK = 4096
CALIBRATION, BATTERY, ROM = 0x200000, 0x2FC000, 0
SIZES = {CALIBRATION: 0x10000, BATTERY: 0x4000, ROM: 0x100000}
# Firmware from this date on (REV?, yymmdd) has twice the ROM.
LARGE_ROM_FROM = 950221

CONTROL = "ZQZXNOTACMD?;"  # no such command
QUERIES = {"ID?;", "REV?;", "SER?;", CONTROL}
MEMORY = re.compile(r"HD;(?:MRD (\d+)|MBRD (\d+),(\d+));")


def allowed(cmd):
    """Only these queries, and reads that stay inside the three memories."""
    if cmd in QUERIES:
        return True
    m = MEMORY.fullmatch(cmd)
    if not m:
        return False
    first = int(m[1] or m[2])
    end = first + int(m[3] or 2)
    return any(base <= first < end <= base + size for base, size in SIZES.items())


def ask(bus, cmd, size=0):
    if not allowed(cmd):
        raise ValueError(f"refusing to send {cmd!r}")
    bus.write(cmd)
    return bus.read(size)


def text(bus, cmd):
    return ask(bus, cmd).decode("ascii", "replace").strip()


def identify(bus):
    ident = text(bus, "ID?;")
    if not re.fullmatch(r"HP859\d\w*", ident):
        raise BusError(f"this is not an 859x: ID? returned {ident[:40]!r}")
    return ident


def retry(bus, read, *args):
    """Try a read three times. After a failure, get back in step first, so that a
    late answer is not taken for the next one."""
    for left in (2, 1, 0):
        try:
            return read(bus, *args)
        except BusError:
            if not left:
                raise
        for last in (False, False, True):
            if hasattr(bus, "flush"):
                bus.flush()
            try:
                identify(bus)
                break
            except BusError:
                if last:
                    raise


def read_word(bus, addr):
    r = text(bus, f"HD;MRD {addr};")
    if not re.fullmatch(r"[-+]?\d{1,5}", r):
        raise BusError(f"MRD {addr}: expected a 16-bit number, got {r[:40]!r}")
    return int(r) & 0xFFFF


def read_block(bus, addr, n):
    """MBRD returns #A, the length in two bytes, and the data."""
    r = ask(bus, f"HD;MBRD {addr},{n};", n + 4)
    if r[:4] != b"#A" + n.to_bytes(2, "big") or len(r) < n + 4 or r[n + 4:].strip():
        raise BusError(f"MBRD {addr},{n}: expected a block, got {len(r)} bytes: {r[:16]!r}")
    return r[4:n + 4]


def check(bus):
    """Make sure that the memory commands exist and return what is in memory."""
    control = retry(bus, text, CONTROL)
    try:
        start = retry(bus, read_block, ROM, 64)
        words = [retry(bus, read_word, a) for a in range(ROM, ROM + 64, 2)]
    except BusError as e:
        raise BusError(f"the memory commands do not work on this instrument: {e}")
    print(f"unknown command:  {control[:40]!r}")
    print(f"start of the ROM: {start[:16].hex(' ')}")
    if words != [int.from_bytes(start[i:i + 2], "big") for i in range(0, 64, 2)]:
        raise BusError("MRD and MBRD do not agree, so the answers are not to be trusted")
    # The ROM starts with the 68000's first stack pointer, in RAM, and the address
    # where the program starts, in ROM.
    stack, program = int.from_bytes(start[:4], "big"), int.from_bytes(start[4:8], "big")
    if stack % 2 or program % 2 or not (0xFF0000 <= stack < 0xFFF000 and 8 <= program < 0x100000):
        raise BusError("this does not look like the start of the ROM")
    print("the memory commands work: 32 words read in two ways agree")


def read_region(bus, name, base, size, live):
    """Read a memory twice, block by block. Live memory may change meanwhile."""
    data, repeated, changed = bytearray(), 0, []
    for addr in range(base, base + size, BLOCK):
        before = retry(bus, read_block, addr, BLOCK)
        differ = set()
        for _ in range(4):
            now = retry(bus, read_block, addr, BLOCK)
            if now == before:
                break
            repeated += 1
            differ.update(i for i in range(BLOCK) if now[i] != before[i])
            before = now
        else:
            if not live:
                raise BusError(f"{name}: the block at {addr:#x} reads differently each time")
        data += now
        changed += [addr + i for i in sorted(differ)]
        if sys.stdout.isatty():
            print(f"\r{name}: {100 * len(data) // size} %", end="", flush=True)
    if sys.stdout.isatty():
        print("\r", end="")
    return bytes(data), repeated, changed


def backup(bus, out):
    """Save the memories in a new folder under out, and return its path."""
    info = {"id": retry(bus, identify), "firmware": retry(bus, text, "REV?;"),
            "serial": retry(bus, text, "SER?;")}
    print("{id}, firmware {firmware}, serial {serial}".format(**info))
    rev = info["firmware"]
    if not re.fullmatch(r"\d{6}", rev):
        raise BusError(f"REV? returned {rev[:40]!r}, not a date, so the size of the ROM is not known")
    check(bus)
    rom_size = SIZES[ROM] if int(rev) >= LARGE_ROM_FROM else SIZES[ROM] // 2

    now = datetime.datetime.now().astimezone()
    label = re.sub(r"\W", "", f"{info['id']}_{info['serial']}")
    folder = os.path.join(out, f"{label}_{now:%Y%m%d_%H%M%S}")
    os.makedirs(folder)
    manifest = {"started": now.isoformat(timespec="seconds"), **info, "complete": False, "files": []}

    def save_manifest():
        with open(os.path.join(folder, "manifest.json"), "w", encoding="utf-8") as f:
            json.dump(manifest, f, indent=1)
            f.write("\n")

    save_manifest()
    # What cannot be replaced comes first, and is on disk before the next starts.
    for name, base, size, live in (("calibration", CALIBRATION, SIZES[CALIBRATION], True),
                                   ("battery", BATTERY, SIZES[BATTERY], True),
                                   ("rom", ROM, rom_size, False)):
        data, repeated, changed = read_region(bus, name, base, size, live)
        with open(os.path.join(folder, name + ".bin"), "wb") as f:
            f.write(data)
        manifest["files"].append({
            "file": name + ".bin", "address": f"{base:#08x}", "length": size,
            "sha256": hashlib.sha256(data).hexdigest(),
            "extra_reads": repeated, "changed_while_reading": [f"{a:#08x}" for a in changed]})
        save_manifest()
        note = f", {len(changed)} bytes changed while reading" if live and changed else \
            f", {repeated} blocks read again" if repeated else ""
        print(f"{name + '.bin':<16} {size:>8} bytes from {base:#08x}{note}")
    manifest["complete"] = True
    save_manifest()
    return folder


def main():
    ap = argparse.ArgumentParser(description="Save the calibration memory and ROM of an 859x.")
    add_connection_options(ap)
    ap.add_argument("--check", action="store_true",
                    help="only test whether the memory commands work; save nothing")
    ap.add_argument("--out", default="backups", metavar="DIR", help="folder for the backups")
    a = ap.parse_args()
    try:
        bus = connect(a)
        try:
            if a.check:
                print(retry(bus, identify))
                check(bus)
            else:
                print("wrote " + backup(bus, a.out))
        finally:
            bus.close()
    except (BusError, OSError) as e:
        sys.exit(f"error: {e}")


if __name__ == "__main__":
    main()
