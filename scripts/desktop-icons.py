#!/usr/bin/env python3
"""Render the canonical Drydock SVG for desktop packaging (requires Pillow)."""
from pathlib import Path
from xml.etree import ElementTree
from PIL import Image, ImageDraw

root = Path(__file__).resolve().parents[1]
source = ElementTree.parse(root / "cmd/drydock/web/drydock.svg").getroot()
ns = "{http://www.w3.org/2000/svg}"
tile = source.find(f"{ns}rect")
paths = source.findall(f"{ns}g/{ns}path")
assert source.get("viewBox") == "0 0 32 32"
assert [p.get("d") for p in paths] == [
    "M5 10c6 0 8 6 11 6s5-6 11-6", "M5 16h22", "M5 22c6 0 8-6 11-6s5 6 11 6",
], "Update the raster curve geometry when the vector changes"

out = root / "desktop" / "branding"
out.mkdir(parents=True, exist_ok=True)
scale, padding = 56, 2
size = (32 + 2 * padding) * scale
canvas = Image.new("RGBA", (size, size))
paint = ImageDraw.Draw(canvas)

def xy(point):
    return tuple(round((v + padding) * scale) for v in point)

def cubic(start, b, c, end):
    return [
        tuple((1-t)**3*start[k] + 3*(1-t)**2*t*b[k] + 3*(1-t)*t*t*c[k] + t**3*end[k] for k in (0, 1))
        for t in (n / 80 for n in range(81))
    ]

def stroke(points, color):
    paint.line([xy(point) for point in points], fill=color, width=3 * scale, joint="curve")
    for point in (points[0], points[-1]):
        x, y = xy(point)
        r = 1.5 * scale
        paint.ellipse((x-r, y-r, x+r, y+r), fill=color)

paint.rounded_rectangle((*xy((0, 0)), *xy((32, 32))), radius=float(tile.get("rx")) * scale, fill=tile.get("fill"))
stroke(cubic((5,10),(11,10),(13,16),(16,16)) + cubic((16,16),(19,16),(21,10),(27,10))[1:], paths[0].get("stroke"))
stroke([(5,16),(27,16)], paths[1].get("stroke"))
stroke(cubic((5,22),(11,22),(13,16),(16,16)) + cubic((16,16),(19,16),(21,22),(27,22))[1:], paths[2].get("stroke"))

icon = canvas.resize((1024, 1024), Image.Resampling.LANCZOS)
icon.save(out / "icon.png")
icon.save(out / "icon.icns")
icon.save(out / "icon.ico", sizes=[(n, n) for n in (16, 24, 32, 48, 64, 128, 256)])
