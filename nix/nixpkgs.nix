# pkgs for every perSystem module, as agentbot nix/nixpkgs.nix. The only unfree package allowed is the Claude
# Code runtime that the adapter drives (nix/adapter.nix).
{ inputs, ... }:
{
  perSystem =
    { system, ... }:
    {
      _module.args.pkgs = import inputs.nixpkgs {
        inherit system;
        config.allowUnfreePredicate = pkg: builtins.elem (inputs.nixpkgs.lib.getName pkg) [ "claude-code" ];
      };
    };
}
