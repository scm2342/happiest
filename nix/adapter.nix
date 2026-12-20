# claude-agent-acp for the session image (plan 02; K0-3), pinned by nix/adapter/package-lock.json.
#
# As agentbot nix/package.nix: the Agent SDK normally takes a native `claude` from a per-platform optional npm
# dependency. That binary is dynamically linked and does not run in our image unpatched. Thus npm installs without
# optional dependencies, nixpkgs' claude-code is built at exactly the version the SDK expects (its manifest.json,
# copied to nix/adapter/claude-runtime-manifest.json), and CLAUDE_CODE_EXECUTABLE points the adapter at it. The
# check phase fails when the SDK changes without a new copy of its manifest.
{ lib, ... }:
{
  perSystem =
    { pkgs, ... }:
    let
      nodejs = pkgs.nodejs_22;
      platformKey = "${pkgs.stdenv.hostPlatform.node.platform}-${pkgs.stdenv.hostPlatform.node.arch}";
      runtimeManifest = lib.importJSON ./adapter/claude-runtime-manifest.json;
      # nixpkgs installs claude-code from a zstd download (`claude.zst`) since 26.11. The manifest of the SDK names
      # the plain binary. Thus the source is compressed here, and the install phase of nixpkgs stays as it is.
      claudeRuntime =
        (pkgs.claude-code.override { manifest = runtimeManifest; }).overrideAttrs
          (
            old:
            lib.optionalAttrs (!lib.hasSuffix ".zst" runtimeManifest.platforms.${platformKey}.binary) {
              src = pkgs.runCommand "claude-${runtimeManifest.version}.zst" {
                nativeBuildInputs = [ pkgs.zstd ];
              } "zstd -q -1 -T0 ${old.src} -o $out";
            }
          );
    in
    {
      packages.claude-runtime = claudeRuntime;
      packages.claude-agent-acp = pkgs.buildNpmPackage {
        pname = "claude-agent-acp";
        version = (lib.importJSON ./adapter/package.json).version;
        src = ./adapter;
        inherit nodejs;
        npmDepsHash = "sha256-O8OhBJyixLKdYpaYrJlHxP/D873v7uqJRObSDqpW+B4=";
        npmFlags = [ "--omit=optional" ];
        dontNpmBuild = true;
        nativeBuildInputs = [ pkgs.makeBinaryWrapper ];
        doCheck = true;
        checkPhase = ''
          runHook preCheck
          if ! cmp -s claude-runtime-manifest.json node_modules/@anthropic-ai/claude-agent-sdk/manifest.json; then
            echo "nix/adapter/claude-runtime-manifest.json does not match the Agent SDK of the lock file; copy it from node_modules/@anthropic-ai/claude-agent-sdk/manifest.json" >&2
            exit 1
          fi
          runHook postCheck
        '';
        installPhase = ''
          runHook preInstall
          npm prune --omit=dev --omit=optional --no-audit --no-fund
          mkdir -p $out/lib/claude-agent-acp $out/bin
          cp -r node_modules package.json $out/lib/claude-agent-acp/
          makeWrapper ${nodejs}/bin/node $out/bin/claude-agent-acp \
            --add-flags $out/lib/claude-agent-acp/node_modules/@agentclientprotocol/claude-agent-acp/dist/index.js \
            --set CLAUDE_CODE_EXECUTABLE ${claudeRuntime}/bin/claude
          runHook postInstall
        '';
        passthru = { inherit claudeRuntime; };
        meta.mainProgram = "claude-agent-acp";
      };
    };
}
