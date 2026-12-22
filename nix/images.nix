{ lib, ... }:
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
      happier = config.packages.happier;
      # The backend entry `happiest` in the account settings of Happier (question 81): made by the daemon after its
      # login, with the saved secrets HAPPIEST_* bound. A script of Node, because it uses the functions of the
      # Happier CLI (the encryption of the account settings); pinned to the Happier version of the flake.
      ensureBackend = pkgs.writeShellApplication {
        name = "happiest-ensure-backend";
        runtimeInputs = [ pkgs.nodejs_22 ];
        text = ''
          DIST=${happier}/lib/node_modules/@happier-dev/cli/dist exec node ${./happier/ensure-backend.mjs}
        '';
      };
      # The first process of the container `daemon`. Without a login on the PVC, `happier daemon start-sync` stops.
      # Thus: wait for the login, then start. While it waits, the script makes a Happier login request and publishes
      # only its links in /run/happiest/pairing.json; happiest-proxy gives them to the portal (ADR-0014, plan 02
      # "Portal"). The full answer (with the claim secret) stays in /tmp of this container. The admin path
      # (`happiest setup`, kubectl exec) also works: the script sees the login within 10 s.
      daemonEntry = pkgs.writeShellApplication {
        name = "happiest-daemon-entry";
        runtimeInputs = [
          happier
          ensureBackend
          pkgs.coreutils
          pkgs.git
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
              ns=''${HAPPIEST_NAMESPACE:-}
              prefix=''${ns%-"$HAPPIEST_USER"}
              flag=""
              [ -n "$prefix" ] && [ "$prefix" != happiest ] && flag=" --namespace-prefix $prefix"
              echo "happiest: Happier is not logged in. Open the portal of happiest, or as admin: happiest setup$flag --user $HAPPIEST_USER"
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
          # Happier reads the git state of a workspace for the app. The owner of the directory of a workspace can be
          # root (the mount point of the volume); git refuses it then without this setting.
          git config --global --get-all safe.directory 2>/dev/null | grep -qxF '*' || git config --global --add safe.directory '*'
          # The backend entry `happiest` (question 81): now, and every 5 minutes, for saved secrets that the user adds
          # later. A failure only logs one line: the user can make the entry manually. Without a change nothing is
          # written. Only with HAPPIEST_ENSURE_BACKEND=1: the manifest sets it in an instance with the work funnel.
          if [ "''${HAPPIEST_ENSURE_BACKEND:-0}" = 1 ]; then
            happiest-ensure-backend || true
            ( while sleep "''${HAPPIEST_ENSURE_BACKEND_EVERY:-300}"; do
                happiest-ensure-backend | grep -v 'nothing to do$' || true
              done ) &
          fi
          # The daemon writes its PID into daemon.state.json on the PVC. A new container has a new PID namespace, and
          # the new daemon often gets the same PID (32 on dc1, 2026-12-01). Happier then sees "PID 32 is alive",
          # cannot verify it, and stops with DaemonStopIncompleteError (process_identity_unverified). A daemon of an
          # earlier container is always gone: remove its state and lock before the start.
          rm -f "$HOME"/.happier/servers/*/daemon.state.json "$HOME"/.happier/servers/*/daemon.state.json.lock \
            "$HOME"/.happier/daemon.state.json "$HOME"/.happier/daemon.state.json.lock
          exec happier daemon start-sync "$@"
        '';
      };
      # Environments (plan 02, "Environments"): the session pod and the Nix builder of a user use the same image. The
      # builder owns the /nix store of the user (PVC); the session pod mounts it read-only and reaches the builder
      # through `happiest-nix connect`. Claude Code runs the file of CLAUDE_ENV_FILE before each Bash command; it
      # loads the result of `happiest-env-load` (the .envrc of the workspace, through direnv).
      envDir = "/tmp/happiest-env";
      # Nix with a fix for gVisor: there a read of the pseudoterminal master of a build gives EIO before the build
      # process opens the slave (Linux waits), and every build fails with "unexpected EOF reading a line" (VM test
      # k3s, strace, 2026-12-03). The patch keeps a slave open in the parent during the start of the build.
      nixGvisor = pkgs.nix.appendPatches [ ./nix-gvisor-pty.patch ];
      nixDirenv = pkgs.nix-direnv.override { nix = nixGvisor; };
      nixConf = pkgs.writeTextDir "etc/nix/nix.conf" ''
        # daemon-trust-override: for `nix-daemon --force-untrusted` of the builder.
        experimental-features = nix-command flakes daemon-trust-override
        # One user (1000) and gVisor: no build users, no sandbox of Nix (the sandbox is gVisor).
        build-users-group =
        sandbox = false
        # Off since the search for the gVisor failure (the cause was the pseudoterminal, refer to nixGvisor). The
        # filter only blocks setuid bits and extended attributes in builds; with one user inside gVisor, they give
        # nothing. Not tested with the filter on.
        filter-syscalls = false
        # A repository cannot add caches or keys (the builder treats the sessions as untrusted users too).
        accept-flake-config = false
        keep-outputs = true
        keep-derivations = true
        # Garbage collection only when the disk is almost full.
        min-free = ${toString (5 * 1024 * 1024 * 1024)}
        max-free = ${toString (20 * 1024 * 1024 * 1024)}
      '';
      # happiest-env-load and the configuration of direnv (nix/session-env.nix; the check env-load uses it too).
      inherit (import ./session-env.nix { inherit pkgs nixDirenv envDir; }) direnvConf envLoad;
      # The first process of a session pod: the forwarder to the builder (when the store is mounted), the environment
      # in the background, then acp-bridge with the agent command (the arguments). The ACP start does not wait for
      # the environment: Happier waits only 60 s for `initialize`.
      sessionEntry = pkgs.writeShellApplication {
        name = "happiest-session-entry";
        text = ''
          # The home directory must belong to the user of the pod (HomeDir in internal/runtime/k8spod).
          mkdir -p "$HOME"
          # git and Nix (libgit2) refuse a repository in a directory of another owner ("dubious ownership"). The
          # directory of a workspace is the mount point of its volume, and on some storage its owner is root. In
          # the sandbox the agent can run all code, thus the check protects nothing here (as the whitelist of
          # direnv). The setting must be in a file: git ignores safe.directory from the environment.
          git config --global --get-all safe.directory 2>/dev/null | grep -qxF '*' || git config --global --add safe.directory '*'
          if [ -n "''${HAPPIEST_NIX_ADDR:-}" ] && [ -d /nix/var/happiest/seeded ]; then
            happiest-nix connect --socket /tmp/nix/daemon.sock --to "$HAPPIEST_NIX_ADDR" 2>/tmp/happiest-nix.log &
            export NIX_REMOTE=unix:///tmp/nix/daemon.sock
          fi
          happiest-env-load </dev/null >/dev/null 2>&1 &
          exec acp-bridge -- "$@"
        '';
      };
      # The hooks of the work funnel in the managed settings of Claude Code (step F4; nix/claude-managed.nix).
      claudeManaged = import ./claude-managed.nix { inherit pkgs; };
      # The build gate (plan 02, "Build gate"): Nix in the builder starts `ssh` for the entry of the gate; this `ssh` is
      # happiest-nix (no key in the builder). Not in /bin: only the builder has the directory in its PATH (the manifest).
      gateSsh = pkgs.runCommand "happiest-gate-ssh" { } ''
        mkdir -p $out/lib/happiest-gate/bin
        ln -s ${happiest}/bin/happiest-nix $out/lib/happiest-gate/bin/ssh
      '';
      sessionTools = [
        happiest
        gateSsh
        claudeManaged
        nss
        nixConf
        direnvConf
        envLoad
        sessionEntry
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
        pkgs.xz
        pkgs.which
        pkgs.procps
        pkgs.git
        pkgs.ripgrep
        pkgs.curl
        pkgs.jq
        # Agents write small edit scripts with perl and python3 before they look for a devshell (the runs with a
        # real model, 2026-12-22: each such call failed with "command not found").
        pkgs.perl
        pkgs.python3
        pkgs.strace
        nixGvisor
        pkgs.direnv
        nixDirenv
      ];
      sessionEnv = [
        "HOME=/tmp/home"
        "PATH=/bin"
        "SSL_CERT_FILE=${pkgs.cacert}/etc/ssl/certs/ca-bundle.crt"
        "NIX_SSL_CERT_FILE=${pkgs.cacert}/etc/ssl/certs/ca-bundle.crt"
        "DISABLE_AUTOUPDATER=1"
        "HAPPIEST=1"
        "DIRENV_CONFIG=/etc/happiest/direnv"
        "CLAUDE_ENV_FILE=/etc/happiest/claude-env.sh"
      ];
      # The init container of the builder: it copies the closure of the session image into the store of the user
      # (the PVC at /pvc; the store is /pvc/nix), registers it, keeps it from the garbage collection, and writes the
      # marker. The launcher mounts the store into a session pod only when the marker of its image is there.
      mkSessionImage =
        {
          name,
          tag ? null,
          contents,
          agent,
        }:
        let
          closure = pkgs.closureInfo { rootPaths = contents; };
          seedId = builtins.baseNameOf closure;
          seed = pkgs.writeShellApplication {
            name = "happiest-nix-seed";
            text = ''
              # Nix needs a home directory that this user owns (HomeDir in internal/runtime/k8spod).
              mkdir -p "$HOME"
              root=''${1:-/pvc}
              store=$root/nix/store
              mkdir -p "$store" "$root/nix/var/nix/gcroots" "$root/nix/var/happiest/seeded"
              tmp=$store/.happiest-seed
              n=0
              while read -r p; do
                t=$root$p
                if [ -e "$t" ]; then continue; fi
                if [ -e "$tmp" ]; then chmod -R u+w "$tmp"; rm -rf "$tmp"; fi
                cp -dR --preserve=mode,timestamps "$p" "$tmp"
                mv "$tmp" "$t"
                n=$((n + 1))
              done < ${closure}/store-paths
              nix-store --store "local?root=$root" --load-db < ${closure}/registration
              roots=$root/nix/var/nix/gcroots/happiest-image
              rm -rf "$roots"
              mkdir -p "$roots"
              while read -r p; do ln -s "$p" "$roots/$(basename "$p")"; done < ${closure}/store-paths
              rm -f "$root"/nix/var/happiest/seeded/*
              touch "$root/nix/var/happiest/seeded/${seedId}"
              echo "happiest-nix-seed: $n new paths, marker ${seedId}"
            '';
          };
        in
        pkgs.dockerTools.buildLayeredImage (
          {
            inherit name;
            contents = contents ++ [ seed ];
            extraCommands = "mkdir -p tmp claude workspaces";
            config = {
              Entrypoint = [
                "/bin/happiest-session-entry"
                agent
              ];
              User = "1000:1000";
              Env = sessionEnv;
            };
          }
          // lib.optionalAttrs (tag != null) { inherit tag; }
        )
        // {
          nixSeedId = seedId;
        };
    in
    {
      # The start script alone, for the VM test happier-secrets (the pairing with a real Happier server).
      packages.happiest-daemon-entry = daemonEntry;
      # The backend entry `happiest` (question 81), for the VM test happier-secrets.
      packages.happiest-ensure-backend = ensureBackend;

      # The daemon pod (plan 02, "Happier daemon"; K0-1): Happier (nix/happier/package.nix) and the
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
          pkgs.syncthing
          # The build gate in happiest-proxy connects to the build machines with OpenSSH.
          pkgs.openssh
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
      packages.image-session = mkSessionImage {
        name = "happiest-session";
        contents = sessionTools ++ [ config.packages.claude-agent-acp ];
        agent = "/bin/claude-agent-acp";
      };
      # Images for the VM test k3s (plan 03): no Claude, no network. The real images come with K0-1 and K0-3.
      # The test session image has the tools of the environments too (nix, direnv): the VM test k3s checks them.
      packages.image-test-session = mkSessionImage {
        name = "happiest-test-session";
        tag = "test";
        contents = sessionTools;
        agent = "/bin/stub-agent";
      };
      packages.image-test-daemon = pkgs.dockerTools.buildLayeredImage {
        name = "happiest-test-daemon";
        tag = "test";
        contents = [
          happiest
          nss
          pkgs.busybox
          # The container sync (happiest-sync run).
          pkgs.syncthing
          # The container funnel: the state repositories (plan 06).
          pkgs.git
          # The build gate (happiest-proxy): OpenSSH to the build machines.
          pkgs.openssh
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
