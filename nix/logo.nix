# The logo (docs/logo): build.py writes the SVG files (the text as paths, from TeX Gyre Adventor Bold, so that the SVG
# does not depend on the fonts of the viewer); rsvg-convert makes the PNG files. docs/logo/build.sh builds it and
# copies the files. Not in `check`.
{
  runCommand,
  python3,
  librsvg,
  gyre-fonts,
}:
runCommand "happiest-logo"
  {
    nativeBuildInputs = [
      (python3.withPackages (p: [ p.fonttools ]))
      librsvg
    ];
  }
  ''
    mkdir -p $out
    python3 ${../docs/logo/build.py} ${gyre-fonts} $out
    for s in 16 32 48 64 128 256 512; do
      rsvg-convert -w $s -h $s -o $out/happiest-icon-$s.png $out/happiest-icon.svg
    done
    rsvg-convert -w 1200 -o $out/happiest-logo.png $out/happiest-logo.svg
    rsvg-convert -w 1200 -o $out/happiest-logo-dark.png $out/happiest-logo-dark.svg
  ''
