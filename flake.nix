{
  description = "happiest – sandboxed Claude Code sessions for Happier";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.05";
    flake-parts.url = "github:hercules-ci/flake-parts";
    devshell.url = "github:numtide/devshell";
    devshell.inputs.nixpkgs.follows = "nixpkgs";
    # The packages of the maintainer, for Happier (packages/happier). The same input as ~/nixos.
    mypackages.url = "git+ssh://gitea@git.example.org/owner/nixpackages.git";
    mypackages.inputs.nixpkgs.follows = "nixpkgs";
    mypackages.inputs.devshell.follows = "devshell";
    mypackages.inputs.flake-parts.follows = "flake-parts";
  };

  outputs =
    inputs@{ flake-parts, ... }:
    flake-parts.lib.mkFlake { inherit inputs; } {
      # Linux only: gVisor and the NixOS VM tests need Linux (ADR-0004).
      systems = [ "x86_64-linux" ];
      imports = [
        inputs.devshell.flakeModule
        ./nix/nixpkgs.nix
        ./nix/package.nix
        ./nix/happier-server.nix
        ./nix/adapter.nix
        ./nix/images.nix
        ./nix/k8s.nix
        ./nix/devshells.nix
        ./nix/checks.nix
      ];
    };
}
