{ ... }:
{
  perSystem =
    { pkgs, ... }:
    let
      # The pinned version of claude-agent-acp (plan 02).
      adapterVersion = "0.112.0";

      # nix flake check with a log file and a status file in .cache/check/ (nix/check-log.py, from magrathea):
      # the readable log on the terminal and in .cache/check/<time>.log, the progress in .cache/check/status.txt.
      checkLogged = pkgs.writeShellScript "check-logged" ''
        set -o pipefail
        d="$PRJ_ROOT/.cache/check"
        mkdir -p "$d"
        log="$d/$(date +%Y%m%d-%H%M%S).log"
        ln -sfn "$log" "$d/latest.log"
        nix flake check -L --log-format internal-json "$@" 2>&1 |
          ${pkgs.python3}/bin/python3 ${./check-log.py} "$log" "$d/status.txt"
        rc=$?
        echo "exit code: $rc" >> "$d/status.txt"
        exit "$rc"
      '';
      # The update of the adapter and of Claude Code (plan 02, "Updates"): Claude Code is the version that the Agent SDK
      # of the adapter expects (nix/adapter.nix).
      updateAdapter = pkgs.writeShellScript "update-adapter" ''
        set -euo pipefail
        export PATH=${
          pkgs.lib.makeBinPath [
            pkgs.nodejs_22
            pkgs.jq
            pkgs.gnutar
            pkgs.gzip
            pkgs.gnused
            pkgs.coreutils
            pkgs.prefetch-npm-deps
          ]
        }:$PATH
        v=''${1:?usage: update-adapter VERSION|latest (of @agentclientprotocol/claude-agent-acp)}
        cd "$PRJ_ROOT/nix/adapter"
        if [ "$v" = latest ]; then v=$(npm view @agentclientprotocol/claude-agent-acp version); fi
        jq --arg v "$v" '.version = $v | .dependencies["@agentclientprotocol/claude-agent-acp"] = $v' package.json > package.json.new
        mv package.json.new package.json
        npm install --package-lock-only --ignore-scripts --no-audit --no-fund >/dev/null
        sdk=$(jq -r '.packages["node_modules/@anthropic-ai/claude-agent-sdk"].version' package-lock.json)
        tmp=$(mktemp -d)
        (cd "$tmp" && npm pack --silent "@anthropic-ai/claude-agent-sdk@$sdk" >/dev/null && tar -xzf ./*.tgz package/manifest.json)
        cp "$tmp/package/manifest.json" claude-runtime-manifest.json
        rm -rf "$tmp"
        hash=$(prefetch-npm-deps package-lock.json 2>/dev/null)
        sed -i "s|npmDepsHash = \"sha256-[^\"]*\";|npmDepsHash = \"$hash\";|" ../adapter.nix
        sed -i "s|adapterVersion = \"[^\"]*\";|adapterVersion = \"$v\";|" ../devshells.nix
        echo "claude-agent-acp $v, Agent SDK $sdk, Claude Code $(jq -r .version claude-runtime-manifest.json)"
        echo "next: git add; check; smoke-host (uses Claude turns); commit; then the update of happiest in the configuration of the host"
      '';
    in
    {
      devshells.default = {
        name = "happiest-dev";
        packages = with pkgs; [
          go
          gopls
          gotools
          golangci-lint
          jq
          nodejs_22
          shellcheck
          git
          kubectl
        ];
        # Caches in the project (.cache/, ignored by git). Thus, the tools also operate in a sandbox (for example,
        # nono) that does not permit writes to ~/.cache or ~/.npm.
        env = [
          {
            name = "npm_config_cache";
            eval = "$PRJ_ROOT/.cache/npm";
          }
          {
            name = "TMPDIR";
            eval = "$PRJ_ROOT/.cache/tmp";
          }
          {
            name = "CGO_ENABLED";
            value = "0";
          }
          {
            name = "GOTOOLCHAIN";
            value = "local";
          }
          {
            name = "GOCACHE";
            eval = "$PRJ_ROOT/.cache/go-build";
          }
          {
            name = "GOPATH";
            eval = "$PRJ_ROOT/.cache/go";
          }
          {
            name = "GOMODCACHE";
            eval = "$PRJ_ROOT/.cache/go-mod";
          }
          {
            name = "GOTMPDIR";
            eval = "$PRJ_ROOT/.cache/go-tmp";
          }
          {
            name = "HCS_ADAPTER_VERSION";
            value = adapterVersion;
          }
        ];
        devshell.startup.cache-dirs.text = ''
          mkdir -p "$PRJ_ROOT/.cache/npm" "$PRJ_ROOT/.cache/tmp" "$PRJ_ROOT/.cache/go-build" "$PRJ_ROOT/.cache/go-mod" "$PRJ_ROOT/.cache/go-tmp"
        '';
        commands = [
          {
            name = "happiest";
            help = "the CLI of the user from this checkout: happiest setup|status|login|logout|remove|mirror-claude-config --user NAME (KUBECONFIG)";
            command = ''
              go build -C "$PRJ_ROOT" -o "$PRJ_ROOT/.cache/bin/happiest" ./cmd/happiest && exec "$PRJ_ROOT/.cache/bin/happiest" "$@"
            '';
          }
          {
            name = "update-adapter";
            help = "pin another claude-agent-acp (and its Claude Code): update-adapter VERSION|latest";
            command = ''exec ${updateAdapter} "$@"'';
          }
          {
            name = "mirror-claude-config";
            help = "skills, agents, commands and CLAUDE.md of ~/.claude into the sessions: mirror-claude-config --user NAME";
            command = ''
              exec happiest mirror-claude-config "$@"
            '';
          }
          {
            name = "check";
            help = "run all checks, also the VM tests (ADR-0004); check-status shows the progress";
            command = ''
              ${checkLogged} --max-jobs "''${HAPPIEST_CHECK_JOBS:-4}" "$@"
            '';
          }
          {
            name = "check-status";
            help = "the progress of the running or last check (watch -n 10 check-status)";
            command = ''
              cat "$PRJ_ROOT/.cache/check/status.txt" 2>/dev/null || echo "check-status: no check ran yet"
            '';
          }
          {
            name = "vm-test";
            help = "run one VM test: vm-test <name> [--rebuild]";
            command = ''
              test="$1"; shift
              sys=$(nix eval --impure --raw --expr builtins.currentSystem)
              nix build -L ".#checks.$sys.$test" "$@"
            '';
          }
          {
            name = "install-adapter";
            help = "install the pinned claude-agent-acp ($HCS_ADAPTER_VERSION) into .cache/adapter for smoke-host";
            command = ''
              d="$PRJ_ROOT/.cache/adapter"
              mkdir -p "$d" && cd "$d"
              [ -f package.json ] || npm init -y >/dev/null
              npm install --save-exact --ignore-scripts "@agentclientprotocol/claude-agent-acp@$HCS_ADAPTER_VERSION"
            '';
          }
          {
            name = "smoke-host";
            help = "the ACP smoke test against the adapter on the host, without a container (plan 03; uses Claude turns)";
            command = ''
              set -euo pipefail
              a="$PRJ_ROOT/.cache/adapter/node_modules/@agentclientprotocol/claude-agent-acp/dist/index.js"
              [ -f "$a" ] || { echo "smoke-host: run install-adapter first"; exit 1; }
              go build -C "$PRJ_ROOT" -o "$PRJ_ROOT/.cache/bin/" ./cmd/acp-smoke ./cmd/mcp-test-server
              exec "$PRJ_ROOT/test/smoke-host.sh" "$a"
            '';
          }
          {
            name = "install-hooks";
            help = "install the pre-push hook that runs all checks (ADR-0005)";
            command = ''
              ln -sf ../../nix/git-hooks/pre-push "$(git rev-parse --git-path hooks)/pre-push"
              echo "pre-push hook installed"
            '';
          }
        ];
      };
    };
}
