{ lib, ... }:
{
  perSystem =
    { pkgs, config, ... }:
    let
      src = ../.;
    in
    {
      # The test levels are in plans/03-testing.md. VM tests need Linux and KVM; the Nix daemon runs them (ADR-0004).
      checks = {
        # The wrapper as a package: writeShellApplication runs shellcheck on it.
        wrapper-package = config.packages.happier-claude-sandbox;

        shellcheck = pkgs.runCommand "shellcheck" { nativeBuildInputs = [ pkgs.shellcheck ]; } ''
          cd ${src}
          shellcheck -S warning bin/happier-claude-sandbox test/*.sh nix/git-hooks/pre-push
          touch $out
        '';

        node-syntax = pkgs.runCommand "node-syntax" { nativeBuildInputs = [ pkgs.nodejs_22 ]; } ''
          for f in ${src}/test/*.mjs; do node --check "$f"; done
          touch $out
        '';

        # The wrapper with a fake podman: arguments, mounts, secrets, signals, cleanup, reap.
        wrapper-unit =
          pkgs.runCommand "wrapper-unit"
            {
              nativeBuildInputs = with pkgs; [
                bash
                coreutils
                git
                gnugrep
              ];
            }
            ''
              export TMPDIR=$(mktemp -d)
              bash ${src}/test/wrapper-test.sh ${lib.getExe config.packages.happier-claude-sandbox}
              touch $out
            '';

        # Rootless podman with runc and runsc, the wrapper package, a stub agent (S0-2).
        sandbox = import ./tests/sandbox.nix {
          inherit pkgs;
          wrapper = config.packages.happier-claude-sandbox;
        };
      };
    };
}
