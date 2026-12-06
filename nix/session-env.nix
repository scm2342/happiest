# The environment of a session (plan 02, "Environments"): `happiest-env-load` loads the .envrc of the workspace
# through direnv into envDir/env.sh, and the file of CLAUDE_ENV_FILE (claude-env.sh) loads env.sh before each Bash
# command of Claude Code. Used by the session image (nix/images.nix, with the defaults) and by the check env-load
# (with paths of the build sandbox).
{
  pkgs,
  nixDirenv,
  envDir ? "/tmp/happiest-env",
  workspaces ? "/workspaces",
}:
{
  direnvConf = pkgs.runCommand "happiest-direnv" { } ''
    mkdir -p $out/etc/happiest/direnv/lib
    cat > $out/etc/happiest/direnv/direnv.toml <<'EOT'
    [global]
    warn_timeout = "0s"
    hide_env_diff = true
    load_dotenv = false
    # The check of direnv protects a laptop from a foreign repository. In the sandbox the agent can run all code.
    [whitelist]
    prefix = [ "${workspaces}" ]
    EOT
    echo 'source ${nixDirenv}/share/nix-direnv/direnvrc' > $out/etc/happiest/direnv/lib/nix-direnv.sh
    cat > $out/etc/happiest/claude-env.sh <<'EOT'
    if [ -r ${envDir}/env.sh ]; then
      . ${envDir}/env.sh
    elif [ -e ${envDir}/building ]; then
      echo "happiest: the environment of .envrc is still loading (log: ${envDir}/log). Its tools are missing until then." >&2
    elif [ -e ${envDir}/failed ]; then
      echo "happiest: the environment of .envrc failed (log: ${envDir}/log). Fix .envrc, then run happiest-env-load." >&2
    fi
    EOT
  '';
  # No runtimeInputs: they would change PATH, and direnv would put that PATH into the environment of Claude.
  envLoad = pkgs.writeShellApplication {
    name = "happiest-env-load";
    text = ''
      out=${envDir}
      mkdir -p "$out"
      rm -f "$out/env.sh" "$out/env.tmp" "$out/ready" "$out/failed" "$out/none" "$out/log"
      dir=$(pwd)
      rc=""
      case "$dir" in
        ${workspaces} | ${workspaces}/*)
          d=$dir
          while :; do
            if [ -f "$d/.envrc" ]; then rc=$d/.envrc; break; fi
            if [ "$d" = ${workspaces} ]; then break; fi
            d=$(dirname "$d")
          done
          ;;
      esac
      if [ -z "$rc" ]; then
        touch "$out/none"
        exit 0
      fi
      touch "$out/building"
      echo "happiest: loading $rc" > "$out/log"
      # The NetworkPolicy admits a new pod after some seconds (as for the proxy, refer to acp-bridge): wait until
      # the builder answers.
      if [ -n "''${NIX_REMOTE:-}" ]; then
        for i in $(seq 60); do
          if nix store info >/dev/null 2>&1; then break; fi
          if [ "$i" = 60 ]; then echo "happiest: the Nix builder does not answer" >> "$out/log"; fi
          sleep 1
        done
      fi
      # direnv writes the difference to the environment of this process. Claude Code loads env.sh into the environment
      # of the pod, which does not have an earlier load. Thus first undo an earlier load (a command of Claude loaded
      # env.sh before it ran this program): else env.sh does not have the variables that have the same value in the
      # earlier checkout, and a second load in the same directory gives an empty env.sh (spike F0-5).
      if [ -n "''${DIRENV_DIR:-}" ]; then
        eval "$(cd / && direnv export bash 2>> "$out/log")"
      fi
      code=0
      timeout "''${HAPPIEST_ENV_TIMEOUT:-1800}" direnv export bash > "$out/env.tmp" 2>> "$out/log" || code=$?
      if [ "$code" = 0 ]; then
        mv "$out/env.tmp" "$out/env.sh"
        touch "$out/ready"
      else
        echo "happiest: direnv stopped with exit code $code" >> "$out/log"
        touch "$out/failed"
      fi
      rm -f "$out/building"
    '';
  };
}
