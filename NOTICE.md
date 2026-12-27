# Notices

Required Notice: Copyright (c) 2025-2026 The HP859X_SA authors (https://github.com/windhooked/HP859X_SA)

The code and documentation written for this project are licensed under the
[PolyForm Noncommercial License 1.0.0](LICENSE.md). That license does not cover the
work of others listed here.

## HP and other companies' material

These belong to HP, Agilent, Keysight, Hitachi and their other owners. This project
gives no permission to use them:

- the firmware in `hp8593a_eeproms/`, and the ROM archive in `docs/`
- the firmware code and texts shown in `docs/rom.asm` and quoted in other documents
- the manuals, data sheets and application notes in `docs/`

This project is not connected with any of these companies.

## Musashi and SoftFloat

`third_party/musashi/` is the Musashi 68000 core, copyright (c) 1998-2001 Karl
Stenerud, under the MIT license in
[readme.txt](third_party/musashi/readme.txt). It contains SoftFloat by John R. Hauser,
under the terms at the top of
[softfloat.c](third_party/musashi/softfloat/softfloat.c).

## MAME

Parts of `pkg/emu/device/hd63484/` are ported from MAME's HD63484 display chip, and
`docs/hd63484.cpp` and `docs/hd63484.h` are copies of its source. Those parts are under
the BSD 3-Clause license:

```
Copyright (c) Angelo Salese, Sandro Ronco

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

1. Redistributions of source code must retain the above copyright
   notice, this list of conditions and the following disclaimer.

2. Redistributions in binary form must reproduce the above copyright
   notice, this list of conditions and the following disclaimer in the
   documentation and/or other materials provided with the distribution.

3. Neither the name of the copyright holder nor the names of its
   contributors may be used to endorse or promote products derived from
   this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS
IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED
TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A
PARTICULAR PURPOSE ARE DISCLAIMED.  IN NO EVENT SHALL THE COPYRIGHT
HOLDER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT LIMITED
TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE, DATA, OR
PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY THEORY OF
LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING
NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE OF THIS
SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

## shadcn-svelte

The components in `ui/src/lib/components/ui/` come from shadcn-svelte:

```
MIT License

Copyright (c) 2023 Hunter Johnston <https://github.com/huntabyte>
Copyright (c) 2023 CokaKoala <https://github.com/adriangonz97>
Copyright (c) 2023 shadcn

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## Unicorn

`pkg/emu/cpu/unicorn/` uses the Unicorn library, which is under the GNU General Public
License version 2. It serves only to check the 68000 core in tests. Unicorn itself is
not in this repository, and neither the emulator nor `saweb` contains it.
