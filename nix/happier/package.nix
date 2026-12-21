# Happier (the CLI and the daemon), from the npm tarball of the project (plan 04, step P3; question 95).
# `passthru.updateScript` changes the version, the lock file and the hashes. Start it in the root of the
# repository; it needs the network. Then run `check`.
{
  lib,
  stdenv,
  buildNpmPackage,
  fetchurl,
  autoPatchelfHook,
  bash,
  nodejs_22,
  makeWrapper,
  difftastic,
  git,
  ripgrep,
  writeShellApplication,
  nix-update,
}:
buildNpmPackage rec {
  pname = "happier";
  version = "0.2.28";

  # The GitHub repo is a yarn workspace monorepo whose CLI is built by a
  # bespoke `hstack` toolchain; the published tarball already carries the
  # pkgroll output (dist/) plus upstream's own workspace packages.
  src = fetchurl {
    url = "https://registry.npmjs.org/@happier-dev/cli/-/cli-${version}.tgz";
    hash = "sha256-D9oJC1h/dMiiB6wf77GYXY8z2XnG5UvQIJjqymb2dOU=";
  };

  # Upstream ships no lockfile (the monorepo locks with yarn); the
  # updateScript regenerates the package-lock.json checked in next to this
  # file so buildNpmPackage has a deterministic input.
  postPatch = ''
    cp ${./package-lock.json} package-lock.json

    # node_modules in the tarball holds the @happier-dev/* workspace packages
    # (package.json `bundledDependencies`), which exist in no registry — and
    # `npm ci` deletes node_modules. Park them for preConfigure.
    mv node_modules bundled-node-modules

    # 95 MB of ripgrep and difftastic builds for five platforms; installPhase
    # points the runtime at the nixpkgs ones instead. Dropping
    # unpack-tools.cjs also turns the root postinstall — which `npm rebuild`
    # still runs — into a no-op: it exits 0 when the script is missing.
    rm -rf tools/archives scripts/unpack-tools.cjs
  '';

  npmDepsHash = "sha256-aj/y4a3l0290E1z3ijukcJ0eRNsNuQZ6AyjXDcU+4Sk=";

  # devDependencies are only upstream's build/test toolchain (pkgroll, vitest,
  # eslint, release-it); dist/ arrives prebuilt.
  npmInstallFlags = ["--omit=dev"];
  dontNpmBuild = true;

  # Every native dependency ships prebuilt binaries inside its own tarball,
  # but the install hooks that would select one only know how to *download* it
  # (prebuild-install for node-pty, script/install for onnxruntime-node) and
  # there is no network in the sandbox. Skip them and let autoPatchelfHook fix
  # up the bundled prebuilds instead.
  npmRebuildFlags = ["--ignore-scripts"];

  nodejs = nodejs_22;

  # npmConfigHook is registered as a postPatch hook, so this is the first
  # place that runs after `npm ci` has recreated node_modules.
  preConfigure = ''
    mkdir -p node_modules
    cp -r bundled-node-modules/. node_modules/
    rm -rf bundled-node-modules
  '';

  nativeBuildInputs = [autoPatchelfHook makeWrapper];
  # bash: patchShebangs resolves interpreters against the *host* inputs, so
  # without it the `#!/usr/bin/env bash` scripts under scripts/shims — which
  # the Codex backend prepends to PATH — keep depending on /usr/bin/env.
  buildInputs = [bash stdenv.cc.cc.lib];

  installPhase = let
    root = "$out/lib/node_modules/@happier-dev/cli";
  in ''
    runHook preInstall

    mkdir -p ${root}
    cp -r . ${root}

    # musl builds of the prebuilt native dependencies (node-pty, sharp,
    # claude-agent-sdk): never selected against the glibc nodejs, and
    # autoPatchelfHook has no libc.musl to point them at. Their glibc
    # siblings sit next to them and stay.
    find ${root}/node_modules -name '*musl*' -prune -exec rm -rf {} +

    # The difftastic RPC handler resolves <root>/tools/unpacked/difft with no
    # PATH fallback; ripgrep has one, but scripts/shims/rg and
    # scripts/ripgrep_launcher.cjs both check this path first and the
    # launcher's system fallback logs to stderr on every search.
    mkdir -p ${root}/tools/unpacked
    ln -s ${lib.getExe difftastic} ${root}/tools/unpacked/difft
    ln -s ${lib.getExe' ripgrep "rg"} ${root}/tools/unpacked/rg

    # The Codex backend prepends scripts/shims to PATH on every platform, but
    # the git shim only knows macOS locations and exits 127 elsewhere.
    substituteInPlace ${root}/scripts/shims/git \
      --replace-fail '"/Library/Developer/CommandLineTools/usr/bin/git"' \
        '"${lib.getExe git}"'

    # bin/ has one entry per surface; happier.mjs is the only user-facing one,
    # the MCP bridges are spawned by the daemon through absolute paths.
    mkdir -p $out/bin
    makeWrapper ${lib.getExe nodejs_22} $out/bin/happier \
      --prefix PATH : ${lib.makeBinPath [nodejs_22 git ripgrep difftastic]} \
      --add-flags "${root}/bin/happier.mjs"

    runHook postInstall
  '';

  # Two-step update: bump version + src hash, regenerate package-lock.json
  # from the new tarball, then refresh npmDepsHash against the new lockfile.
  # lib.getExe: nix-update executes this attribute directly, so it must be
  # the script file, not the writeShellApplication output directory.
  passthru.updateScript = lib.getExe (writeShellApplication {
    name = "update-happier";
    runtimeInputs = [nix-update nodejs_22];
    text = ''
      nix-update --flake --src-only happier
      if git diff --quiet -- nix/happier/package.nix; then
        echo "happier: already up to date"
        exit 0
      fi
      src=$(nix build --no-link --print-out-paths .#happier.src)
      tmp=$(mktemp -d)
      trap 'rm -rf "$tmp"' EXIT
      tar -xzf "$src" -C "$tmp" --strip-components=1
      # --ignore-scripts: resolution only touches registry metadata, never
      # runs the postinstall hooks of the tree being locked.
      (cd "$tmp" && rm -rf node_modules &&
        npm install --package-lock-only --ignore-scripts --no-audit --no-fund)
      cp "$tmp/package-lock.json" nix/happier/package-lock.json
      nix-update --flake --version=skip happier
    '';
  });

  meta = {
    description = "Remote control for local Claude Code, Codex and Gemini sessions";
    homepage = "https://github.com/happier-dev/happier";
    license = lib.licenses.mit;
    mainProgram = "happier";
    platforms = ["x86_64-linux" "aarch64-linux"];
  };
}
