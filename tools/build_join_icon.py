#!/usr/bin/env python3
"""将源图裁剪为圆角透明图标，生成多尺寸 icon.ico 与 Windows amd64 .syso 资源文件。"""

import argparse
import io
import os
import struct
from PIL import Image, ImageDraw


SIZES = [16, 24, 32, 48, 64, 128, 256]


def crop_and_mask_badge(img: Image.Image) -> Image.Image:
    rgba = img.convert("RGBA")
    w, h = rgba.size
    px = rgba.load()

    # 忽略最外圈 32px（避免生成图四角白边干扰），检测青铜边框的真实包围盒
    margin_ignore = min(32, w // 10, h // 10)
    min_x, min_y = w, h
    max_x, max_y = -1, -1
    for y in range(margin_ignore, h - margin_ignore):
        for x in range(margin_ignore, w - margin_ignore):
            r, g, b, _ = px[x, y]
            if max(r, g, b) > 50:
                if x < min_x:
                    min_x = x
                if x > max_x:
                    max_x = x
                if y < min_y:
                    min_y = y
                if y > max_y:
                    max_y = y

    if max_x <= min_x or max_y <= min_y:
        side = min(w, h)
        left = (w - side) // 2
        top = (h - side) // 2
        cropped = rgba.crop((left, top, left + side, top + side))
    else:
        bw = max_x - min_x + 1
        bh = max_y - min_y + 1
        cx = (min_x + max_x) / 2.0
        cy = (min_y + max_y) / 2.0
        # 紧贴青铜外框裁剪，让图标在 16x16~256x256 下都尽量饱满
        side = int(round(max(bw, bh) * 1.005))
        left = int(round(cx - side / 2.0))
        top = int(round(cy - side / 2.0))
        left = max(0, min(left, w - side)) if side <= w else 0
        top = max(0, min(top, h - side)) if side <= h else 0
        cropped = rgba.crop((left, top, left + side, top + side))

    cw, ch = cropped.size
    # 4x 超采样圆角蒙版，紧贴青铜外框倒角使四角透明且边缘平滑
    scale = 4
    mw, mh = cw * scale, ch * scale
    radius = int(round(mw * 0.21))
    mask = Image.new("L", (mw, mh), 0)
    draw = ImageDraw.Draw(mask)
    draw.rounded_rectangle([0, 0, mw - 1, mh - 1], radius=radius, fill=255)
    mask = mask.resize((cw, ch), Image.Resampling.LANCZOS)

    out = cropped.copy()
    out.putalpha(mask)
    return out


def encode_bmp_dib(img: Image.Image) -> bytes:
    """编码为标准 32-bit BGRA BMP DIB（ICO 内嵌格式：XOR 图像 + 1bpp AND 掩码）。"""
    w, h = img.size
    rgba = img.convert("RGBA")
    px = rgba.load()

    # BITMAPINFOHEADER (40 bytes): biHeight = 2 * h
    header = struct.pack(
        "<IiiHHIIiiII",
        40,       # biSize
        w,        # biWidth
        h * 2,    # biHeight (XOR + AND)
        1,        # biPlanes
        32,       # biBitCount
        0,        # biCompression (BI_RGB)
        w * h * 4,
        0,
        0,
        0,
        0,
    )

    xor_rows = bytearray()
    and_stride = ((w + 31) // 32) * 4
    and_rows = bytearray()

    # BMP DIB 为自底向上行序
    for y in range(h - 1, -1, -1):
        and_row = bytearray(and_stride)
        for x in range(w):
            r, g, b, a = px[x, y]
            xor_rows.extend((b, g, r, a))
            if a < 128:
                and_row[x // 8] |= 1 << (7 - (x % 8))
        and_rows.extend(and_row)

    return header + bytes(xor_rows) + bytes(and_rows)


def encode_png(img: Image.Image) -> bytes:
    buf = io.BytesIO()
    img.save(buf, format="PNG", optimize=True)
    return buf.getvalue()


def build_ico_entries(master: Image.Image):
    entries = []
    for sz in SIZES:
        resized = master.resize((sz, sz), Image.Resampling.LANCZOS)
        if sz >= 128:
            payload = encode_png(resized)
        else:
            payload = encode_bmp_dib(resized)
        b_w = 0 if sz >= 256 else sz
        b_h = 0 if sz >= 256 else sz
        entries.append((b_w, b_h, 0, 0, 1, 32, payload))
    return entries


def write_ico(entries, ico_path: str) -> None:
    count = len(entries)
    icondir = struct.pack("<HHH", 0, 1, count)
    offset = 6 + 16 * count
    dir_bytes = bytearray()
    payloads = bytearray()
    for b_w, b_h, colors, reserved, planes, bpp, payload in entries:
        dir_bytes.extend(
            struct.pack(
                "<BBBBHHII",
                b_w,
                b_h,
                colors,
                reserved,
                planes,
                bpp,
                len(payload),
                offset,
            )
        )
        payloads.extend(payload)
        offset += len(payload)

    os.makedirs(os.path.dirname(os.path.abspath(ico_path)), exist_ok=True)
    with open(ico_path, "wb") as f:
        f.write(icondir + bytes(dir_bytes) + bytes(payloads))


def build_group_icon_payload(entries) -> bytes:
    out = bytearray(struct.pack("<HHH", 0, 1, len(entries)))
    for idx, (b_w, b_h, colors, reserved, planes, bpp, payload) in enumerate(entries, start=1):
        out.extend(
            struct.pack(
                "<BBBBHHIH",
                b_w,
                b_h,
                colors,
                reserved,
                planes,
                bpp,
                len(payload),
                idx,
            )
        )
    return bytes(out)


def align4(n: int) -> int:
    return (n + 3) & ~3


def write_coff_rsrc_amd64(entries, syso_path: str) -> None:
    """构造仅含 .rsrc 节的 Windows x64 COFF 目标文件（RT_ICON=3, RT_GROUP_ICON=14）。"""
    n_icons = len(entries)
    group_payload = build_group_icon_payload(entries)

    # 资源树布局（目录 → 语言目录 → 数据项 → 数据体）：
    #   root dir: 16 + 2*8 = 32 bytes
    #   type 3 (RT_ICON) dir: 16 + n_icons*8 bytes
    #   type 14 (RT_GROUP_ICON) dir: 16 + 1*8 = 24 bytes
    #   n_icons 个 lang dir: 每个 16 + 8 = 24 bytes
    #   1 个 group lang dir: 16 + 8 = 24 bytes
    #   (n_icons + 1) 个 IMAGE_RESOURCE_DATA_ENTRY: 每个 16 bytes
    #   随后是按 4 字节对齐的各 payload 数据体
    def dir_hdr(n_id: int) -> bytes:
        return struct.pack("<IIHHHH", 0, 0, 0, 0, 0, n_id)

    def dir_ent(res_id: int, offset: int, is_dir: bool) -> bytes:
        val = (0x80000000 | offset) if is_dir else offset
        return struct.pack("<II", res_id, val)

    off = 0
    off_root = off
    off += 16 + 2 * 8

    off_type_icon = off
    off += 16 + n_icons * 8

    off_type_group = off
    off += 16 + 1 * 8

    off_icon_langs = []
    for _ in range(n_icons):
        off_icon_langs.append(off)
        off += 24

    off_group_lang = off
    off += 24

    off_icon_data_entries = []
    for _ in range(n_icons):
        off_icon_data_entries.append(off)
        off += 16

    off_group_data_entry = off
    off += 16

    off = align4(off)
    payload_offsets = []
    all_payloads = bytearray()
    for _, _, _, _, _, _, payload in entries:
        cur_off = off + len(all_payloads)
        payload_offsets.append(cur_off)
        all_payloads.extend(payload)
        pad = align4(len(payload)) - len(payload)
        if pad:
            all_payloads.extend(b"\x00" * pad)

    group_payload_off = off + len(all_payloads)
    all_payloads.extend(group_payload)
    gpad = align4(len(group_payload)) - len(group_payload)
    if gpad:
        all_payloads.extend(b"\x00" * gpad)

    rsrc = bytearray()
    # 1. Root directory (sorted: RT_ICON=3, RT_GROUP_ICON=14)
    rsrc.extend(dir_hdr(2))
    rsrc.extend(dir_ent(3, off_type_icon, True))
    rsrc.extend(dir_ent(14, off_type_group, True))

    # 2. RT_ICON directory (IDs 1..n_icons)
    rsrc.extend(dir_hdr(n_icons))
    for i in range(n_icons):
        rsrc.extend(dir_ent(i + 1, off_icon_langs[i], True))

    # 3. RT_GROUP_ICON directory (ID 1)
    rsrc.extend(dir_hdr(1))
    rsrc.extend(dir_ent(1, off_group_lang, True))

    # 4. Language directories (0x0409)
    for i in range(n_icons):
        rsrc.extend(dir_hdr(1))
        rsrc.extend(dir_ent(0x0409, off_icon_data_entries[i], False))
    rsrc.extend(dir_hdr(1))
    rsrc.extend(dir_ent(0x0409, off_group_data_entry, False))

    # 5. IMAGE_RESOURCE_DATA_ENTRY + relocations (OffsetToData fields)
    relocs = []
    for i, (_, _, _, _, _, _, payload) in enumerate(entries):
        entry_off = len(rsrc)
        relocs.append(entry_off)
        rsrc.extend(struct.pack("<IIII", payload_offsets[i], len(payload), 0, 0))

    group_entry_off = len(rsrc)
    relocs.append(group_entry_off)
    rsrc.extend(struct.pack("<IIII", group_payload_off, len(group_payload), 0, 0))

    while len(rsrc) < off:
        rsrc.append(0)
    rsrc.extend(all_payloads)

    # COFF 文件组装
    ptr_raw = 20 + 40
    ptr_reloc = ptr_raw + len(rsrc)
    ptr_sym = ptr_reloc + len(relocs) * 10

    file_hdr = struct.pack(
        "<HHIIIHH",
        0x8664,       # IMAGE_FILE_MACHINE_AMD64
        1,            # NumberOfSections
        0,            # TimeDateStamp
        ptr_sym,      # PointerToSymbolTable
        1,            # NumberOfSymbols
        0,            # SizeOfOptionalHeader
        0,            # Characteristics
    )
    sec_hdr = struct.pack(
        "<8sIIIIIIHHI",
        b".rsrc\x00\x00\x00",
        0,            # VirtualSize
        0,            # VirtualAddress
        len(rsrc),    # SizeOfRawData
        ptr_raw,      # PointerToRawData
        ptr_reloc,    # PointerToRelocations
        0,            # PointerToLinenumbers
        len(relocs),  # NumberOfRelocations
        0,            # NumberOfLinenumbers
        0x40000040,   # IMAGE_SCN_CNT_INITIALIZED_DATA | IMAGE_SCN_MEM_READ
    )
    reloc_bytes = bytearray()
    for va in relocs:
        # IMAGE_REL_AMD64_ADDR32NB = 0x0003, symbol index = 0 (.rsrc)
        reloc_bytes.extend(struct.pack("<IIH", va, 0, 0x0003))

    sym_bytes = struct.pack(
        "<8sIhHBB",
        b".rsrc\x00\x00\x00",
        0,  # Value
        1,  # SectionNumber (1-based)
        0,  # Type
        3,  # StorageClass: IMAGE_SYM_CLASS_STATIC
        0,  # NumberOfAuxSymbols
    )
    str_tab = struct.pack("<I", 4)

    os.makedirs(os.path.dirname(os.path.abspath(syso_path)), exist_ok=True)
    with open(syso_path, "wb") as f:
        f.write(file_hdr)
        f.write(sec_hdr)
        f.write(bytes(rsrc))
        f.write(bytes(reloc_bytes))
        f.write(sym_bytes)
        f.write(str_tab)


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--src", required=True, help="源图标图像路径")
    parser.add_argument("--ico", required=True, help="输出 .ico 路径")
    parser.add_argument("--syso", required=True, help="输出 x64 .syso 路径")
    parser.add_argument("--preview", default="", help="可选：输出对比预览图路径")
    args = parser.parse_args()

    src_img = Image.open(args.src)
    master = crop_and_mask_badge(src_img)
    entries = build_ico_entries(master)
    write_ico(entries, args.ico)
    write_coff_rsrc_amd64(entries, args.syso)

    if args.preview:
        os.makedirs(os.path.dirname(os.path.abspath(args.preview)), exist_ok=True)
        canvas = Image.new("RGBA", (320, 276), (33, 34, 39, 255))
        p256 = master.resize((256, 256), Image.Resampling.LANCZOS)
        p32 = master.resize((32, 32), Image.Resampling.LANCZOS)
        canvas.alpha_composite(p256, (10, 10))
        canvas.alpha_composite(p32, (278, 122))
        canvas.save(args.preview)

    print(f"generated {args.ico} ({os.path.getsize(args.ico)} bytes) and {args.syso} ({os.path.getsize(args.syso)} bytes)")


if __name__ == "__main__":
    main()
