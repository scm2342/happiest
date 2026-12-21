#!/usr/bin/env bash
# Build the logo files of docs/logo from build.py: the Nix build nix/logo.nix (fontTools, the font and rsvg-convert in
# the Nix sandbox), then a copy into docs/logo. Nix sees only the files that git tracks.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
root="$(git -C "$here" rev-parse --show-toplevel)"
built="$(nix build --no-link --print-out-paths "$root#legacyPackages.x86_64-linux.logo")"
install -m 0644 "$built"/*.svg "$built"/*.png "$here/"
echo "wrote the logo files to $here"
