{ ... }:
{
  perSystem =
    {
      pkgs,
      config,
      inputs',
      ...
    }:
    let
      happiest = config.packages.happiest;
      # /etc/passwd and /etc/group with the user 1000, which the pods run as (as agentbot nix/image.nix).
      nss = pkgs.runCommand "nss-happiest" { } ''
        mkdir -p $out/etc
        printf 'root:x:0:0:root:/var/empty:/bin/sh\nhappier:x:1000:1000:happier:/home/happier:/bin/sh\n' > $out/etc/passwd
        printf 'root:x:0:\nhappier:x:1000:\n' > $out/etc/group
        cp ${pkgs.dockerTools.fakeNss}/etc/nsswitch.conf $out/etc/
      '';
      happier = inputs'.mypackages.packages.happier;
      # The first process of the container `daemon`. Without a login on the PVC, `happier daemon start-sync` stops,
      # and a crash loop would leave no time for `kubectl exec … happier auth …`. Thus: wait for the login, then start.
      daemonEntry = pkgs.writeShellApplication {
        name = "happiest-daemon-entry";
        runtimeInputs = [
          happier
          pkgs.coreutils
          pkgs.gnugrep
        ];
        text = ''
          while ! happier auth status --json 2>/dev/null | grep -q '"ok": *true'; do
            echo "happiest: Happier is not logged in. In the pod (container daemon):"
            echo "  happier auth request --json   # keep the output private: it has claim and pairing secrets"
            echo "  open links.mobileUrl (phone app) or links.webUrl (web app) and approve the terminal"
            echo "  (or: happier auth approve --public-key KEY on a machine that is logged in)"
            echo "  happier auth wait --public-key KEY --json   # KEY = publicKey of the request"
            sleep 30
          done
          # The daemon writes its PID into daemon.state.json on the PVC. A new container has a new PID namespace, and
          # the new daemon often gets the same PID (32 on dc1, 2026-12-01). Happier then sees "PID 32 is alive",
          # cannot verify it, and stops with DaemonStopIncompleteError (process_identity_unverified). A daemon of an
          # earlier container is always gone: remove its state and lock before the start.
          rm -f "$HOME"/.happier/servers/*/daemon.state.json "$HOME"/.happier/servers/*/daemon.state.json.lock \
            "$HOME"/.happier/daemon.state.json "$HOME"/.happier/daemon.state.json.lock
          exec happier daemon start-sync "$@"
        '';
      };
    in
    {
      # The daemon pod (plan 02, "Happier daemon"; K0-1): Happier from nixpackages (input mypackages) and the
      # binaries of happiest. Container `daemon` runs Happier, container `proxy` runs happiest-proxy (same image).
      # HOME is a PVC; Happier keeps its credential and machine identity there (login: plan 02).
      packages.image-daemon = pkgs.dockerTools.buildLayeredImage {
        name = "happiest-daemon";
        contents = [
          happiest
          happier
          daemonEntry
          nss
          pkgs.cacert
          pkgs.bashInteractive
          pkgs.coreutils
          pkgs.git
          pkgs.gnugrep
          pkgs.procps
        ];
        extraCommands = "mkdir -p tmp run/happiest workspaces claude-sessions home/happier";
        config = {
          Entrypoint = [ "/bin/happiest-daemon-entry" ];
          User = "1000:1000";
          WorkingDir = "/home/happier";
          Env = [
            "HOME=/home/happier"
            "PATH=/bin"
            "SSL_CERT_FILE=${pkgs.cacert}/etc/ssl/certs/ca-bundle.crt"
          ];
        };
      };
      # The session pod (plan 02, "Session pod"; K0-3): acp-bridge starts claude-agent-acp, which drives the Claude
      # Code of nix/adapter.nix. The tools that Claude Code uses: a shell, git, ripgrep and the usual commands.
      # No credential: the launcher gives the session token and the address of happiest-proxy.
      packages.image-session = pkgs.dockerTools.buildLayeredImage {
        name = "happiest-session";
        contents = [
          happiest
          config.packages.claude-agent-acp
          nss
          pkgs.cacert
          pkgs.bashInteractive
          pkgs.coreutils
          pkgs.findutils
          pkgs.diffutils
          pkgs.gnugrep
          pkgs.gnused
          pkgs.gawk
          pkgs.gnutar
          pkgs.gzip
          pkgs.which
          pkgs.procps
          pkgs.git
          pkgs.ripgrep
          pkgs.curl
          pkgs.jq
        ];
        extraCommands = "mkdir -p tmp claude workspaces";
        config = {
          Entrypoint = [
            "/bin/acp-bridge"
            "--"
            "/bin/claude-agent-acp"
          ];
          User = "1000:1000";
          Env = [
            "HOME=/tmp"
            "PATH=/bin"
            "SSL_CERT_FILE=${pkgs.cacert}/etc/ssl/certs/ca-bundle.crt"
            "DISABLE_AUTOUPDATER=1"
          ];
        };
      };
      # Images for the VM test k3s (plan 03): no Claude, no network. The real images come with K0-1 and K0-3.
      packages.image-test-session = pkgs.dockerTools.buildLayeredImage {
        name = "happiest-test-session";
        tag = "test";
        contents = [
          happiest
          nss
          pkgs.cacert
        ];
        extraCommands = "mkdir -p tmp claude workspaces";
        config = {
          Entrypoint = [
            "/bin/acp-bridge"
            "--"
            "/bin/stub-agent"
          ];
          User = "1000:1000";
          Env = [ "HOME=/tmp" ];
        };
      };
      packages.image-test-daemon = pkgs.dockerTools.buildLayeredImage {
        name = "happiest-test-daemon";
        tag = "test";
        contents = [
          happiest
          nss
          pkgs.busybox
        ];
        extraCommands = "mkdir -p tmp run/happiest workspaces claude-sessions";
        config = {
          Entrypoint = [ "/bin/happiest-proxy" ];
          User = "1000:1000";
          Env = [ "HOME=/tmp" ];
        };
      };
    };
}
