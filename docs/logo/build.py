"""The logo of happiest (docs/logo/README.md): a compact disc with a happy face.

The logo of Happier is a floppy disk with a smile. happiest is the next medium, and it is more happy: a disc with
closed eyes and a wide smile. The hub of the disc is the nose; the rainbows are the reflection of a disc.

Usage: build.py <directory of the TeX Gyre fonts> <output directory>. nix/logo.nix runs it.
"""

import math
import os
import sys

from fontTools.pens.svgPathPen import SVGPathPen
from fontTools.ttLib import TTFont

INK = "#2b2440"  # the lines, and the word mark on a light background
SILVER = "#eef0f7"  # the disc
PAPER = "#f2f2f5"  # the word mark on a dark background
RAINBOW = ["#ff5d73", "#ff9f43", "#ffd93d", "#6bd968", "#4dc9f6", "#8f7cf7"]

C = 128  # the centre of the disc in the 256 x 256 box
SHEEN = (40, 108, 11)  # the reflections: inner radius, outer radius, degrees for each colour
EYES = "M62 100q16-22 32 0M162 100q16-22 32 0"
SMILE = "M70 168q58 56 116 0"


def wedge(r0, r1, a0, a1, fill):
    """A part of a ring around the centre, from the angle a0 to a1 (degrees; 0 is to the right, 90 is down)."""

    def p(r, a):
        return C + r * math.cos(math.radians(a)), C + r * math.sin(math.radians(a))

    (x0, y0), (x1, y1), (x2, y2), (x3, y3) = p(r1, a0), p(r1, a1), p(r0, a1), p(r0, a0)
    return (
        f'<path d="M{x0:.1f} {y0:.1f}A{r1} {r1} 0 0 1 {x1:.1f} {y1:.1f}'
        f'L{x2:.1f} {y2:.1f}A{r0} {r0} 0 0 0 {x3:.1f} {y3:.1f}Z" fill="{fill}" opacity="0.85"/>'
    )


def mark():
    """The disc in a 256 x 256 box. It is the same on a light and on a dark background."""
    r0, r1, step = SHEEN
    rays = ""
    for i, colour in enumerate(RAINBOW):
        rays += wedge(r0, r1, 200 + i * step, 200 + (i + 1) * step, colour)
        rays += wedge(r0, r1, 20 + i * step, 20 + (i + 1) * step, colour)
    line = f'fill="none" stroke="{INK}" stroke-width="9" stroke-linecap="round"'
    return (
        f'<circle cx="{C}" cy="{C}" r="112" fill="{SILVER}" stroke="{INK}" stroke-width="8"/>'
        f"{rays}"
        f'<circle cx="{C}" cy="{C}" r="30" fill="#fff" stroke="{INK}" stroke-width="6"/>'
        f'<circle cx="{C}" cy="{C}" r="11" fill="{INK}"/>'
        f'<path d="{EYES}" {line}/><path d="{SMILE}" {line}/>'
    )


def word(font_dir, text, size, tracking):
    """The text as one SVG path (the baseline at y = 0), and its width."""
    path = None
    for root, _, names in os.walk(font_dir):
        if "texgyreadventor-bold.otf" in names:
            path = os.path.join(root, "texgyreadventor-bold.otf")
    if path is None:
        sys.exit(f"no texgyreadventor-bold.otf below {font_dir}")
    font = TTFont(path)
    glyphs, cmap = font.getGlyphSet(), font.getBestCmap()
    scale = size / font["head"].unitsPerEm
    x, parts = 0.0, []
    for ch in text:
        name = cmap[ord(ch)]
        pen = SVGPathPen(glyphs)
        glyphs[name].draw(pen)
        place = f"translate({x:.2f} 0) scale({scale:.5f} {-scale:.5f})"
        parts.append(f'<path transform="{place}" d="{pen.getCommands()}"/>')
        x += glyphs[name].width * scale + tracking
    return "".join(parts), x - tracking


def main():
    font_dir, out = sys.argv[1], sys.argv[2]
    os.makedirs(out, exist_ok=True)
    head = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {w} 256" role="img" aria-label="happiest">'
    with open(os.path.join(out, "happiest-icon.svg"), "w") as f:
        f.write(head.format(w=256) + mark() + "</svg>\n")
    letters, width = word(font_dir, "happiest", 150, -4)
    for name, dark in (("happiest-logo.svg", False), ("happiest-logo-dark.svg", True)):
        colour = PAPER if dark else INK
        with open(os.path.join(out, name), "w") as f:
            f.write(
                head.format(w=math.ceil(300 + width + 12))
                + mark()
                + f'<g transform="translate(300 176)" fill="{colour}">{letters}</g></svg>\n'
            )


if __name__ == "__main__":
    main()
