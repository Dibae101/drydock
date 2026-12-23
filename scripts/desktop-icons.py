#!/usr/bin/env python3
"""Render Drydock's flat, navy terminal mark for the desktop (requires Pillow)."""
from pathlib import Path
from PIL import Image, ImageDraw

out = Path(__file__).resolve().parents[1] / "desktop" / "branding"
out.mkdir(parents=True, exist_ok=True)
scale = 32  # render oversampled from the same 64-unit grid as the web mark
canvas = Image.new("RGBA", (64 * scale, 64 * scale))
paint = ImageDraw.Draw(canvas)

def box(coords):
    return tuple(round(x * scale) for x in coords)

def shape(points, color):
    paint.polygon([box(point) for point in points], fill=color)

def cubic(start, b, c, end):
    return [tuple((1-t)**3*start[k] + 3*(1-t)**2*t*b[k] +
                  3*(1-t)*t*t*c[k] + t**3*end[k] for k in (0, 1))
            for t in (n / 40 for n in range(1, 41))]

navy = "#0d1728"
paint.rounded_rectangle(box((4, 4, 60, 60)), radius=12 * scale, fill=navy)
outer = [(15, 13), (31, 13)] + cubic((31, 13), (42, 13), (50, 19.9), (50, 29.5))
outer += cubic((50, 29.5), (50, 39.1), (42, 46), (31, 46)) + [(15, 46)]
shape(outer, "#f5f8ff")
inner = [(23, 21), (31, 21)] + cubic((31, 21), (38, 21), (42, 24.6), (42, 29.5))
inner += cubic((42, 29.5), (42, 34.4), (38, 38), (31, 38)) + [(23, 38)]
shape(inner, navy)
shape([(28, 23), (32, 23), (38.5, 29.5), (32, 36), (28, 36), (34.5, 29.5)], "#8bbcff")
paint.rounded_rectangle(box((15, 50.5, 50, 54)), radius=1.75*scale, fill="#8bbcff")

icon = canvas.resize((1024, 1024), Image.Resampling.LANCZOS)
icon.save(out / "icon.png")
icon.save(out / "icon.icns")
icon.save(out / "icon.ico", sizes=[(n, n) for n in (16, 24, 32, 48, 64, 128, 256)])
