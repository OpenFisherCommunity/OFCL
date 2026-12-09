#!/usr/bin/env python3
"""从品牌源图提取六边形渔夫与鲨鱼徽标，生成：
1) 多尺寸 icon.ico 与 Windows amd64 .syso 资源文件；
2) cmd/join/brand_logo_mask.png（256x256 RGBA：RGB=表面因子，A=外轮廓透明蒙版，用于主题自适应着色）；
3) 可选：更新 cmd/launcher/panel.html 内嵌自适应 CSS mask 图标与多主题预览图。
"""

import argparse
import base64
from collections import deque
import io
import os
import re
import struct
from PIL import Image, ImageDraw, ImageFilter


SIZES = [16, 24, 32, 48, 64, 128, 256]

# 六套内建主题，用于生成可视化预览图（与 cmd/join/theme.go 保持一致）。
PREVIEW_THEMES = [
    ("emerald", False, (12, 17, 24), (231, 236, 242), (47, 212, 138), (95, 229, 172)),
    ("ocean", False, (8, 16, 28), (230, 240, 250), (56, 189, 248), (125, 211, 252)),
    ("amber", False, (17, 15, 13), (245, 239, 230), (245, 158, 11), (251, 191, 36)),
    ("violet", False, (15, 13, 26), (237, 233, 254), (167, 139, 250), (196, 181, 253)),
    ("crimson", False, (20, 13, 16), (249, 234, 238), (251, 113, 133), (253, 164, 175)),
    ("light", True, (232, 238, 246), (15, 23, 42), (16, 185, 129), (5, 150, 105)),
]


def mix_rgb(c1, c2, t: float):
    t = max(0.0, min(1.0, t))
    return tuple(int(round(c1[i] + (c2[i] - c1[i]) * t)) for i in range(3))


def extract_badge_masks(src: Image.Image) -> tuple[Image.Image, Image.Image]:
    """提取源图六边形+浪花的外轮廓蒙版（sil）和表面/镂空因子（surf），居中裁成正方形。"""
    gray = src.convert("L")
    w, h = gray.size
    px = gray.load()

    # 亮面徽标（含右下微弱金属渐变 ≥165）与深色背景/镂空（≤48）之间做平滑斜坡抗锯齿。
    lo, hi = 85.0, 140.0
    surf = Image.new("L", (w, h), 0)
    spx = surf.load()
    for y in range(h):
        for x in range(w):
            t = (px[x, y] - lo) / (hi - lo)
            if t < 0.0:
                t = 0.0
            elif t > 1.0:
                t = 1.0
            spx[x, y] = int(round(t * 255))

    # 定位上半部（无底部浪花外溢）确定六边形左右边界与上下顶点。
    mid_y = int(h * 0.65)
    xs_upper = [x for y in range(h // 10, mid_y) for x in range(w) if spx[x, y] >= 128]
    ys_all = [y for y in range(h // 10, h - h // 10) for x in range(w) if spx[x, y] >= 128]
    if not xs_upper or not ys_all:
        raise RuntimeError("无法在源图中识别亮面徽标区域")

    x_min, x_max = min(xs_upper), max(xs_upper)
    y_min, y_max = min(ys_all), max(ys_all)
    cx = (x_min + x_max) / 2.0

    # 测定左右垂直侧边的起止高度，使六边形内接多边形紧贴实际轮廓。
    left_ys = [y for y in range(y_min, y_max) if spx[min(w - 1, x_min + 6), y] >= 128]
    right_ys = [y for y in range(y_min, y_max) if spx[max(0, x_max - 6), y] >= 128]
    y_side_top = min(left_ys + right_ys) if (left_ys or right_ys) else int(y_min + (y_max - y_min) * 0.24)
    y_side_bot = max(left_ys + right_ys) if (left_ys or right_ys) else int(y_min + (y_max - y_min) * 0.77)

    # 仅闭合钓竿末端与底部浪花处的细小缺口，避免外溢三角形被误封入。
    bin_mask = surf.point(lambda p: 255 if p >= 128 else 0)
    closed = bin_mask.filter(ImageFilter.MaxFilter(11)).filter(ImageFilter.MinFilter(11))
    cpx = closed.load()

    hex_mask = Image.new("L", (w, h), 0)
    draw = ImageDraw.Draw(hex_mask)
    draw.polygon(
        [
            (cx, y_min + 4),
            (x_max - 3, y_side_top),
            (x_max - 3, y_side_bot),
            (cx, y_max - 4),
            (x_min + 3, y_side_bot),
            (x_min + 3, y_side_top),
        ],
        fill=255,
    )
    hpx = hex_mask.load()
    for y in range(h):
        for x in range(w):
            if hpx[x, y] == 0 and spx[x, y] < 128:
                cpx[x, y] = 0

    ext = [[False] * w for _ in range(h)]
    q = deque()
    for x in range(w):
        for y in (0, h - 1):
            if cpx[x, y] == 0 and not ext[y][x]:
                ext[y][x] = True
                q.append((x, y))
    for y in range(h):
        for x in (0, w - 1):
            if cpx[x, y] == 0 and not ext[y][x]:
                ext[y][x] = True
                q.append((x, y))
    while q:
        qx, qy = q.popleft()
        for nx, ny in ((qx - 1, qy), (qx + 1, qy), (qx, qy - 1), (qx, qy + 1)):
            if 0 <= nx < w and 0 <= ny < h and not ext[ny][nx] and cpx[nx, ny] == 0:
                ext[ny][nx] = True
                q.append((nx, ny))

    sil = Image.new("L", (w, h), 0)
    silpx = sil.load()
    for y in range(h):
        for x in range(w):
            if not ext[y][x]:
                silpx[x, y] = 255
            elif spx[x, y] > 0:
                silpx[x, y] = spx[x, y]

    # 紧贴包含浪花尖端在内的真实外接矩形，留约 4% 呼吸边距后居中裁成正方形。
    bxs = [x for y in range(h) for x in range(w) if silpx[x, y] > 16]
    bys = [y for y in range(h) for x in range(w) if silpx[x, y] > 16]
    bx0, bx1 = min(bxs), max(bxs)
    by0, by1 = min(bys), max(bys)
    bw = bx1 - bx0 + 1
    bh = by1 - by0 + 1
    side = int(round(max(bw, bh) * 1.08))
    bcx = (bx0 + bx1) / 2.0
    bcy = (by0 + by1) / 2.0
    left = int(round(bcx - side / 2.0))
    top = int(round(bcy - side / 2.0))

    surf_sq = Image.new("L", (side, side), 0)
    sil_sq = Image.new("L", (side, side), 0)
    surf_sq.paste(surf.crop((max(0, left), max(0, top), min(w, left + side), min(h, top + side))), (max(0, -left), max(0, -top)))
    sil_sq.paste(sil.crop((max(0, left), max(0, top), min(w, left + side), min(h, top + side))), (max(0, -left), max(0, -top)))
    return surf_sq, sil_sq


def build_brand_mask_rgba(surf_sq: Image.Image, sil_sq: Image.Image, size: int = 256) -> Image.Image:
    """生成 256x256 RGBA 遮罩资源：RGB=表面因子（255=徽标亮面，0=渔夫/鲨鱼镂空），A=外轮廓透明蒙版。"""
    surf = surf_sq.resize((size, size), Image.Resampling.LANCZOS)
    sil = sil_sq.resize((size, size), Image.Resampling.LANCZOS)
    return Image.merge("RGBA", (surf, surf, surf, sil))


def build_web_cutout_mask_png(surf_sq: Image.Image, size: int = 96) -> bytes:
    """生成用于 Web CSS mask-image 的纯镂空 PNG（亮面不透明，背景与渔夫/鲨鱼透明）。"""
    alpha = surf_sq.resize((size, size), Image.Resampling.LANCZOS)
    white = Image.new("L", (size, size), 255)
    rgba = Image.merge("RGBA", (white, white, white, alpha))
    return encode_png(rgba)


def render_badge_rgba(
    surf_sq: Image.Image,
    sil_sq: Image.Image,
    size: int,
    top_rgb,
    bot_rgb,
    ink_rgb,
    rim_rgb=None,
) -> Image.Image:
    """按指定主题渐变色与镂空墨色合成 RGBA 徽标图。"""
    surf = surf_sq.resize((size, size), Image.Resampling.LANCZOS)
    sil = sil_sq.resize((size, size), Image.Resampling.LANCZOS)
    if rim_rgb is not None:
        # 仅在桌面 .ico/.syso 中做极细深色外描边，保证浅色任务栏也能清晰辨识边缘。
        dilated = sil.filter(ImageFilter.MaxFilter(3))
    else:
        dilated = sil

    out = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    spx = surf.load()
    apx = sil.load()
    dpx = dilated.load()
    opx = out.load()
    denom = max(1, size - 1)
    for y in range(size):
        grad = mix_rgb(top_rgb, bot_rgb, y / denom)
        for x in range(size):
            a = apx[x, y]
            da = dpx[x, y]
            if a == 0 and da == 0:
                continue
            f = spx[x, y] / 255.0
            fg = mix_rgb(ink_rgb, grad, f)
            if rim_rgb is not None and da > a:
                t = a / float(da) if da > 0 else 0.0
                col = mix_rgb(rim_rgb, fg, t)
                opx[x, y] = (col[0], col[1], col[2], da)
            else:
                opx[x, y] = (fg[0], fg[1], fg[2], a)
    return out


def encode_bmp_dib(img: Image.Image) -> bytes:
    """编码为标准 32-bit BGRA BMP DIB（ICO 内嵌格式：XOR 图像 + 1bpp AND 掩码）。"""
    w, h = img.size
    rgba = img.convert("RGBA")
    px = rgba.load()

    header = struct.pack(
        "<IiiHHIIiiII",
        40,
        w,
        h * 2,
        1,
        32,
        0,
        w * h * 4,
        0,
        0,
        0,
        0,
    )

    xor_rows = bytearray()
    and_stride = ((w + 31) // 32) * 4
    and_rows = bytearray()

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


def build_ico_entries(surf_sq: Image.Image, sil_sq: Image.Image):
    """生成透明背景、金属银灰徽标 + 深墨剪影 + 细深边的高对比多尺寸图标条目。"""
    entries = []
    for sz in SIZES:
        rendered = render_badge_rgba(
            surf_sq,
            sil_sq,
            sz,
            top_rgb=(255, 255, 255),
            bot_rgb=(224, 224, 224),
            ink_rgb=(10, 10, 10),
            rim_rgb=(14, 14, 14) if sz >= 24 else None,
        )
        if sz >= 128:
            payload = encode_png(rendered)
        else:
            payload = encode_bmp_dib(rendered)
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

    def dir_hdr(n_id: int) -> bytes:
        return struct.pack("<IIHHHH", 0, 0, 0, 0, 0, n_id)

    def dir_ent(res_id: int, offset: int, is_dir: bool) -> bytes:
        val = (0x80000000 | offset) if is_dir else offset
        return struct.pack("<II", res_id, val)

    off = 0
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
    rsrc.extend(dir_hdr(2))
    rsrc.extend(dir_ent(3, off_type_icon, True))
    rsrc.extend(dir_ent(14, off_type_group, True))

    rsrc.extend(dir_hdr(n_icons))
    for i in range(n_icons):
        rsrc.extend(dir_ent(i + 1, off_icon_langs[i], True))

    rsrc.extend(dir_hdr(1))
    rsrc.extend(dir_ent(1, off_group_lang, True))

    for i in range(n_icons):
        rsrc.extend(dir_hdr(1))
        rsrc.extend(dir_ent(0x0409, off_icon_data_entries[i], False))
    rsrc.extend(dir_hdr(1))
    rsrc.extend(dir_ent(0x0409, off_group_data_entry, False))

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

    ptr_raw = 20 + 40
    ptr_reloc = ptr_raw + len(rsrc)
    ptr_sym = ptr_reloc + len(relocs) * 10

    file_hdr = struct.pack(
        "<HHIIIHH",
        0x8664,
        1,
        0,
        ptr_sym,
        1,
        0,
        0,
    )
    sec_hdr = struct.pack(
        "<8sIIIIIIHHI",
        b".rsrc\x00\x00\x00",
        0,
        0,
        len(rsrc),
        ptr_raw,
        ptr_reloc,
        0,
        len(relocs),
        0,
        0x40000040,
    )
    reloc_bytes = bytearray()
    for va in relocs:
        reloc_bytes.extend(struct.pack("<IIH", va, 0, 0x0003))

    sym_bytes = struct.pack(
        "<8sIhHBB",
        b".rsrc\x00\x00\x00",
        0,
        1,
        0,
        3,
        0,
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


def write_theme_preview(surf_sq: Image.Image, sil_sq: Image.Image, preview_path: str) -> None:
    """生成 6 套主题下的 Logo 适配效果预览图。"""
    cell_w, cell_h = 156, 170
    canvas = Image.new("RGBA", (cell_w * len(PREVIEW_THEMES), cell_h), (12, 17, 24, 255))
    draw = ImageDraw.Draw(canvas)
    for idx, (tid, is_light, sidebar_bg, text_col, accent, accent_hi) in enumerate(PREVIEW_THEMES):
        x0 = idx * cell_w
        draw.rectangle([x0, 0, x0 + cell_w - 1, cell_h - 1], fill=sidebar_bg + (255,))
        if is_light:
            top_rgb = mix_rgb(accent, text_col, 0.22)
            bot_rgb = mix_rgb(accent_hi, text_col, 0.38)
            ink_rgb = (255, 255, 255)
        else:
            top_rgb = mix_rgb(text_col, accent_hi, 0.35)
            bot_rgb = mix_rgb(accent, text_col, 0.25)
            ink_rgb = mix_rgb(sidebar_bg, (0, 0, 0), 0.25)
        big = render_badge_rgba(surf_sq, sil_sq, 96, top_rgb, bot_rgb, ink_rgb)
        small = render_badge_rgba(surf_sq, sil_sq, 38, top_rgb, bot_rgb, ink_rgb)
        canvas.alpha_composite(big, (x0 + (cell_w - 96) // 2, 14))
        canvas.alpha_composite(small, (x0 + (cell_w - 38) // 2, 120))
    os.makedirs(os.path.dirname(os.path.abspath(preview_path)), exist_ok=True)
    canvas.save(preview_path)


def update_panel_html_logo(panel_path: str, web_mask_png: bytes) -> None:
    """将自适应 CSS mask-image Logo 写入 cmd/launcher/panel.html 的 .brand-mark。"""
    b64 = base64.b64encode(web_mask_png).decode("ascii")
    data_uri = f"data:image/png;base64,{b64}"
    with open(panel_path, "r", encoding="utf-8") as f:
        html = f.read()

    # 1. 替换头部样式里的 .brand-mark svg
    css_rule = (
        f".brand-mark .brand-logo{{width:22px;height:22px;display:block;background:currentColor;"
        f"-webkit-mask:url('{data_uri}') center/contain no-repeat;"
        f"mask:url('{data_uri}') center/contain no-repeat}}"
    )
    if ".brand-mark .brand-logo{" in html:
        html = re.sub(r"\.brand-mark \.brand-logo\{[^}]+\}", css_rule, html, count=1)
    else:
        html = html.replace(".brand-mark svg{width:17px;height:17px}", css_rule, 1)

    # 2. 替换旧版渔夫小鱼 SVG 为自适应 mask 元素
    html = re.sub(
        r'<div class="brand-mark">.*?</div>',
        '<div class="brand-mark"><span class="brand-logo" aria-hidden="true"></span></div>',
        html,
        count=1,
        flags=re.DOTALL,
    )

    with open(panel_path, "w", encoding="utf-8", newline="\n") as f:
        f.write(html)


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--src", required=True, help="源图标图像路径")
    parser.add_argument("--ico", required=True, help="输出 .ico 路径")
    parser.add_argument("--syso", required=True, help="输出 x64 .syso 路径")
    parser.add_argument("--brand-mask", default="", help="可选：输出 256x256 主题自适应遮罩 PNG 路径")
    parser.add_argument("--panel-html", default="", help="可选：同步更新 launcher panel.html 里的自适应 Logo")
    parser.add_argument("--preview", default="", help="可选：输出桌面图标对比预览图路径")
    parser.add_argument("--theme-preview", default="", help="可选：输出 6 套主题配色下的 Logo 预览图路径")
    args = parser.parse_args()

    src_img = Image.open(args.src)
    surf_sq, sil_sq = extract_badge_masks(src_img)
    entries = build_ico_entries(surf_sq, sil_sq)
    write_ico(entries, args.ico)
    write_coff_rsrc_amd64(entries, args.syso)

    if args.brand_mask:
        mask_rgba = build_brand_mask_rgba(surf_sq, sil_sq, 256)
        os.makedirs(os.path.dirname(os.path.abspath(args.brand_mask)), exist_ok=True)
        mask_rgba.save(args.brand_mask, format="PNG", optimize=True)
        print(f"generated {args.brand_mask} ({os.path.getsize(args.brand_mask)} bytes)")

    if args.panel_html:
        web_png = build_web_cutout_mask_png(surf_sq, 96)
        update_panel_html_logo(args.panel_html, web_png)
        print(f"updated {args.panel_html} with adaptive mask logo ({len(web_png)} bytes png)")

    if args.preview:
        os.makedirs(os.path.dirname(os.path.abspath(args.preview)), exist_ok=True)
        canvas = Image.new("RGBA", (320, 276), (33, 34, 39, 255))
        p256 = render_badge_rgba(surf_sq, sil_sq, 256, (244, 247, 250), (204, 214, 224), (18, 24, 32), (16, 22, 30))
        p32 = render_badge_rgba(surf_sq, sil_sq, 32, (244, 247, 250), (204, 214, 224), (18, 24, 32), (16, 22, 30))
        canvas.alpha_composite(p256, (10, 10))
        canvas.alpha_composite(p32, (278, 122))
        canvas.save(args.preview)

    if args.theme_preview:
        write_theme_preview(surf_sq, sil_sq, args.theme_preview)

    print(f"generated {args.ico} ({os.path.getsize(args.ico)} bytes) and {args.syso} ({os.path.getsize(args.syso)} bytes)")


if __name__ == "__main__":
    main()
