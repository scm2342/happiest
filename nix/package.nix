{ lib, ... }:
{
  perSystem =
    { pkgs, config, ... }:
    let
      # Only the files of the Go module, so that a change in the plans does not rebuild the binaries.
      src = lib.fileset.toSource {
        root = ../.;
        fileset = lib.fileset.unions [
          ../go.mod
          ../.golangci.yml
          ../cmd
          ../internal
        ];
      };
    in
    {
      # All binaries of happiest (ADR-0010): static, without cgo. No dependencies, thus no vendorHash.
      packages.happiest = pkgs.buildGoModule {
        pname = "happiest";
        version = "0.0.0";
        inherit src;
        vendorHash = null;
        env.CGO_ENABLED = 0;
        ldflags = [
          "-s"
          "-w"
        ];
        # The bridge tests start `cat` and `sh`; the funnel tests run git (the state repository, plan 06).
        nativeCheckInputs = [
          pkgs.bash
          pkgs.git
        ];
        # `nix run .#happiest` is the CLI of the user (setup, status, login).
        meta.mainProgram = "happiest";
      };
      packages.default = config.packages.happiest;
    };
}
