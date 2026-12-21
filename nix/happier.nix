# The package of Happier (plan 04, step P3). The daemon image and the VM tests use it.
{ ... }:
{
  perSystem =
    { pkgs, ... }:
    {
      packages.happier = pkgs.callPackage ./happier/package.nix { };
      # The logo (docs/logo/build.sh).
      legacyPackages.logo = pkgs.callPackage ./logo.nix { };
    };
}
