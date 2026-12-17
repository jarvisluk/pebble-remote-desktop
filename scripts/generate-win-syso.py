#!/usr/bin/env python3
"""Generate multi-size Windows/Web ICO files and COFF .rsrc .syso files.

Reads cmd/pebble-remote-desktop-wails/assets/app_icon.png and outputs:
  - cmd/pebble-remote-desktop-wails/assets/app_icon.ico
  - web/public/favicon.ico
  - cmd/pebble-remote-desktop-wails/rsrc_windows_amd64.syso
  - cmd/pebble-remote-desktop-wails/rsrc_windows_arm64.syso

The .syso files embed RT_ICON (type 3, IDs 1..N) and RT_GROUP_ICON (type 14, ID 3)
matching Wails v3 NewIconFromResource(hInst, 3) and Windows Explorer default icon.
"""
from __future__ import annotations

import argparse
import io
import struct
from pathlib import Path
from PIL import Image, ImageChops

ROOT = Path(__file__).resolve().parent.parent
SRC_PNG = ROOT / "cmd/pebble-remote-desktop-wails/assets/app_icon.png"
WAILS_ICO = ROOT / "cmd/pebble-remote-desktop-wails/assets/app_icon.ico"
WEB_ICO = ROOT / "web/public/favicon.ico"
SYSO_AMD64 = ROOT / "cmd/pebble-remote-desktop-wails/rsrc_windows_amd64.syso"
SYSO_ARM64 = ROOT / "cmd/pebble-remote-desktop-wails/rsrc_windows_arm64.syso"

ICON_SIZES = (16, 24, 32, 48, 64, 128, 256)

RT_ICON = 3
RT_GROUP_ICON = 14
GROUP_ICON_ID = 3
LANG_EN_US = 0x0409

IMAGE_FILE_MACHINE_AMD64 = 0x8664
IMAGE_FILE_MACHINE_ARM64 = 0xAA64
IMAGE_REL_AMD64_ADDR32NB = 0x0003
IMAGE_REL_ARM64_ADDR32NB = 0x0002
IMAGE_SCN_CNT_INITIALIZED_DATA = 0x00000040
IMAGE_SCN_MEM_READ = 0x40000000
IMAGE_SYM_CLASS_STATIC = 3


def render_png_frames(src_path: Path) -> list[tuple[int, bytes]]:
    img = Image.open(src_path).convert("RGBA")
    frames: list[tuple[int, bytes]] = []
    for sz in ICON_SIZES:
        resized = img.resize((sz, sz), Image.Resampling.LANCZOS)
        buf = io.BytesIO()
        resized.save(buf, format="PNG", optimize=True)
        frames.append((sz, buf.getvalue()))
    return frames


def build_ico(frames: list[tuple[int, bytes]]) -> bytes:
    header = struct.pack("<HHH", 0, 1, len(frames))
    offset = 6 + 16 * len(frames)
    entries = bytearray()
    payload = bytearray()
    for sz, png_bytes in frames:
        dim = 0 if sz >= 256 else sz
        entries += struct.pack(
            "<BBBBHHII",
            dim,
            dim,
            0,
            0,
            1,
            32,
            len(png_bytes),
            offset,
        )
        payload += png_bytes
        offset += len(png_bytes)
    return bytes(header + entries + payload)


def parse_ico_frames(data: bytes) -> list[tuple[int, bytes]] | None:
    """Parse PNG-encoded frames from an ICO container, returning None if malformed."""
    if len(data) < 6:
        return None
    reserved, ico_type, count = struct.unpack_from("<HHH", data, 0)
    if reserved != 0 or ico_type != 1 or count <= 0:
        return None
    dir_end = 6 + 16 * count
    if len(data) < dir_end:
        return None
    frames: list[tuple[int, bytes]] = []
    for i in range(count):
        w, h, _colors, _res, _planes, _bpp, size, offset = struct.unpack_from(
            "<BBBBHHII", data, 6 + 16 * i
        )
        if w != h or offset < dir_end or offset + size > len(data):
            return None
        sz = 256 if w == 0 else w
        frames.append((sz, data[offset : offset + size]))
    return frames


def frames_match_source(committed: list[tuple[int, bytes]], expected: list[tuple[int, bytes]], max_channel_diff: int = 2) -> bool:
    """Compare decoded RGBA pixels so cross-OS zlib/libpng compression differences do not cause false negatives."""
    if len(committed) != len(expected):
        return False
    for (c_sz, c_png), (e_sz, e_png) in zip(committed, expected):
        if c_sz != e_sz:
            return False
        if c_png == e_png:
            continue
        try:
            c_img = Image.open(io.BytesIO(c_png)).convert("RGBA")
            e_img = Image.open(io.BytesIO(e_png)).convert("RGBA")
        except Exception:
            return False
        if c_img.size != (c_sz, c_sz) or e_img.size != (e_sz, e_sz):
            return False
        extrema = ImageChops.difference(c_img, e_img).getextrema()
        if max(hi for _, hi in extrema) > max_channel_diff:
            return False
    return True


def build_group_icon_data(frames: list[tuple[int, bytes]]) -> bytes:
    # GRPICONDIR (6 bytes) + N * GRPICONDIRENTRY (14 bytes each)
    out = bytearray(struct.pack("<HHH", 0, 1, len(frames)))
    for idx, (sz, png_bytes) in enumerate(frames, start=1):
        dim = 0 if sz >= 256 else sz
        out += struct.pack(
            "<BBBBHHIH",
            dim,
            dim,
            0,
            0,
            1,
            32,
            len(png_bytes),
            idx,
        )
    return bytes(out)


def _dir_table(num_id_entries: int) -> bytes:
    # IMAGE_RESOURCE_DIRECTORY (16 bytes)
    return struct.pack("<IIHHHH", 0, 0, 0, 0, 0, num_id_entries)


def _dir_entry(entry_id: int, offset: int, is_dir: bool) -> bytes:
    val = (offset | 0x80000000) if is_dir else offset
    return struct.pack("<II", entry_id, val)


def _pad4(buf: bytearray) -> None:
    rem = len(buf) % 4
    if rem:
        buf += b"\x00" * (4 - rem)


def build_rsrc_section(frames: list[tuple[int, bytes]]) -> tuple[bytes, list[int]]:
    """Build .rsrc raw bytes and return (rsrc_bytes, list_of_reloc_offsets)."""
    group_data = build_group_icon_data(frames)

    # Tree structure:
    # Level 1 (Root): 2 types -> RT_ICON (3), RT_GROUP_ICON (14)
    # Level 2 (RT_ICON): N entries -> IDs 1..N
    # Level 2 (RT_GROUP_ICON): 1 entry -> ID 3
    # Level 3 (Language): (N + 1) tables, each 1 entry -> LANG_EN_US (0x0409)
    # Data entries: (N + 1) IMAGE_RESOURCE_DATA_ENTRY (16 bytes each)
    # Raw payloads: N PNG frames + 1 group_data (4-byte aligned)
    n = len(frames)
    total_leaves = n + 1

    # Compute exact section-relative offsets up front.
    off_root = 0
    size_root = 16 + 2 * 8

    off_l2_icon = off_root + size_root
    size_l2_icon = 16 + n * 8

    off_l2_group = off_l2_icon + size_l2_icon
    size_l2_group = 16 + 1 * 8

    off_l3_base = off_l2_group + size_l2_group
    size_l3_each = 16 + 1 * 8

    off_data_entries_base = off_l3_base + total_leaves * size_l3_each
    size_data_entry = 16

    off_payload_base = off_data_entries_base + total_leaves * size_data_entry
    if off_payload_base % 4:
        off_payload_base += 4 - (off_payload_base % 4)

    payloads: list[bytes] = [png_bytes for _, png_bytes in frames] + [group_data]
    payload_offsets: list[int] = []
    cur = off_payload_base
    for blob in payloads:
        payload_offsets.append(cur)
        cur += len(blob)
        if cur % 4:
            cur += 4 - (cur % 4)

    buf = bytearray()

    # Level 1: Root directory (sorted ascending by Type ID: 3, 14)
    buf += _dir_table(2)
    buf += _dir_entry(RT_ICON, off_l2_icon, is_dir=True)
    buf += _dir_entry(RT_GROUP_ICON, off_l2_group, is_dir=True)
    assert len(buf) == off_l2_icon

    # Level 2: RT_ICON (IDs 1..N)
    buf += _dir_table(n)
    for idx in range(n):
        buf += _dir_entry(idx + 1, off_l3_base + idx * size_l3_each, is_dir=True)
    assert len(buf) == off_l2_group

    # Level 2: RT_GROUP_ICON (ID 3)
    buf += _dir_table(1)
    buf += _dir_entry(GROUP_ICON_ID, off_l3_base + n * size_l3_each, is_dir=True)
    assert len(buf) == off_l3_base

    # Level 3: Language directories (each points to its IMAGE_RESOURCE_DATA_ENTRY)
    for leaf_idx in range(total_leaves):
        buf += _dir_table(1)
        buf += _dir_entry(
            LANG_EN_US,
            off_data_entries_base + leaf_idx * size_data_entry,
            is_dir=False,
        )
    assert len(buf) == off_data_entries_base

    # IMAGE_RESOURCE_DATA_ENTRY list + relocation offsets for OffsetToData
    reloc_offsets: list[int] = []
    for leaf_idx, blob in enumerate(payloads):
        reloc_offsets.append(len(buf))
        buf += struct.pack("<IIII", payload_offsets[leaf_idx], len(blob), 0, 0)

    _pad4(buf)
    assert len(buf) == off_payload_base

    for leaf_idx, blob in enumerate(payloads):
        assert len(buf) == payload_offsets[leaf_idx]
        buf += blob
        _pad4(buf)

    return bytes(buf), reloc_offsets


def build_coff_syso(rsrc_bytes: bytes, reloc_offsets: list[int], machine: int, reloc_type: int) -> bytes:
    # Layout:
    #   COFF File Header (20 bytes)
    #   Section Header ".rsrc" (40 bytes)
    #   .rsrc raw data (len(rsrc_bytes))
    #   Relocations (len(reloc_offsets) * 10 bytes)
    #   Symbol Table (1 symbol = 18 bytes, defining ".rsrc" section symbol)
    #   String Table (4 bytes, size = 4)
    ptr_raw_data = 20 + 40
    ptr_relocs = ptr_raw_data + len(rsrc_bytes)
    ptr_symtab = ptr_relocs + len(reloc_offsets) * 10

    coff_header = struct.pack(
        "<HHIIIHH",
        machine,
        1,  # NumberOfSections
        0,  # TimeDateStamp
        ptr_symtab,
        1,  # NumberOfSymbols
        0,  # SizeOfOptionalHeader
        0,  # Characteristics
    )

    sec_header = struct.pack(
        "<8sIIIIIIHHI",
        b".rsrc\x00\x00\x00",
        0,  # VirtualSize
        0,  # VirtualAddress
        len(rsrc_bytes),
        ptr_raw_data,
        ptr_relocs,
        0,  # PointerToLinenumbers
        len(reloc_offsets),
        0,  # NumberOfLinenumbers
        IMAGE_SCN_CNT_INITIALIZED_DATA | IMAGE_SCN_MEM_READ,
    )

    relocs = bytearray()
    for off in reloc_offsets:
        # IMAGE_RELOCATION: VirtualAddress (4), SymbolTableIndex (4), Type (2)
        relocs += struct.pack("<IIH", off, 0, reloc_type)

    # IMAGE_SYMBOL (18 bytes): Name=".rsrc", Value=0, SectionNumber=1, Type=0, StorageClass=STATIC, NumberOfAuxSymbols=0
    symtab = struct.pack(
        "<8sIhHBB",
        b".rsrc\x00\x00\x00",
        0,
        1,
        0,
        IMAGE_SYM_CLASS_STATIC,
        0,
    )
    strtab = struct.pack("<I", 4)

    return coff_header + sec_header + rsrc_bytes + bytes(relocs) + symtab + strtab


def main() -> None:
    parser = argparse.ArgumentParser(description="Generate or verify Windows ICO and COFF .syso icon resources.")
    parser.add_argument(
        "--check",
        action="store_true",
        help="Verify committed ICO and .syso files match freshly generated output without writing.",
    )
    args = parser.parse_args()

    if not SRC_PNG.is_file():
        raise SystemExit(f"Missing source icon: {SRC_PNG}. Run 'swift scripts/generate-icons.swift' first.")

    frames = render_png_frames(SRC_PNG)
    ico_bytes = build_ico(frames)
    rsrc_bytes, reloc_offsets = build_rsrc_section(frames)
    syso_amd64_bytes = build_coff_syso(rsrc_bytes, reloc_offsets, IMAGE_FILE_MACHINE_AMD64, IMAGE_REL_AMD64_ADDR32NB)
    syso_arm64_bytes = build_coff_syso(rsrc_bytes, reloc_offsets, IMAGE_FILE_MACHINE_ARM64, IMAGE_REL_ARM64_ADDR32NB)

    expected = {
        WAILS_ICO: ico_bytes,
        WEB_ICO: ico_bytes,
        SYSO_AMD64: syso_amd64_bytes,
        SYSO_ARM64: syso_arm64_bytes,
    }

    if args.check:
        mismatches = []
        if not WAILS_ICO.is_file():
            mismatches.append(f"missing: {WAILS_ICO.relative_to(ROOT)}")
            committed_ico = None
            committed_frames = None
        else:
            committed_ico = WAILS_ICO.read_bytes()
            committed_frames = parse_ico_frames(committed_ico)
            if (
                committed_frames is None
                or build_ico(committed_frames) != committed_ico
                or not frames_match_source(committed_frames, frames)
            ):
                mismatches.append(f"stale: {WAILS_ICO.relative_to(ROOT)}")

        if not WEB_ICO.is_file():
            mismatches.append(f"missing: {WEB_ICO.relative_to(ROOT)}")
        elif committed_ico is None or WEB_ICO.read_bytes() != committed_ico:
            mismatches.append(f"stale: {WEB_ICO.relative_to(ROOT)}")

        if committed_frames is not None:
            c_rsrc, c_relocs = build_rsrc_section(committed_frames)
            want_amd64 = build_coff_syso(c_rsrc, c_relocs, IMAGE_FILE_MACHINE_AMD64, IMAGE_REL_AMD64_ADDR32NB)
            want_arm64 = build_coff_syso(c_rsrc, c_relocs, IMAGE_FILE_MACHINE_ARM64, IMAGE_REL_ARM64_ADDR32NB)
        else:
            want_amd64 = syso_amd64_bytes
            want_arm64 = syso_arm64_bytes

        for path, want in ((SYSO_AMD64, want_amd64), (SYSO_ARM64, want_arm64)):
            if not path.is_file():
                mismatches.append(f"missing: {path.relative_to(ROOT)}")
            elif path.read_bytes() != want:
                mismatches.append(f"stale: {path.relative_to(ROOT)}")

        if mismatches:
            raise SystemExit(
                "Windows ICO/.syso check failed:\n  "
                + "\n  ".join(mismatches)
                + "\nRun 'python3 scripts/generate-win-syso.py' to regenerate."
            )
        print(f"OK: Windows ICO and COFF .syso files are up to date ({len(frames)} frames).")
        return

    WAILS_ICO.parent.mkdir(parents=True, exist_ok=True)
    WEB_ICO.parent.mkdir(parents=True, exist_ok=True)
    for path, data in expected.items():
        path.write_bytes(data)

    print(
        f"Generated ICO ({len(ico_bytes)} B, {len(frames)} frames) and COFF .syso "
        f"(amd64={SYSO_AMD64.stat().st_size} B, arm64={SYSO_ARM64.stat().st_size} B) successfully."
    )


if __name__ == "__main__":
    main()
