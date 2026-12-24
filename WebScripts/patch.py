#!/usr/bin/env python3
"""Makes a copy of the 2016 RCCService.exe that loads JARWeb.dll, or takes that out again.

python3 patch.py <RCCService.exe> <new file>
python3 patch.py --undo <patched RCCService.exe> <new file>

Two calls in the server are pointed at a new section at the end of the file. The first time each runs, it loads JARWeb.dll from beside the exe and looks up the function that takes the call's place. If the DLL is missing, the call goes where it always did, so the server still works, without browser players.

Undoing gives back the exact file that was patched. Other changes to the program, such as R15's, are kept both ways.
"""

import hashlib
import struct
import sys

# RCCService 0.271.1.32426 with JAR's join key, as live before Dec 24, 2026, and the same with R15's changes
KNOWN = {
    "373444d0af4972646f0929860435ab4b30d3d435cc1108f2e15476760ac300a9": "without R15",
    "f4c3e8a05e9395d402f571cdca325e2ecacde85707f582f9ecb1bfec361aa08c": "with R15",
}
SIZE = 17859288  # The same for both

BASE = 0x400000
LOAD_LIBRARY = 0xF65250
GET_PROC_ADDRESS = 0xF65128
DLL = b"JARWeb.dll"
# The call's address, the function it calls, and what the DLL exports in its place
CALLS = (
    (0xCE8009, 0xC76E10, b"jarScript"),
    (0xCF1130, 0xCD77A0, b"jarTicket"),
)

STUB_SIZE = 256
NAME = 16  # Where each part of a stub is. The function's address, once found, is at 0
FUNCTION = 32
CODE = 64


def file_offset(address):
    """Where an address in .text is in the file."""
    return address - 0x401000 + 0x400


def stub(address, original, function):
    """The data and code that one call is pointed at."""
    anchor = address + CODE + 6

    def near(target):
        return struct.pack("<i", target - anchor)

    lookup = b"".join(
        (
            b"\x8d\x83" + near(address + NAME) + b"\x50",  # lea eax, [name]; push eax
            b"\xff\x93" + near(LOAD_LIBRARY),  # call [LoadLibraryA]
            b"\x85\xc0\x74\x12",  # test eax, eax; jz fallback
            b"\x8d\x8b" + near(address + FUNCTION),  # lea ecx, [function]
            b"\x51\x50",  # push ecx; push eax
            b"\xff\x93" + near(GET_PROC_ADDRESS),  # call [GetProcAddress]
            b"\x85\xc0\x75\x06",  # test eax, eax; jnz found
            b"\x8d\x83" + near(original),  # fallback: lea eax, [original]
            b"\x89\x83" + near(address),  # found: mov [address], eax
        )
    )
    code = b"".join(
        (
            b"\x60\xe8\0\0\0\0\x5b",  # pushad; call $+5; pop ebx
            b"\x83\xbb" + near(address) + b"\0",  # cmp dword [address], 0
            b"\x75" + bytes((len(lookup),)),  # jnz ready
            lookup,
            b"\x8b\x83" + near(address),  # ready: mov eax, [address]
            b"\x89\x44\x24\x1c",  # mov [esp + 28], eax, which popad puts in eax
            b"\x61\xff\xe0",  # popad; jmp eax
        )
    )
    return b"".join(
        (
            bytes(NAME),
            DLL.ljust(FUNCTION - NAME, b"\0"),
            function.ljust(CODE - FUNCTION, b"\0"),
            code,
        )
    ).ljust(STUB_SIZE, b"\0")


def patch(exe):
    out = bytearray(exe)
    pe = struct.unpack_from("<I", out, 0x3C)[0]
    sections = struct.unpack_from("<H", out, pe + 6)[0]
    header = pe + 24 + struct.unpack_from("<H", out, pe + 20)[0] + 40 * sections
    if any(out[header : header + 40]):
        raise SystemExit("There is no room for another section")

    out += bytes(-len(out) % 512)
    start = struct.unpack_from("<I", out, pe + 80)[0]
    data = b""
    for call, original, function in CALLS:
        at = file_offset(call)
        if out[at] != 0xE8 or struct.unpack_from("<i", out, at + 1)[0] != original - call - 5:
            raise SystemExit(f"There is no call to {original:#x} at {call:#x}")
        address = BASE + start + len(data)
        struct.pack_into("<i", out, at + 1, address + CODE - call - 5)
        data += stub(address, original, function)
    data += bytes(-len(data) % 512)

    # Code and data that can be read, written and run
    struct.pack_into(
        "<8s6I2HI", out, header, b".jarweb", len(data), start, len(data), len(out), 0, 0, 0, 0, 0xE0000060
    )
    struct.pack_into("<H", out, pe + 6, sections + 1)
    struct.pack_into("<I", out, pe + 80, start + 0x1000)
    return bytes(out + data)


def undo(exe):
    out = bytearray(exe)
    pe = struct.unpack_from("<I", out, 0x3C)[0]
    sections = struct.unpack_from("<H", out, pe + 6)[0]
    header = pe + 24 + struct.unpack_from("<H", out, pe + 20)[0] + 40 * (sections - 1)
    if out[header : header + 8] != b".jarweb\0":
        raise SystemExit("This program doesn't have the browser add-on")

    struct.pack_into("<I", out, pe + 80, struct.unpack_from("<I", out, header + 12)[0])
    struct.pack_into("<H", out, pe + 6, sections - 1)
    out[header : header + 40] = bytes(40)
    for call, original, _ in CALLS:
        struct.pack_into("<i", out, file_offset(call) + 1, original - call - 5)
    return bytes(out[:SIZE])


def known(exe):
    """Which program this is. Stops if it is one the addresses here may not fit."""
    digest = hashlib.sha256(exe).hexdigest()
    if digest not in KNOWN:
        raise SystemExit(f"This isn't a program that this was made for: {digest}")
    return KNOWN[digest]


def main():
    args = sys.argv[1:]
    undoing = args[:1] == ["--undo"]
    if len(args) != 2 + undoing:
        raise SystemExit(__doc__)
    source, target = args[-2:]
    with open(source, "rb") as file:
        exe = file.read()
    if undoing:
        new = undo(exe)
        kind = known(new)
    else:
        kind = known(exe)
        new = patch(exe)
        assert undo(new) == exe
    with open(target, "wb") as file:
        file.write(new)
    print(kind, hashlib.sha256(new).hexdigest())


if __name__ == "__main__":
    main()
