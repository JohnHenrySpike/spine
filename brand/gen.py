#!/usr/bin/env python3
"""Генератор логотипа и иконок spine: знак Backbone Bus + монолинейная надпись."""
import math
import os
import shutil
import struct
import sys
import zlib

BRAND_DIR = os.path.dirname(os.path.abspath(__file__))
REPO_ROOT = os.path.dirname(BRAND_DIR)
PUBLIC_DIR = os.path.join(REPO_ROOT, "web", "public")

OUT = sys.argv[1] if len(sys.argv) > 1 else BRAND_DIR

BLUE = "#3b82f6"
BLUE_LIGHT = "#60a5fa"
INDIGO_DARK = "#4f46e5"
INK = "#1c2b3a"
INK_DARK = "#e6edf7"

BLUE_RGB = (59, 130, 246)
LIGHT_RGB = (96, 165, 250)
DARK_RGB = (79, 70, 229)


def f(v: float) -> str:
    s = f"{v:.2f}".rstrip("0").rstrip(".")
    return "0" if s == "-0" else s


# ---------- знак Backbone Bus ----------
# viewBox 0 0 64 64: центральный хребет x=32 (y=8..56) и 4 east-west узла в S-ритме.
NODES = (
    (50.0, 13.0),
    (14.0, 25.0),
    (50.0, 39.0),
    (14.0, 51.0),
)

BRANCH_PATH = (
    "M 32,8 V 56 "
    "M 32,20 A 7,7 0 0 1 39,13 H 49 "
    "M 32,32 A 7,7 0 0 0 25,25 H 15 "
    "M 32,32 A 7,7 0 0 0 39,39 H 49 "
    "M 32,44 A 7,7 0 0 1 25,51 H 15"
)


def mark_svg(paint: str, small: bool = False) -> str:
    """SVG-элементы знака.

    small=True — усиленные толщины под 16–32 px (favicon и apple-touch-icon).
    """
    sw, r = (6.6, 5.7) if small else (5.8, 5.2)
    circles = "".join(
        f'<circle cx="{f(cx)}" cy="{f(cy)}" r="{f(r)}" fill="{paint}"/>'
        for cx, cy in NODES
    )
    return (
        f'<path d="{BRANCH_PATH}" fill="none" stroke="{paint}" '
        f'stroke-width="{f(sw)}" stroke-linecap="round" stroke-linejoin="round"/>'
        f"{circles}"
    )


# ---------- надпись «spine», монолиния ----------
# x-height 100 (оси штрихов y=11..89 при толщине 22), точка над i до -24, хвост p до 128.
SW = 22
LETTERS = [
    # s
    ("M 55,30 A 20,20 0 1 0 35,50 A 20,20 0 1 1 15,70", 66),
    # p
    ("M 11,11 V 128 M 11,50 A 34,39 0 1 1 79,50 A 34,39 0 1 1 11,50", 80),
    # i
    ("M 11,14 V 89 M 11,-24 V -23.8", 22),
    # n
    ("M 11,89 V 11 M 11,41 A 30,30 0 0 1 71,41 V 89", 82),
    # e (правый край со скруглённым штрихом 22 выступает до 79 + 11 = 90)
    ("M 1,50 H 79 A 39,39 0 1 0 67.6,77.6", 90),
]
GAP = 24


def wordmark_paths() -> tuple[str, float]:
    x = 0.0
    parts = []
    for d, w in LETTERS:
        parts.append(f'<path d="{d}" transform="translate({f(x)} 0)"/>')
        x += w + GAP
    return "".join(parts), x - GAP


WM, WM_W = wordmark_paths()

GRAD = (
    '<linearGradient id="sg" gradientUnits="userSpaceOnUse" x1="8" y1="6" x2="56" y2="58">'
    f'<stop offset="0" stop-color="{BLUE_LIGHT}"/>'
    f'<stop offset="1" stop-color="{INDIGO_DARK}"/>'
    "</linearGradient>"
)


# ---------- точная растеризация PNG (SDF + 4x4 supersampling, stdlib) ----------
def _dist_seg_v(x: float, y: float, x0: float, y0: float, y1: float) -> float:
    cy = min(max(y, y0), y1)
    return math.hypot(x - x0, y - cy)


def _dist_seg_h(x: float, y: float, x0: float, x1: float, y0: float) -> float:
    lo, hi = (x0, x1) if x0 <= x1 else (x1, x0)
    cx = min(max(x, lo), hi)
    return math.hypot(x - cx, y - y0)


def _dist_qarc(x: float, y: float, acx: float, acy: float, r: float, sx: float, sy: float) -> float:
    u = sx * (x - acx)
    v = sy * (y - acy)
    if u >= 0.0 and v >= 0.0:
        return abs(math.hypot(u, v) - r)
    return min(math.hypot(u - r, v), math.hypot(u, v - r))


def mark_sdf(x: float, y: float, small: bool = True) -> float:
    sw, r_node = (6.6, 5.7) if small else (5.8, 5.2)
    hw = sw * 0.5

    d = _dist_seg_v(x, y, 32.0, 8.0, 56.0) - hw

    # 4 четверть-дуги + 4 горизонтальных участка
    branches = (
        (39.0, 20.0, -1.0, -1.0, 39.0, 49.0, 13.0),
        (25.0, 32.0, 1.0, -1.0, 15.0, 25.0, 25.0),
        (39.0, 32.0, -1.0, 1.0, 39.0, 49.0, 39.0),
        (25.0, 44.0, 1.0, 1.0, 15.0, 25.0, 51.0),
    )
    for acx, acy, sx, sy, hx0, hx1, hy in branches:
        da = _dist_qarc(x, y, acx, acy, 7.0, sx, sy) - hw
        if da < d:
            d = da
        dh = _dist_seg_h(x, y, hx0, hx1, hy) - hw
        if dh < d:
            d = dh

    for ncx, ncy in NODES:
        dn = math.hypot(x - ncx, y - ncy) - r_node
        if dn < d:
            d = dn

    return d


def write_png_rgba(path: str, width: int, height: int, raw_rows: list[bytes]) -> None:
    def chunk(tag: bytes, data: bytes) -> bytes:
        return (
            struct.pack(">I", len(data))
            + tag
            + data
            + struct.pack(">I", zlib.crc32(tag + data) & 0xFFFFFFFF)
        )

    ihdr = struct.pack(">IIBBBBB", width, height, 8, 6, 0, 0, 0)
    idat = zlib.compress(b"".join(b"\x00" + row for row in raw_rows), 9)
    with open(path, "wb") as fh:
        fh.write(b"\x89PNG\r\n\x1a\n")
        fh.write(chunk(b"IHDR", ihdr))
        fh.write(chunk(b"IDAT", idat))
        fh.write(chunk(b"IEND", b""))


def render_favicon_png(path: str, size: int = 64) -> None:
    sub = 4
    step = 1.0 / sub
    scale = 64.0 / size
    r, g, b = BLUE_RGB
    rows: list[bytes] = []
    for py in range(size):
        row = bytearray(size * 4)
        for px in range(size):
            cov = 0.0
            for sy in range(sub):
                wy = (py + (sy + 0.5) * step) * scale
                for sx in range(sub):
                    wx = (px + (sx + 0.5) * step) * scale
                    if mark_sdf(wx, wy, small=True) <= 0.0:
                        cov += 1.0
            a = round(255.0 * cov / (sub * sub))
            off = px * 4
            if a > 0:
                row[off] = r
                row[off + 1] = g
                row[off + 2] = b
                row[off + 3] = a
        rows.append(bytes(row))
    write_png_rgba(path, size, size, rows)


def render_apple_touch_png(path: str, size: int = 180) -> None:
    sub = 4
    step = 1.0 / sub
    scale = 64.0 / size
    inner_scale = 0.76
    gx1, gy1, gx2, gy2 = 8.0, 6.0, 56.0, 58.0
    gdx, gdy = gx2 - gx1, gy2 - gy1
    g_len2 = gdx * gdx + gdy * gdy

    rows: list[bytes] = []
    for py in range(size):
        row = bytearray(size * 4)
        cy_w = (py + 0.5) * scale
        for px in range(size):
            cx_w = (px + 0.5) * scale
            t = ((cx_w - gx1) * gdx + (cy_w - gy1) * gdy) / g_len2
            t = 0.0 if t < 0.0 else (1.0 if t > 1.0 else t)
            bg_r = LIGHT_RGB[0] + (DARK_RGB[0] - LIGHT_RGB[0]) * t
            bg_g = LIGHT_RGB[1] + (DARK_RGB[1] - LIGHT_RGB[1]) * t
            bg_b = LIGHT_RGB[2] + (DARK_RGB[2] - LIGHT_RGB[2]) * t

            cov = 0.0
            for sy in range(sub):
                wy = (py + (sy + 0.5) * step) * scale
                my = 32.0 + (wy - 32.0) / inner_scale
                for sx in range(sub):
                    wx = (px + (sx + 0.5) * step) * scale
                    mx = 32.0 + (wx - 32.0) / inner_scale
                    if mark_sdf(mx, my, small=True) <= 0.0:
                        cov += 1.0
            alpha = cov / (sub * sub)

            off = px * 4
            row[off] = round(bg_r * (1.0 - alpha) + 255.0 * alpha)
            row[off + 1] = round(bg_g * (1.0 - alpha) + 255.0 * alpha)
            row[off + 2] = round(bg_b * (1.0 - alpha) + 255.0 * alpha)
            row[off + 3] = 255
        rows.append(bytes(row))
    write_png_rgba(path, size, size, rows)


def write(name: str, content: str) -> None:
    os.makedirs(OUT, exist_ok=True)
    with open(os.path.join(OUT, name), "w", encoding="utf-8") as fh:
        fh.write(content)


def main() -> None:
    # favicon: плоский цвет, усиленные пропорции под 16–32 px
    write(
        "favicon.svg",
        f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">{mark_svg(BLUE, small=True)}</svg>\n',
    )

    # иконка для iOS/Android («На экран Домой»): градиентный фон, белый знак
    write(
        "apple-touch-icon.svg",
        f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><defs>{GRAD}</defs>'
        f'<rect width="64" height="64" fill="url(#sg)"/>'
        f'<g transform="translate(32 32) scale(0.76) translate(-32 -32)">{mark_svg("#fff", small=True)}</g></svg>\n',
    )

    # знак с градиентом (для шапки, логина, OAuth и документации)
    write(
        "mark.svg",
        f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><defs>{GRAD}</defs>'
        f'{mark_svg("url(#sg)")}</svg>\n',
    )

    # полный логотип: знак + монолинейная надпись «spine»
    mark_h = 64
    scale = 0.28
    wm_x = 74
    wm_dy = 18.0  # середина строчных (50 * 0.28 = 14) ровно на центре знака y=32
    total_w = wm_x + WM_W * scale + 2

    logo_style = (
        f".wm{{fill:none;stroke:{INK};stroke-width:{SW};stroke-linecap:round;stroke-linejoin:round}}"
        f"@media (prefers-color-scheme:dark){{.wm{{stroke:{INK_DARK}}}}}"
    )
    write(
        "logo.svg",
        f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {f(total_w)} {mark_h}" '
        f'width="{f(total_w)}" height="{mark_h}" role="img" aria-label="spine">'
        f"<style>{logo_style}</style><defs>{GRAD}</defs>"
        f'{mark_svg("url(#sg)")}'
        f'<g class="wm" transform="translate({wm_x} {f(wm_dy)}) scale({scale})">{WM}</g>'
        "</svg>\n",
    )

    for suffix, ink in (("light", INK), ("dark", INK_DARK)):
        style = f".wm{{fill:none;stroke:{ink};stroke-width:{SW};stroke-linecap:round;stroke-linejoin:round}}"
        write(
            f"logo-{suffix}.svg",
            f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {f(total_w)} {mark_h}" '
            f'width="{f(total_w)}" height="{mark_h}" role="img" aria-label="spine">'
            f"<style>{style}</style><defs>{GRAD}</defs>"
            f'{mark_svg("url(#sg)")}'
            f'<g class="wm" transform="translate({wm_x} {f(wm_dy)}) scale({scale})">{WM}</g>'
            "</svg>\n",
        )

    # синхронизируем web/public/, если запускаем генератор по умолчанию в brand/
    if os.path.abspath(OUT) == os.path.abspath(BRAND_DIR):
        os.makedirs(PUBLIC_DIR, exist_ok=True)
        for svg_name in ("favicon.svg", "mark.svg", "logo.svg"):
            shutil.copyfile(os.path.join(BRAND_DIR, svg_name), os.path.join(PUBLIC_DIR, svg_name))
        render_favicon_png(os.path.join(PUBLIC_DIR, "favicon.png"), size=64)
        render_apple_touch_png(os.path.join(PUBLIC_DIR, "apple-touch-icon.png"), size=180)


if __name__ == "__main__":
    main()
