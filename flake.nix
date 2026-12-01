{
  description = "happiest – sandboxed Claude Code sessions for Happier";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.05";
    flake-parts.url = "github:hercules-ci/flake-parts";
    devshell.url = "github:numtide/devshell";
    devshell.inputs.nixpkgs.follows = "nixpkgs";
  };

  outputs =
    inputs@{ flake-parts, ... }:
    flake-parts.lib.mkFlake { inherit inputs; } {
      # Linux only: gVisor and the NixOS VM tests need Linux (ADR-0004).
      systems = [ "x86_64-linux" ];
      imports = [
        inputs.devshell.flakeModule
        ./nix/packages.nix
        ./nix/devshells.nix
        ./nix/checks.nix
      ];
    };
}
