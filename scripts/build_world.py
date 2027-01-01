#!/usr/bin/env python3
"""Makes the country shapes of the trips world map, for the website and the iPhone app.

Source: Natural Earth 1:50m "admin 0 countries" (public domain), as GeoJSON:
https://github.com/nvkelso/natural-earth-vector/blob/master/geojson/ne_50m_admin_0_countries.geojson

Usage: python3 -I scripts/build_world.py countries.geojson

Output, one line per country: {"code": ISO 3166-1 alpha-2, "lat", "lon" (label point),
"polygons": [[ring, hole...], ...]}, points are [lon, lat]. Tiny islands are left out
when the country has bigger land; a country too small to draw keeps its label point.
"""
import json
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
OUTPUTS = [ROOT / "api/web/src/features/trips/world.json", ROOT / "ios/FamilyApp/Resources/world.json"]
TOLERANCE = 0.09
MIN_SPAN = 0.35


def simplify(points):
    """Douglas-Peucker, without recursion."""
    keep = {0, len(points) - 1}
    stack = [(0, len(points) - 1)]
    while stack:
        first, last = stack.pop()
        (x1, y1), (x2, y2) = points[first], points[last]
        dx, dy = x2 - x1, y2 - y1
        length = (dx * dx + dy * dy) ** 0.5
        best, index = 0.0, None
        for i in range(first + 1, last):
            x, y = points[i]
            if length:
                distance = abs(dy * (x - x1) - dx * (y - y1)) / length
            else:
                distance = ((x - x1) ** 2 + (y - y1) ** 2) ** 0.5
            if distance > best:
                best, index = distance, i
        if index is not None and best > TOLERANCE:
            keep.add(index)
            stack += [(first, index), (index, last)]
    return [points[i] for i in sorted(keep)]


def clean(ring):
    out = []
    for x, y in simplify([(p[0], p[1]) for p in ring]):
        point = [round(x, 1), round(y, 1)]
        if not out or out[-1] != point:
            out.append(point)
    return out if len(out) >= 4 else None


def span(ring):
    xs, ys = [p[0] for p in ring], [p[1] for p in ring]
    return max(max(xs) - min(xs), max(ys) - min(ys))


countries = {}
for feature in json.load(open(sys.argv[1], encoding="utf-8"))["features"]:
    info = feature["properties"]
    code = info["ISO_A2_EH"]
    if len(code) != 2 or code == "AQ":
        continue
    geometry = feature["geometry"]
    parts = geometry["coordinates"] if geometry["type"] == "MultiPolygon" else [geometry["coordinates"]]
    biggest = max(span(part[0]) for part in parts)
    polygons = []
    for part in parts:
        if span(part[0]) < min(MIN_SPAN, biggest):
            continue
        outer = clean(part[0])
        if outer:
            polygons.append([outer] + [hole for hole in map(clean, part[1:]) if hole])
    entry = {"code": code, "lat": round(info["LABEL_Y"], 1), "lon": round(info["LABEL_X"], 1), "polygons": polygons}
    # A code can have several features (main land first wins for the label).
    if code in countries:
        countries[code]["polygons"] += polygons
    else:
        countries[code] = entry

lines = [json.dumps(countries[code], separators=(",", ":")) for code in sorted(countries)]
text = "[\n" + ",\n".join(lines) + "\n]\n"
for output in OUTPUTS:
    output.write_text(text, encoding="utf-8")
print(len(countries), "countries,", len(text) // 1024, "KB, without shape:", [c for c in sorted(countries) if not countries[c]["polygons"]])
