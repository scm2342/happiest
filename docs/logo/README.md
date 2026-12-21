# The logo

<img src="happiest-logo.svg" alt="happiest" width="360">

- The logo of [Happier](https://happier.dev) is a floppy disk with a smile. happiest is the next medium, and it is
  more happy: a compact disc with closed eyes and a wide smile.
- The hub of the disc is the nose.
- The rainbows are the reflection of a disc.

| File | Use |
|------|-----|
| `happiest-logo.svg`, `happiest-logo.png` | the logo on a light background (transparent) |
| `happiest-logo-dark.svg`, `happiest-logo-dark.png` | the logo on a dark background |
| `happiest-icon.svg`, `happiest-icon-<size>.png` | the icon alone (16 to 512 px), for example a favicon or an avatar |

Colours: ink `#2b2440`, silver `#eef0f7`, paper `#f2f2f5` (the word mark on a dark background), the rainbow
`#ff5d73`, `#ff9f43`, `#ffd93d`, `#6bd968`, `#4dc9f6`, `#8f7cf7`. The font of the word mark is TeX Gyre Adventor Bold;
the SVG files have the text as paths, so they do not need the font.

## Change the logo

1. Edit `build.py`. Do not edit the SVG or PNG files by hand: the next build overwrites them.
2. Run `build.sh`. It needs only Nix: it builds `legacyPackages.x86_64-linux.logo` (fontTools, the font,
   rsvg-convert) and copies the files here.
3. Commit `build.py` and the files together.
