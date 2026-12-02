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
      # The first process of the container `daemon`. Without a login on the PVC, `happier daemon start-sync` stops.
      # Thus: wait for the login, then start. While it waits, the script makes a Happier login request and publishes
      # only its links in /run/happiest/pairing.json; happiest-proxy gives them to the portal (ADR-0014, plan 02
      # "Portal"). The full answer (with the claim secret) stays in /tmp of this container. The admin path
      # (`happiest setup`, kubectl exec) also works: the script sees the login within 10 s.
      daemonEntry = pkgs.writeShellApplication {
        name = "happiest-daemon-entry";
        runtimeInputs = [
          happier
          pkgs.coreutils
          pkgs.gnugrep
          pkgs.gnused
          pkgs.jq
        ];
        text = ''
          pairing=''${HAPPIEST_PAIRING_FILE:-/run/happiest/pairing.json}
          logged_in() { happier auth status --json 2>/dev/null | grep -q '"ok": *true'; }
          publish() { printf '%s\n' "$1" > "$pairing.tmp" && mv "$pairing.tmp" "$pairing"; }
          mkdir -p "$(dirname "$pairing")"
          while ! logged_in; do
            req=$(mktemp)
            if happier auth request --json 2>/dev/null | sed -n '/{/,$p' > "$req" && key=$(jq -r '.publicKey // empty' "$req") \
              && [ -n "$key" ]; then
              exp=$(date -u -d '+14 minutes' +%Y-%m-%dT%H:%M:%SZ)
              publish "$(jq -c --arg exp "$exp" \
                '{state: "waiting", webUrl: (.links.webUrl // ""), mobileUrl: (.links.mobileUrl // ""), expiresAt: $exp}' "$req")"
              rm -f "$req"
              echo "happiest: Happier is not logged in. Open the portal of happiest, or as admin: happiest setup --user $HAPPIEST_USER"
              timeout 840 happier auth wait --public-key "$key" --json >/dev/null 2>&1 &
              w=$!
              while kill -0 "$w" 2>/dev/null; do
                if logged_in; then break; fi
                sleep 10
              done
              kill "$w" 2>/dev/null || true
              wait "$w" 2>/dev/null || true
            else
              rm -f "$req"
              echo "happiest: happier auth request failed; again in 30 s"
              sleep 30
            fi
          done
          publish '{"state":"loggedIn"}'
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
      # The start script alone, for the VM test happier-secrets (the pairing with a real Happier server).
      packages.happiest-daemon-entry = daemonEntry;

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
