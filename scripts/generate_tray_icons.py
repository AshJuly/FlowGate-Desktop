#!/usr/bin/env python3
"""
Generate FlowGate Desktop three-state multi-size Windows tray icons (.ico).

Produces 7-size PNG-compressed ICO files (16, 24, 32, 48, 64, 128, 256 px)
in internal/tray/assets/ matching the Refined-C F-circuit geometry defined in
scripts/generate_icons.ps1:
  - tray-off.ico   : Monochrome grey (routing disabled)
  - tray-on.ico    : Color (cyan + orange branches) + bottom-right green dot
  - tray-error.ico : Color (cyan + orange branches) + bottom-right yellow warning badge

Usage:
  python3 scripts/generate_tray_icons.py
"""

from __future__ import annotations

import io
import os
import struct
from pathlib import Path
from PIL import Image, ImageDraw

ICO_SIZES = (16, 24, 32, 48, 64, 128, 256)
MASTER = 1024


def render_base_refined_c(monochrome: bool = False) -> Image.Image:
    """Render Refined-C F-circuit master icon at 1024x1024 (mirrors generate_icons.ps1)."""
    img = Image.new("RGBA", (MASTER, MASTER), (0, 0, 0, 0))
    draw = ImageDraw.Draw(img)

    if monochrome:
        bg_fill = (43, 49, 59, 255)       # #2B313B
        border_col = (75, 85, 99, 255)    # #4B5563
        upper_col = (148, 163, 184, 255)  # #94A3B8
        lower_col = (100, 116, 139, 255)  # #64748B
        spine_col = (203, 213, 225, 255)  # #CBD5E1
    else:
        bg_fill = (30, 34, 43, 255)       # #1E222B
        border_col = (56, 66, 84, 255)    # #384254
        upper_col = (34, 211, 238, 255)   # #22D3EE (cyan)
        lower_col = (251, 146, 60, 255)   # #FB923C (orange)
        spine_col = (248, 250, 252, 255)  # #F8FAFC (white)

    # Rounded square container (x=16, y=16, w=992, h=992, r=220, stroke=16)
    draw.rounded_rectangle(
        [16, 16, 16 + 992, 16 + 992],
        radius=220,
        fill=bg_fill,
        outline=border_col,
        width=16,
    )

    # Upper branch: rect (332, 244, w=384, h=104) + circle center (716, 296) r=88
    draw.rectangle([332, 244, 332 + 384, 244 + 104], fill=upper_col)
    draw.ellipse([716 - 88, 296 - 88, 716 + 88, 296 + 88], fill=upper_col)

    # Lower branch: rect (332, 508, w=316, h=104) + circle center (648, 560) r=88
    draw.rectangle([332, 508, 332 + 316, 508 + 104], fill=lower_col)
    draw.ellipse([648 - 88, 560 - 88, 648 + 88, 560 + 88], fill=lower_col)

    # Left vertical spine: x=244..348, y=244..820, rounded outer corners r=24
    draw.rounded_rectangle([244, 244, 348, 820], radius=24, fill=spine_col)
    # Square off top-right corner of spine to match exact Generate-Icons path
    draw.rectangle([310, 244, 348, 282], fill=spine_col)

    return img


def draw_green_dot_badge(img: Image.Image) -> None:
    """Draw a high-contrast green status dot in the bottom-right corner."""
    draw = ImageDraw.Draw(img)
    cx, cy = 804, 804
    outer_r = 204
    inner_r = 152

    # Dark ring halo so the green dot pops on both light and dark taskbars
    draw.ellipse(
        [cx - outer_r, cy - outer_r, cx + outer_r, cy + outer_r],
        fill=(17, 24, 39, 255),
    )
    # Vivid emerald dot (#22C55E)
    draw.ellipse(
        [cx - inner_r, cy - inner_r, cx + inner_r, cy + inner_r],
        fill=(34, 197, 94, 255),
    )


def draw_yellow_warning_badge(img: Image.Image) -> None:
    """Draw a high-contrast yellow warning badge with '!' in the bottom-right corner."""
    draw = ImageDraw.Draw(img)
    cx, cy = 796, 796
    outer_r = 212
    inner_r = 166

    # Dark outer halo for crisp silhouette at 16x16
    draw.ellipse(
        [cx - outer_r, cy - outer_r, cx + outer_r, cy + outer_r],
        fill=(17, 24, 39, 255),
    )
    # Vivid amber/yellow fill (#FACC15)
    draw.ellipse(
        [cx - inner_r, cy - inner_r, cx + inner_r, cy + inner_r],
        fill=(250, 204, 21, 255),
    )
    # Crisp dark exclamation mark
    draw.rounded_rectangle(
        [cx - 26, cy - 104, cx + 26, cy + 20],
        radius=22,
        fill=(17, 24, 39, 255),
    )
    draw.ellipse(
        [cx - 28, cy + 50, cx + 28, cy + 106],
        fill=(17, 24, 39, 255),
    )


def write_multi_size_ico(master: Image.Image, out_path: Path) -> None:
    """Downsample master 1024x1024 image with Lanczos and write PNG-in-ICO."""
    blobs: list[bytes] = []
    for sz in ICO_SIZES:
        resized = master.resize((sz, sz), Image.Resampling.LANCZOS)
        buf = io.BytesIO()
        resized.save(buf, format="PNG", optimize=True)
        blobs.append(buf.getvalue())

    out_path.parent.mkdir(parents=True, exist_ok=True)
    with open(out_path, "wb") as f:
        # ICONDIR: Reserved(0), Type(1=ICO), Count
        f.write(struct.pack("<HHH", 0, 1, len(ICO_SIZES)))
        offset = 6 + 16 * len(ICO_SIZES)
        for sz, blob in zip(ICO_SIZES, blobs):
            dim = 0 if sz >= 256 else sz
            f.write(struct.pack("<BBBBHHII", dim, dim, 0, 0, 1, 32, len(blob), offset))
            offset += len(blob)
        for blob in blobs:
            f.write(blob)


def main() -> None:
    repo_root = Path(__file__).resolve().parent.parent
    tray_dir = repo_root / "internal" / "tray" / "assets"

    off_img = render_base_refined_c(monochrome=True)
    write_multi_size_ico(off_img, tray_dir / "tray-off.ico")

    on_img = render_base_refined_c(monochrome=False)
    draw_green_dot_badge(on_img)
    write_multi_size_ico(on_img, tray_dir / "tray-on.ico")

    err_img = render_base_refined_c(monochrome=False)
    draw_yellow_warning_badge(err_img)
    write_multi_size_ico(err_img, tray_dir / "tray-error.ico")

    for name in ("tray-off.ico", "tray-on.ico", "tray-error.ico"):
        p = tray_dir / name
        print(f"Generated {os.path.relpath(p, repo_root)} ({p.stat().st_size} bytes)")


if __name__ == "__main__":
    main()
