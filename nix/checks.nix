{ self, lib, ... }:
{
  perSystem =
    {
      pkgs,
      config,
      inputs',
      ...
    }:
    let
      src = ../.;
      goSrc = config.packages.happiest.src;
    in
    {
      # The test levels are in plans/03-testing.md. VM tests need Linux and KVM; the Nix daemon runs them (ADR-0004).
      checks = {
        # go vet and go test run in the check phase of the package.
        go-test = config.packages.happiest;

        gofmt = pkgs.runCommand "gofmt" { nativeBuildInputs = [ pkgs.go ]; } ''
          out_files=$(gofmt -l ${goSrc})
          if [ -n "$out_files" ]; then echo "not formatted: $out_files"; exit 1; fi
          touch $out
        '';

        golangci-lint =
          pkgs.runCommand "golangci-lint"
            {
              nativeBuildInputs = [
                pkgs.go
                pkgs.golangci-lint
              ];
            }
            ''
              cp -r ${goSrc} src && chmod -R u+w src && cd src
              export HOME=$TMPDIR GOCACHE=$TMPDIR/go-build GOLANGCI_LINT_CACHE=$TMPDIR/lint CGO_ENABLED=0 GOFLAGS=-mod=mod
              golangci-lint run ./...
              touch $out
            '';

        shellcheck = pkgs.runCommand "shellcheck" { nativeBuildInputs = [ pkgs.shellcheck ]; } ''
          cd ${src}
          shellcheck -S warning test/*.sh nix/git-hooks/pre-push
          touch $out
        '';

        # Question 69: the table of the MCP tools in happiest-proxy has each built-in tool of the pinned Happier, and no
        # other tool. A new tool of Happier fails here until it has a class (internal/proxy/mcptools.go).
        mcp-tool-table =
          pkgs.runCommand "mcp-tool-table"
            {
              nativeBuildInputs = [ pkgs.nodejs_22 ];
            }
            ''
              export HOME=$TMPDIR
              DIST=${inputs'.mypackages.packages.happier}/lib/node_modules/@happier-dev/cli/dist \
                node ${./happier/list-tools.mjs} | sort > happier.txt
              ${config.packages.happiest}/bin/happiest-proxy --print-mcp-tools > table.txt
              echo "tools of Happier: $(wc -l < happier.txt), in the table: $(wc -l < table.txt)"
              if ! diff -u table.txt happier.txt; then
                echo "the table of happiest-proxy differs from the tools of Happier (- table, + Happier)"
                exit 1
              fi
              touch $out
            '';

        # A saved secret of Happier reaches a custom ACP backend (plan 04, ADR-0014).
        happier-secrets = import ./tests/happier-secrets.nix {
          inherit pkgs;
          happier = inputs'.mypackages.packages.happier;
          happierServer = config.packages.happier-server;
          happiest = config.packages.happiest;
          daemonEntry = config.packages.happiest-daemon-entry;
          ensureBackend = config.packages.happiest-ensure-backend;
        };

        # Spike F0-3 (plan 04, phase 3): what the dispatcher of the work funnel can do with the Happier CLI.
        happier-dispatch = import ./tests/happier-dispatch.nix {
          inherit pkgs;
          happier = inputs'.mypackages.packages.happier;
          happierServer = config.packages.happier-server;
          happiest = config.packages.happiest;
        };

        # Step F3 (plan 04, phase 3): the dispatcher of the work funnel with a real Happier server and daemon.
        funnel-dispatch = import ./tests/funnel-dispatch.nix {
          inherit pkgs;
          happier = inputs'.mypackages.packages.happier;
          happierServer = config.packages.happier-server;
          happiest = config.packages.happiest;
        };

        # ADR-0019: the template of happiest-provision with a user name is the same as the objects of this user in
        # mkK3sManifest (one definition of the parts of a user). Checked at the evaluation.
        provision-template =
          let
            m = self.lib.mkK3sManifest {
              inherit pkgs;
              instance = "happiest-next";
              users = [ ];
              funnel.enable = true;
              claudeConfig."*" = ./tests/claude-config;
              provision.enable = true;
            };
            same = u: builtins.toJSON (m.userObjects u) == builtins.replaceStrings [ m.provisionPlaceholder ] [ u ] m.provisionTemplate;
            names = [
              "alice"
              "a-b-9"
              "x"
            ];
          in
          assert lib.all same names;
          pkgs.runCommand "provision-template" { } "echo 'the template is the same as the objects of ${toString names}' > $out";

        # Spikes F0-1 and F0-2 (plan 04, phase 3): the hooks of Claude Code under the adapter, with a fake model.
        claude-hooks = import ./tests/claude-hooks.nix {
          inherit pkgs;
          happiest = config.packages.happiest;
          claudeAgentAcp = config.packages.claude-agent-acp;
        };

        # Step F4 (plan 04, phase 3): the hooks of the work funnel with the real Claude Code, the proxy and the service.
        funnel-hooks = import ./tests/funnel-hooks.nix {
          inherit pkgs;
          happiest = config.packages.happiest;
          claudeAgentAcp = config.packages.claude-agent-acp;
          claudeManaged = import ./claude-managed.nix { inherit pkgs; };
        };

        # Spike F0-5 (plan 06, "Code"; plans/spikes/worktree-env.md): one session loads the environment of a worktree
        # for each task. As Claude Code does, each command starts from the environment of the pod and loads env.sh
        # first; happiest-env-load runs from such a command. The environment of each checkout must be complete, also
        # the variables that have the same value in the checkout before (CGO_ENABLED=0 of Magrathea).
        env-load =
          let
            ws = "/build/ws";
            env = "/build/env";
            se = import ./session-env.nix {
              inherit pkgs;
              nixDirenv = pkgs.nix-direnv;
              envDir = env;
              workspaces = ws;
            };
          in
          pkgs.runCommand "env-load"
            {
              nativeBuildInputs = [ pkgs.direnv ];
            }
            ''
              set -u
              base="HOME=/build/home PATH=${se.envLoad}/bin:${pkgs.direnv}/bin:${pkgs.coreutils}/bin:${pkgs.bash}/bin"
              base="$base DIRENV_CONFIG=${se.direnvConf}/etc/happiest/direnv"
              # claude DIR COMMAND: one Bash command of Claude in a session pod.
              claude() {
                env -i $base ${pkgs.bash}/bin/bash -c '. ${se.direnvConf}/etc/happiest/claude-env.sh; cd "$0" && eval "$1"' "$1" "$2"
              }
              mkdir -p /build/home ${ws}/p/.worktrees/T-0001 ${ws}/p/.worktrees/T-0002
              for d in ${ws}/p ${ws}/p/.worktrees/T-0001 ${ws}/p/.worktrees/T-0002; do
                mkdir -p "$d/bin"
                printf '#!/bin/sh\necho %s\n' "tool-$(basename "$d")" > "$d/bin/tool"
                chmod +x "$d/bin/tool"
                printf 'export SAME=same\nexport WHERE=%s\nPATH_add bin\n' "$(basename "$d")" > "$d/.envrc"
              done
              fail=0
              # The session entry: the start directory, from the environment of the pod.
              claude ${ws}/p 'happiest-env-load'
              for d in p p/.worktrees/T-0001 p/.worktrees/T-0002 p; do
                n=$(basename "$d")
                claude "${ws}/$d" 'happiest-env-load'
                cat ${env}/log
                got=$(claude "${ws}/$d" 'echo "$SAME $WHERE $(tool)"; echo "$PATH"')
                echo "$d: $got"
                if [ "$(echo "$got" | head -1)" != "same $n tool-$n" ]; then
                  echo "FAIL $d: the environment is not complete: $(echo "$got" | head -1)"
                  fail=1
                fi
                if [ "$(echo "$got" | tail -1 | tr ':' '\n' | grep '^${ws}')" != "${ws}/$d/bin" ]; then
                  echo "FAIL $d: PATH must have the bin directory of this checkout only: $(echo "$got" | tail -1)"
                  fail=1
                fi
              done
              [ "$fail" = 0 ]
              touch $out
            '';

        # The build gate (plan 02, "Build gate"; plan 04, phase 2): k3s and a build machine outside the cluster.
        # build-gate-all: the same with a machine that takes all builds (plan 09, question 92).
        inherit
          (
            let
              buildGate =
                allBuilds:
                let
                  # Test keys only (in the store): the host key of the build machine, the key of the admin, and the
                  # key with which the build machine signs its builds.
                  keys = pkgs.runCommand "build-gate-keys" { nativeBuildInputs = [ pkgs.openssh pkgs.nix ]; } ''
                    mkdir $out
                    ssh-keygen -q -t ed25519 -N "" -C host -f $out/host
                    ssh-keygen -q -t ed25519 -N "" -C admin -f $out/admin
                    export HOME=$TMPDIR NIX_STATE_DIR=$TMPDIR/state NIX_CONFIG="experimental-features = nix-command"
                    nix key generate-secret --key-name build-gate-test-1 > $out/sign
                    nix key convert-secret-to-public < $out/sign > $out/sign.pub
                  '';
                  manifest = self.lib.mkK3sManifest {
                    inherit pkgs;
                    daemonImage = config.packages.image-test-daemon;
                    sessionImage = config.packages.image-test-session;
                    users = [ "sven" ];
                    portal.enable = false;
                    sync.enable = false;
                    gitHosts = [ ];
                    daemonCommand = [
                      "/bin/sh"
                      "-c"
                      "exec sleep 2147483647"
                    ];
                    # The node `remote` of the test (the second node: 192.168.1.2). With allBuilds: a user without
                    # trust at the Nix daemon of the machine (as the user of a nixda coordinator).
                    buildMachines = [
                      {
                        host = "192.168.1.2";
                        user = if allBuilds then "hostuser" else "builder";
                        hostKey = builtins.readFile "${keys}/host.pub";
                        maxJobs = 2;
                        inherit allBuilds;
                      }
                    ];
                    buildWorkspaces.sven = [ "w1" ];
                    # One build at a time (maxJobs 1), 4 connections at the gate, 10 s in its queue.
                    buildLimits = {
                      maxParallel = 1;
                      queueTimeout = "10s";
                    };
                  };
                in
                import ./tests/build-gate.nix {
                  inherit
                    pkgs
                    lib
                    manifest
                    keys
                    allBuilds
                    ;
                  inherit (manifest) images;
                  happiest = config.packages.happiest;
                };
            in
            {
              build-gate = buildGate false;
              build-gate-all = buildGate true;
            }
          )
          build-gate
          build-gate-all
          ;

        # What the auto-deploy of k3s does with objects that go away from a manifest (happiest remove, plan 02).
        k3s-prune = import ./tests/k3s-prune.nix { inherit pkgs; };

        # k3s with gVisor: the launcher, the bridge, the proxy, session pods (plan 04, K0-2).
        k3s =
          let
            daemonImage = config.packages.image-test-daemon;
            sessionImage = config.packages.image-test-session;
            manifest = self.lib.mkK3sManifest {
              inherit pkgs daemonImage sessionImage;
              # The second user only for the checks between namespaces (ADR-0014).
              users = [
                "sven"
                "alice"
              ];
              # No Envoy Gateway and no Keycloak in the VM: the portal without its route and realm.
              portal = {
                routes = false;
                realm = false;
              };
              # The git host of the test: git-test-server on the VM (the VM has no network).
              gitHosts = [
                {
                  name = "test";
                  host = "git.test";
                  url = "http://192.168.1.1:48010";
                  username = "tester";
                }
              ];
              # The Claude configuration of the user (plan 02): a CLAUDE.md and a skill.
              claudeConfig.sven = ./tests/claude-config;
              # mcpAllowTools: the default, all tools of the table of happiest-proxy with their checks (question 38).
              # One model request for each session: the second one of the session "a session" is refused.
              modelLimits.perSession = 1;
              reapInterval = "2s";
              reapGrace = "5s";
              # The VM has no network: fake-anthropic (in the same pod) takes the place of api.anthropic.com.
              proxyArgs = [
                "--model-upstream"
                "http://127.0.0.1:48000"
              ];
              daemonCommand = [
                "/bin/sh"
                "-c"
                "exec sleep 2147483647"
              ];
              # The work funnel (plan 06). The VM has no Happier login: the VM test funnel-dispatch tests the dispatcher.
              funnel = {
                enable = true;
                dispatcher.enable = false;
              };
            };
            # A second instance in the same cluster (plan 02, "Delivery"): no name of the cluster is the same, and the
            # admission policies of one instance do not apply to the namespaces of the other.
            manifestNext = self.lib.mkK3sManifest {
              inherit pkgs daemonImage sessionImage;
              instance = "happiest-next";
              users = [ "sven" ];
              funnel.enable = true;
              portal = {
                routes = false;
                realm = false;
                # jwt-test-issuer on the VM takes the place of Keycloak.
                jwksUrl = "http://192.168.1.1:48020/jwks";
              };
              # ADR-0019: a member of the group gets the parts at the first login.
              provision.enable = true;
              nix.enable = false;
              sync.enable = false;
              gitHosts = [ ];
              daemonCommand = [
                "/bin/sh"
                "-c"
                "exec sleep 2147483647"
              ];
            };
          in
          import ./tests/k3s.nix {
            inherit pkgs lib manifest manifestNext;
            inherit (manifest) images;
            happiest = config.packages.happiest;
          };
      };
    };
}
