#!/usr/bin/env python3
"""Shape the Lazu wordmark and Docs space label once and freeze the outlines.

Reads Bricolage Grotesque 600 opsz=42 (OFL 1.1) for "Lazu" and Geist 500
(OFL 1.1) for "Docs" from brand/assets/fonts/, draws glyph by glyph, and writes
wordmark-outlines.json for generate-assets.mjs so exported SVG / PNG never
depend on a host font.

    python3 brand/assets/logo/extract-wordmark.py
"""
import json
from pathlib import Path

from fontTools.pens.boundsPen import BoundsPen
from fontTools.pens.svgPathPen import SVGPathPen
from fontTools.ttLib import TTFont
from fontTools.varLib.instancer import instantiateVariableFont

HERE = Path(__file__).resolve().parent
FONTS = HERE.parent / "fonts"
WORDMARK_FONT = FONTS / "BricolageGrotesque-Wordmark-600.ttf"
GEIST_FONT = FONTS / "geist-latin-wght-normal.woff2"
OUT = HERE / "wordmark-outlines.json"

# Optical pair kerning locked with K2 wordmark (Bricolage Grotesque 600 opsz=42).
MANUAL_KERN = {("L", "a"): -32, ("a", "z"): -18, ("z", "u"): -14}


def shape(font: TTFont, text: str, kern: dict[tuple[str, str], int]) -> dict:
    upm = font["head"].unitsPerEm
    glyph_set = font.getGlyphSet()
    cmap = font.getBestCmap()

    x = 0
    glyphs = []
    bounds = [None, None, None, None]
    for index, char in enumerate(text):
        name = cmap[ord(char)]
        pen = SVGPathPen(glyph_set)
        glyph_set[name].draw(pen)
        box = BoundsPen(glyph_set)
        glyph_set[name].draw(box)
        x_min, y_min, x_max, y_max = box.bounds
        bounds = [
            x + x_min if bounds[0] is None else min(bounds[0], x + x_min),
            y_min if bounds[1] is None else min(bounds[1], y_min),
            x + x_max if bounds[2] is None else max(bounds[2], x + x_max),
            y_max if bounds[3] is None else max(bounds[3], y_max),
        ]
        glyphs.append(
            {"char": char, "x": x, "advance": glyph_set[name].width, "d": pen.getCommands()}
        )
        x += glyph_set[name].width
        if index + 1 < len(text):
            x += kern.get((char, text[index + 1]), 0)

    return {
        "text": text,
        "unitsPerEm": upm,
        "capHeight": font["OS/2"].sCapHeight,
        "xHeight": font["OS/2"].sxHeight,
        "advance": x,
        "bounds": {
            "minX": bounds[0],
            "minY": bounds[1],
            "maxX": bounds[2],
            "maxY": bounds[3],
        },
        "glyphs": glyphs,
    }


wm_font = TTFont(WORDMARK_FONT)
wm = shape(wm_font, "Lazu", MANUAL_KERN)

geist_vf = TTFont(GEIST_FONT)
geist_500 = instantiateVariableFont(geist_vf, {"wght": 500}, inplace=False)
docs = shape(geist_500, "Docs", {("D", "o"): -10})

payload = {
    "font": "Bricolage Grotesque SemiBold opsz=42 (OFL 1.1)",
    **wm,
    "docs": {
        "font": "Geist Variable Medium wght=500 (OFL 1.1)",
        **docs,
    },
}

OUT.write_text(json.dumps(payload, indent=1) + "\n")
print(
    f"wrote {OUT.relative_to(HERE.parent.parent.parent)} · Lazu advance {wm['advance']}/{wm['unitsPerEm']}, Docs advance {docs['advance']}/{docs['unitsPerEm']}"
)
