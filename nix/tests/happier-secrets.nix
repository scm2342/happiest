# VM test: a saved secret of the Happier account reaches a custom ACP backend as an environment variable (plan 04,
# ADR-0014). A self-hosted Happier server (light flavor) runs in the VM. setup.mjs makes the account and writes the
# settings (as the app would); the Happier daemon starts the session with `happier session create`. The backend
# command writes only a hash of the variable, then runs the stub agent.
#
# Question 81: the start script of a daemon makes the backend entry `happiest` after its login and binds the saved
# secrets HAPPIEST_* (happiest-ensure-backend). The saved secret has the name HAPPIEST_CLAUDE_TOKEN.
{
  pkgs,
  happier,
  happierServer,
  happiest,
  daemonEntry,
  ensureBackend,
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
  # The command of the entry `happiest` that the daemon makes (question 81): as `backend`, for the variable
  # HAPPIEST_CLAUDE_TOKEN.
  autoBackend = pkgs.writeShellScript "auto-backend" ''
    if [ -n "''${HAPPIEST_CLAUDE_TOKEN:-}" ]; then
      printf %s "$HAPPIEST_CLAUDE_TOKEN" | ${pkgs.coreutils}/bin/sha256sum | ${pkgs.coreutils}/bin/cut -d' ' -f1 > /tmp/got-auto
    else
      echo unset > /tmp/got-auto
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
    # bob: a daemon without login, as a new daemon pod (the start script and the pairing links, ADR-0014).
    users.users.bob = {
      isNormalUser = true;
      uid = 1001;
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
    import json

    def alice(cmd, **kw):
        return machine.succeed(f"su - alice -c '${exports} {cmd}'", **kw)

    machine.wait_for_unit("happier-server")
    try:
        machine.wait_until_succeeds("curl -sf http://127.0.0.1:3005/health", timeout=120)
    finally:
        print(machine.execute("journalctl -u happier-server --no-pager | tail -40")[1])
    print(machine.succeed("curl -s http://127.0.0.1:3005/ready"))

    with subtest("account and settings without the app"):
        print(alice("DIST=${dist} SECRET_VALUE=${secretValue} SECRET_NAME=HAPPIEST_CLAUDE_TOKEN BACKEND_COMMAND=${backend} node ${./happier-secrets/setup.mjs}"))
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

    with subtest("the start script of a new daemon publishes only the pairing links, and starts after the approval"):
        bob = ("HAPPIER_SERVER_URL=http://127.0.0.1:3005 HAPPIER_HOME_DIR=/home/bob/.happier HAPPIER_FEATURE_BUG_REPORTS__ENABLED=0 HAPPIEST_USER=bob HAPPIEST_PAIRING_FILE=/home/bob/run/pairing.json"
               " HAPPIEST_BACKEND_COMMAND=${autoBackend} HAPPIEST_ENSURE_BACKEND=1 HAPPIEST_ENSURE_BACKEND_EVERY=5")
        machine.succeed(f"su - bob -c '{bob} nohup ${daemonEntry}/bin/happiest-daemon-entry > /tmp/bob-entry.log 2>&1 &'")
        machine.wait_until_succeeds("grep -q waiting /home/bob/run/pairing.json", timeout=120)
        pairing = json.loads(machine.succeed("cat /home/bob/run/pairing.json"))
        print(f"RESULT pairing fields: {sorted(pairing)}")
        assert sorted(pairing) == ["expiresAt", "mobileUrl", "state", "webUrl"], pairing
        assert "key=" in pairing["webUrl"], pairing["webUrl"]
        key = pairing["webUrl"].split("key=")[1].split("&")[0]
        print(alice(f"happier auth approve --public-key {key} --json"))
        machine.wait_until_succeeds("grep -q loggedIn /home/bob/run/pairing.json", timeout=90)
        machine.wait_until_succeeds("su - bob -c '" + bob + " happier auth status --json' | grep -q '\"daemonRunning\": *true'", timeout=120)
        print(machine.succeed("cat /tmp/bob-entry.log"))

    with subtest("the daemon makes the backend entry happiest and binds the saved secrets HAPPIEST_*"):
        settings = "DIST=${dist} node ${./happier-secrets/settings.mjs}"
        def read():
            return json.loads(alice(f"{settings} read").strip().splitlines()[-1])
        machine.wait_until_succeeds("grep -q 'happiest-backend: made the backend' /tmp/bob-entry.log", timeout=60)
        print(machine.succeed("grep happiest-backend /tmp/bob-entry.log"))
        s = read()
        print(f"RESULT Q81 settings after the start of the daemon: {json.dumps(s)}")
        entry = [b for b in s["backends"] if b["id"] == "happiest"]
        assert len(entry) == 1, s
        e = entry[0]
        assert e["command"] == "${autoBackend}" and e["resume"] is True, e
        assert e["env"] == {"HAPPIEST_CLAUDE_TOKEN": {"t": "savedSecret", "secretId": "s1"}}, e
        assert [b["id"] for b in s["backends"]] == ["secrettest", "happiest"], "the entry secrettest stays"

        # A session with the entry that the daemon made gets the saved secret.
        out = machine.execute("su - alice -c '${exports} timeout 120 happier session create --backend acpBackend:happiest --path /tmp/w --title auto --prompt hello --json'")
        print(out)
        machine.wait_for_file("/tmp/got-auto", timeout=90)
        got = machine.succeed("cat /tmp/got-auto").strip()
        print(f"RESULT Q81 hash in the backend of the entry happiest: {got}")
        assert got == "${expected}", f"the session of the entry happiest did not get the secret (got {got})"

        # A second run changes nothing: no write, the same version.
        v1 = read()["version"]
        out = machine.succeed(f"su - bob -c '{bob} ${ensureBackend}/bin/happiest-ensure-backend'")
        print(out)
        assert "nothing to do" in out, out
        assert read()["version"] == v1, "a second run wrote the settings"

        # A value that the user set stays; a secret HAPPIEST_* that the user adds later gets bound (the loop, 5 s).
        print(alice(f"{settings} set-literal happiest HAPPIEST_CLAUDE_TOKEN custom"))
        print(alice(f"SECRET_VALUE=git-test-token {settings} add-secret HAPPIEST_GIT_TOKEN_TEST"))
        machine.wait_until_succeeds("grep -q 'happiest-backend: bound in the backend \"happiest\": HAPPIEST_GIT_TOKEN_TEST' /tmp/bob-entry.log", timeout=60)
        e = [b for b in read()["backends"] if b["id"] == "happiest"][0]
        print(f"RESULT Q81 entry after a custom value and a new secret: {json.dumps(e)}")
        assert e["env"]["HAPPIEST_CLAUDE_TOKEN"] == {"t": "literal", "v": "custom"}, "the custom value changed"
        assert e["env"]["HAPPIEST_GIT_TOKEN_TEST"] == {"t": "savedSecret", "secretId": "s-happiest_git_token_test"}, e

    with subtest("the secret is not in plain text in the logs, the Happier home or the data of the server"):
        machine.fail("grep -r -a -l '${secretValue}' /tmp/daemon.log /home/alice/.happier /var/lib/happier-server")
  '';
}
