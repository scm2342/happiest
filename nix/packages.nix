{ ... }:
{
  perSystem =
    { pkgs, ... }:
    {
      # The wrapper that Happier starts as a custom ACP backend (plan 02). Podman comes from the system: rootless
      # podman needs the setuid helpers and the configuration of NixOS (virtualisation.podman).
      packages.happier-claude-sandbox = pkgs.writeShellApplication {
        name = "happier-claude-sandbox";
        runtimeInputs = with pkgs; [
          coreutils
          git
        ];
        # The script has its own `set -euo pipefail`; writeShellApplication adds shellcheck.
        text = builtins.readFile ../bin/happier-claude-sandbox;
      };
    };
}
