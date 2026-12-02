# The self-hosted Happier server, only for VM tests (plan 04, the saved-secrets test). The release server-v0.2.25 is
# built from the same commit as the CLI 0.2.24 of `mypackages` (f4c256eb). The release is a Bun binary with Prisma
# engines; the "light" flavor uses SQLite and needs no Postgres, Redis or S3. Only the linux-x64 parts stay.
{ lib, ... }:
{
  perSystem =
    { pkgs, ... }:
    {
      packages.happier-server = pkgs.stdenv.mkDerivation rec {
        pname = "happier-server";
        version = "0.2.25";
        src = pkgs.fetchurl {
          url = "https://github.com/happier-dev/happier/releases/download/server-v${version}/happier-server-v${version}-linux-x64.tar.gz";
          hash = "sha256-VDfZMOwbB3DUktbGT7QW+4sK1i1CagqZzSFuhtEm/Kg=";
        };
        nativeBuildInputs = [ pkgs.makeWrapper ];
        # A Bun binary carries its JS payload in the ELF file; patchelf (also only the interpreter) makes it crash, and
        # Bun also crashes on a patched native module (sharp) (VM test happier-secrets, 2026-12-02). Thus nothing is
        # patched: the host needs nix-ld with `passthru.nixLdLibraries` (programs.nix-ld).
        dontStrip = true;
        dontPatchELF = true;
        passthru.nixLdLibraries = [
          pkgs.openssl
          pkgs.stdenv.cc.cc.lib
          pkgs.glib
        ];
        installPhase = ''
          runHook preInstall
          rm -rf generated/mysql-client prisma/mysql ui-web
          find . \( -name '*darwin*' -o -name '*windows*' -o -name '*arm64*' -o -name '*linuxmusl*' \) -prune \
            -exec rm -rf {} +
          mkdir -p $out/lib/happier-server $out/bin
          cp -r . $out/lib/happier-server/
          for b in happier-server happier-server-migrate; do
            makeWrapper $out/lib/happier-server/$b $out/bin/$b \
              --set-default HAPPIER_SERVER_FLAVOR light \
              --set-default HAPPIER_DB_PROVIDER sqlite \
              --set-default HAPPIER_SQLITE_AUTO_MIGRATE 1 \
              --set-default HAPPIER_SQLITE_MIGRATIONS_DIR $out/lib/happier-server/prisma/sqlite/migrations \
              --set-default METRICS_ENABLED false \
              --set-default PRISMA_QUERY_ENGINE_LIBRARY \
                $out/lib/happier-server/generated/sqlite-client/libquery_engine-debian-openssl-3.0.x.so.node \
              --set-default PRISMA_SCHEMA_ENGINE_BINARY $out/lib/happier-server/runtime/schema-engine \
              --set-default HAPPIER_SERVER_UI_DIR ""
          done
          runHook postInstall
        '';
        meta = {
          description = "Happier relay server (light flavor), for VM tests";
          license = lib.licenses.mit;
          platforms = [ "x86_64-linux" ];
          mainProgram = "happier-server";
        };
      };
    };
}
