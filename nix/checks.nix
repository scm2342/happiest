{ ... }:
{
  perSystem =
    { pkgs, ... }:
    let
      src = ../.;
    in
    {
      # The test levels are in plans/03-testing.md. VM tests need Linux and KVM; the Nix daemon runs them (ADR-0004).
      checks = {
        shellcheck = pkgs.runCommand "shellcheck" { nativeBuildInputs = [ pkgs.shellcheck ]; } ''
          cd ${src}
          shellcheck -S warning test/*.sh nix/git-hooks/pre-push
          touch $out
        '';

        node-syntax = pkgs.runCommand "node-syntax" { nativeBuildInputs = [ pkgs.nodejs_22 ]; } ''
          for f in ${src}/test/*.mjs; do node --check "$f"; done
          touch $out
        '';
      };
    };
}
