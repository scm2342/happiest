# VM test of the wrapper with rootless podman, runc (baseline) and runsc (gVisor) (plan 03, level "VM"; plan 04, S0-2).
# A stub ACP agent (test/stub-agent.mjs) takes the place of claude-agent-acp: no network, no Claude.
{ pkgs, wrapper }:
let
  stubImage = pkgs.dockerTools.buildLayeredImage {
    name = "localhost/hcs-stub";
    tag = "test";
    contents = [ pkgs.coreutils ];
    # Not a store path: the wrapper mounts the /nix/store of the host over the /nix/store of the image. Node comes
    # from the store of the VM (environment.systemPackages), as tools of the host do in the real setup.
    extraCommands = "mkdir -p tmp home/node app && cp ${../../test/stub-agent.mjs} app/stub-agent.mjs";
    config.Entrypoint = [
      "${pkgs.nodejs_22}/bin/node"
      "/app/stub-agent.mjs"
    ];
  };
  acpSmoke = ../../test/acp-smoke.mjs;
  mcpServer = ../../test/mcp-loopback-server.mjs;

  # The kill tests as one script: a FIFO on fd 7 takes the place of the pipe of Happier.
  killTest = pkgs.writeShellScript "kill-test" ''
    set -u
    rt=$1
    export HCS_IMAGE=localhost/hcs-stub:test HCS_RUNTIME=$rt HAPPIER_SESSION_ID="kill-$rt"
    name="hcs-kill-$rt"
    exists() { podman container exists "$name"; }
    wait_gone() { for _ in $(seq 1 "$1"); do exists || return 0; sleep 0.5; done; return 1; }
    start() {
      rm -f /tmp/fifo; mkfifo /tmp/fifo
      (cd ~/ws && exec happier-claude-sandbox) < /tmp/fifo > /dev/null 2> "/tmp/kill-$rt.stderr" &
      wpid=$!
      exec 7> /tmp/fifo
      for _ in $(seq 1 60); do exists && break; sleep 0.5; done
      exists || echo "INFO  [$rt] container did not start: $(cat "/tmp/kill-$rt.stderr")"
    }

    start
    t0=$(date +%s%N); kill -TERM "$wpid"; wait "$wpid"; rc=$?
    ms=$(( ($(date +%s%N) - t0) / 1000000 ))
    exec 7>&-
    echo "INFO  [$rt] SIGTERM: exit code $rc after $ms ms"
    if exists; then echo "FAIL  [$rt] container left after SIGTERM"; else echo "PASS  [$rt] container removed after SIGTERM"; fi
    if (( ms < 1000 )); then echo "PASS  [$rt] SIGTERM handled within 1 s"; else echo "FAIL  [$rt] SIGTERM took $ms ms"; fi

    start
    kill -9 "$wpid"
    if wait_gone 6; then echo "INFO  [$rt] after SIGKILL the container went with stdin still open"
    else echo "INFO  [$rt] after SIGKILL the container stays while stdin is open (expected)"; fi
    exec 7>&-
    if wait_gone 30; then echo "PASS  [$rt] container removed after SIGKILL and pipe close"
    else echo "FAIL  [$rt] container left after SIGKILL and pipe close"; podman rm -f -t 0 "$name" > /dev/null; fi

    start
    kill -9 "$wpid"; sleep 0.5
    happier-claude-sandbox --reap
    if wait_gone 20; then echo "PASS  [$rt] --reap removed the orphan"; else echo "FAIL  [$rt] --reap left the orphan"; fi
    exec 7>&-
  '';
in
pkgs.testers.runNixOSTest {
  name = "sandbox";

  nodes.machine =
    { pkgs, ... }:
    {
      virtualisation = {
        memorySize = 4096;
        diskSize = 8192;
        cores = 2;
        podman.enable = true;
        # The NixOS setting that the real host needs too: runsc as a runtime of podman, by name.
        podman.extraRuntimes = [
          pkgs.runc
          pkgs.gvisor
        ];
      };
      users.users.alice.isNormalUser = true;
      environment.systemPackages = [
        wrapper
        pkgs.nodejs_22
        pkgs.git
      ];
    };

  testScript = ''
    import json, shlex

    def su(cmd):
        return f"su alice -l -c {shlex.quote(cmd)}"

    results = []
    def check(ok, text):
        results.append(("PASS" if ok else "FAIL") + "  " + text)
        print(results[-1])

    machine.wait_for_unit("multi-user.target")
    machine.succeed("loginctl enable-linger alice")
    machine.wait_for_unit("user@1000.service")
    host_kernel = machine.succeed("cat /proc/version").strip()

    with subtest("prepare"):
        machine.succeed(su("podman load < ${stubImage}"))
        machine.succeed(su(
            "mkdir -p ~/ws ~/.ssh ~/.claude/skills/s1 ~/.local/state/happier-claude-sandbox"
            " && echo CANARY-SSH > ~/.ssh/id_test"
            " && echo SKILL-S1 > ~/.claude/skills/s1/SKILL.md"
            " && (umask 077; echo sk-test > ~/.local/state/happier-claude-sandbox/api-key)"
            " && git -C ~/ws init -q"
        ))
        machine.succeed(su("nohup node ${mcpServer} 47999 > /tmp/mcp.url 2> /tmp/mcp.log &"))
        machine.wait_until_succeeds("test -s /tmp/mcp.url")

    def smoke(rt, prompts, extra=""):
        args = " ".join("--prompt " + shlex.quote(p) for p in prompts)
        cmd = (f"cd ~/ws && HCS_IMAGE=localhost/hcs-stub:test HCS_RUNTIME={rt} HAPPIER_SESSION_ID=s-{rt}"
               f" node ${acpSmoke} --cwd /home/alice/ws --timeout-ms 120000 {extra} {args}"
               f" -- happier-claude-sandbox 2> /tmp/{rt}.stderr")
        rc, out = machine.execute(su(cmd), timeout=300)
        print(machine.execute(f"cat /tmp/{rt}.stderr")[1])
        try:
            return json.loads(out)
        except Exception:
            print(f"no JSON from acp-smoke (rc {rc}): {out}")
            return {"error": "no JSON", "replies": []}

    for rt in ["runc", "runsc"]:
        with subtest(f"session with {rt}"):
            prompts = [
                "echo hello",
                "kernel",
                "write /home/alice/ws/out.txt from-the-sandbox",
                "read /home/alice/.ssh/id_test",
                "ls /home/alice",
                "read /home/node/.claude/skills/s1/SKILL.md",
                "env ANTHROPIC_API_KEY",
                "id",
                "mcp hostmcp",
            ]
            s = smoke(rt, prompts, "--mcp-http hostmcp=http://127.0.0.1:47999/mcp")
            print(json.dumps(s, indent=1))
            rep = s.get("replies", []) + [""] * len(prompts)
            echo, kernel, write, ssh, ls, skill, env, ident, mcp = rep[:9]
            check("error" not in s, f"[{rt}] session ran: {s.get('error', 'ok')}")
            check(echo == "hello", f"[{rt}] ACP through the wrapper")
            print(f"[{rt}] kernel in the container: {kernel}")
            if rt == "runsc":
                check(kernel not in ("", host_kernel), f"[{rt}] kernel is not the host kernel (gVisor)")
            check(write == "OK", f"[{rt}] write into the workspace: {write}")
            owner = machine.execute("stat -c %U /home/alice/ws/out.txt")[1].strip()
            check(owner == "alice", f"[{rt}] the file belongs to alice on the host: {owner}")
            machine.execute("rm -f /home/alice/ws/out.txt")
            check(ssh.startswith("ERR"), f"[{rt}] SSH canary in the host home not visible: {ssh}")
            check(ls == "ws", f"[{rt}] only the workspace of the host home is visible: ls /home/alice = {ls!r}")
            check(skill == "SKILL-S1", f"[{rt}] seeded skill readable: {skill}")
            check(env == "sk-test", f"[{rt}] API key passed: {env}")
            check(ident == "1000:100", f"[{rt}] uid and gid of alice: {ident}")
            check(mcp == "HOSTWORD-99", f"[{rt}] MCP on the host loopback: {mcp}")

        with subtest(f"resume with {rt}"):
            sid = s.get("sessionId", "none")
            s2 = smoke(rt, ["history"], f"--load {sid}")
            hist = (s2.get("replies") or [""])[0]
            check(hist.startswith("echo hello | kernel"), f"[{rt}] session/load in a new container: {hist[:60]}")

        with subtest(f"kill tests with {rt}"):
            out = machine.execute(su(f"${killTest} {rt}"), timeout=300)[1]
            print(out)
            for line in out.splitlines():
                if line.startswith("PASS") or line.startswith("FAIL"):
                    results.append(line)

    with subtest("leftovers"):
        left = machine.succeed(su("podman ps -a --filter label=io.happier.claude-sandbox=1 --format '{{.Names}}'")).strip()
        check(left == "", f"no managed containers left: {left!r}")

    print("\n=== RESULTS ===\n" + "\n".join(results))
    failed = [r for r in results if r.startswith("FAIL")]
    assert not failed, f"{len(failed)} failed:\n" + "\n".join(failed)
  '';
}
