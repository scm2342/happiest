# VM test: a saved secret of the Happier account reaches a custom ACP backend as an environment variable (plan 04,
# ADR-0014). A self-hosted Happier server (light flavor) runs in the VM. setup.mjs makes the account and writes the
# settings (as the app would); the Happier daemon starts the session with `happier session create`. The backend
# command writes only a hash of the variable, then runs the stub agent.
{
  pkgs,
  happier,
  happierServer,
  happiest,
}:
let
  secretValue = "happiest-test-secret-0815";
  expected = builtins.hashString "sha256" secretValue;
  dist = "${happier}/lib/node_modules/@happier-dev/cli/dist";
  backend = pkgs.writeShellScript "secrettest-backend" ''
    if [ -n "''${HAPPIEST_TEST:-}" ]; then
      printf %s "$HAPPIEST_TEST" | ${pkgs.coreutils}/bin/sha256sum | ${pkgs.coreutils}/bin/cut -d' ' -f1 > /tmp/got
    else
      echo unset > /tmp/got
    fi
    exec ${happiest}/bin/stub-agent "$@"
  '';
  env = {
    HAPPIER_SERVER_URL = "http://127.0.0.1:3005";
    HAPPIER_HOME_DIR = "/home/alice/.happier";
    HAPPIER_FEATURE_BUG_REPORTS__ENABLED = "0";
  };
  exports = pkgs.lib.concatStringsSep " " (pkgs.lib.mapAttrsToList (k: v: "${k}=${v}") env);
in
pkgs.testers.runNixOSTest {
  name = "happier-secrets";
  nodes.machine = {
    virtualisation = {
      memorySize = 3072;
      cores = 2;
      diskSize = 4096;
    };
    # The Bun binaries of the server are not patched (nix/happier-server.nix).
    programs.nix-ld = {
      enable = true;
      libraries = happierServer.nixLdLibraries;
    };
    systemd.coredump.enable = false;
    users.users.alice = {
      isNormalUser = true;
      uid = 1000;
    };
    environment.systemPackages = [
      happier
      pkgs.nodejs_22
      pkgs.curl
    ];
    systemd.services.happier-server = {
      wantedBy = [ "multi-user.target" ];
      environment = {
        PORT = "3005";
        HAPPIER_SERVER_LIGHT_DATA_DIR = "/var/lib/happier-server";
        HAPPIER_FEATURE_BUG_REPORTS__ENABLED = "0";
        HOME = "/var/lib/happier-server";
      };
      serviceConfig = {
        ExecStart = "${happierServer}/bin/happier-server";
        StateDirectory = "happier-server";
        WorkingDirectory = "/var/lib/happier-server";
      };
    };
  };
  testScript = ''
    def alice(cmd, **kw):
        return machine.succeed(f"su - alice -c '${exports} {cmd}'", **kw)

    machine.wait_for_unit("happier-server")
    try:
        machine.wait_until_succeeds("curl -sf http://127.0.0.1:3005/health", timeout=120)
    finally:
        print(machine.execute("journalctl -u happier-server --no-pager | tail -40")[1])
    print(machine.succeed("curl -s http://127.0.0.1:3005/ready"))

    with subtest("account and settings without the app"):
        print(alice("DIST=${dist} SECRET_VALUE=${secretValue} BACKEND_COMMAND=${backend} node ${./happier-secrets/setup.mjs}"))
        print(alice("happier auth status --json"))

    with subtest("daemon"):
        machine.succeed("su - alice -c '${exports} nohup happier daemon start-sync > /tmp/daemon.log 2>&1 &'")
        machine.wait_until_succeeds("su - alice -c '${exports} happier auth status --json' | grep -q '\"daemonRunning\": *true'", timeout=120)

    with subtest("a session with the custom backend gets the saved secret"):
        machine.succeed("mkdir -p /tmp/w && chown alice /tmp/w")
        out = machine.execute("su - alice -c '${exports} timeout 120 happier session create --backend acpBackend:secrettest --path /tmp/w --title t --prompt hello --json'")
        print(out)
        try:
            machine.wait_for_file("/tmp/got", timeout=90)
        finally:
            print(machine.execute("tail -60 /tmp/daemon.log")[1])
            print(machine.execute("ls -la /home/alice/.happier /home/alice/.happier/logs 2>&1; for f in $(ls -t /home/alice/.happier/logs/* 2>/dev/null | head -3); do echo == $f; grep -i -E 'acp|secrettest|spawn|error|env' $f | tail -40; done")[1])
        got = machine.succeed("cat /tmp/got").strip()
        print(f"RESULT hash in the backend: {got}")
        assert got == "${expected}", f"the backend did not get the saved secret (got {got})"

    with subtest("the secret is not in plain text in the logs, the Happier home or the data of the server"):
        machine.fail("grep -r -a -l '${secretValue}' /tmp/daemon.log /home/alice/.happier /var/lib/happier-server")
  '';
}
