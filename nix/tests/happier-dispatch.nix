# VM test (spike F0-3, plan 04 phase 3, plan 06 "The dispatcher"): what the dispatcher of the work funnel can do
# with the Happier CLI, against a self-hosted Happier server (light flavor) in the VM. It shares the account setup
# with the VM test happier-secrets. The backend command logs its environment (with the Happier session ID), then
# runs the stub agent with a trace of the ACP messages. Each question of F0-3 prints a line "RESULT Qn: ...".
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
  backend = pkgs.writeShellScript "dispatch-backend" ''
    h=unset
    if [ -n "''${HAPPIEST_TEST:-}" ]; then
      h=$(printf %s "$HAPPIEST_TEST" | ${pkgs.coreutils}/bin/sha256sum | ${pkgs.coreutils}/bin/cut -d' ' -f1)
    fi
    echo "pid=$$ session=''${HAPPIER_SESSION_ID:-NONE} role=''${HAPPIEST_FUNNEL_ROLE-UNSET} starter=''${HAPPIEST_FUNNEL_STARTER-UNSET} secret=$h" >> /tmp/dispatch/env.log
    export STUB_AGENT_TRACE=/tmp/dispatch/trace CLAUDE_CONFIG_DIR=/tmp/dispatch/claude STUB_AGENT_PERMIT_TIMEOUT=20s
    exec ${happiest}/bin/stub-agent "$@"
  '';
  backends = builtins.toJSON [
    {
      id = "roletest";
      name = "roletest";
      title = "Role test";
      command = "${backend}";
      # As the entry `happiest` on dc1: "Supports session resume" on (plan 02, "Happier daemon").
      capabilities.supportsLoadSession = true;
      env = {
        HAPPIEST_FUNNEL_ROLE = {
          t = "literal";
          v = "implementer";
        };
        HAPPIEST_TEST = {
          t = "savedSecret";
          secretId = "s1";
        };
      };
    }
  ];
  env = {
    HAPPIER_SERVER_URL = "http://127.0.0.1:3005";
    HAPPIER_HOME_DIR = "/home/alice/.happier";
    HAPPIER_FEATURE_BUG_REPORTS__ENABLED = "0";
  };
  exports = pkgs.lib.concatStringsSep " " (pkgs.lib.mapAttrsToList (k: v: "${k}=${v}") env);
in
pkgs.testers.runNixOSTest {
  name = "happier-dispatch";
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
    environment.etc."happier-dispatch/backends.json".text = backends;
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
    import json, re, time

    def sh(cmd, timeout=180):
        """Runs a command as alice; returns (rc, output)."""
        return machine.execute(f"su - alice -c '${exports} timeout {timeout} {cmd}'")

    def find_key(obj, key):
        if isinstance(obj, dict):
            if key in obj and isinstance(obj[key], str):
                return obj[key]
            for v in obj.values():
                r = find_key(v, key)
                if r:
                    return r
        if isinstance(obj, list):
            for v in obj:
                r = find_key(v, key)
                if r:
                    return r
        return None

    def create(args):
        rc, out = sh(f"happier session create --backend acpBackend:roletest --path /tmp/w {args} --json")
        print(f"create {args!r}: rc={rc}\n{out}")
        assert rc == 0, "session create failed"
        data = json.loads(out[out.index("{"):])
        sid = find_key(data, "sessionId") or find_key(data, "id")
        assert sid, "no session ID in the output of session create"
        return sid

    def starts(sid):
        """The lines of env.log for one Happier session (one line for each start of the backend)."""
        log = machine.succeed("cat /tmp/dispatch/env.log || true")
        return [l for l in log.splitlines() if f"session={sid} " in l]

    def wait_start(sid, n=1, timeout=90):
        for _ in range(timeout):
            s = starts(sid)
            if len(s) >= n:
                return s
            time.sleep(1)
        print(machine.execute("cat /tmp/dispatch/env.log; tail -80 /tmp/daemon.log")[1])
        raise Exception(f"the backend of session {sid} did not start {n} time(s)")

    def field(line, name):
        m = re.search(name + r"=(\S+)", line)
        return m.group(1) if m else ""

    def pid_of(line):
        return field(line, "pid")

    def trace_of(pid):
        t = machine.succeed("cat /tmp/dispatch/trace || true")
        return [l.split(" ", 1)[1] for l in t.splitlines() if l.startswith(pid + " ")]

    def wait_trace(pid, pattern, timeout=90):
        for _ in range(timeout):
            if any(re.search(pattern, l) for l in trace_of(pid)):
                return trace_of(pid)
            time.sleep(1)
        print("trace of", pid, trace_of(pid))
        print(machine.execute("tail -80 /tmp/daemon.log")[1])
        raise Exception(f"no {pattern!r} in the trace of {pid}")

    def prompts(pid):
        return [l for l in trace_of(pid) if l.startswith("session/prompt")]

    def wait_prompts(pid, n, timeout=90):
        for _ in range(timeout):
            if len(prompts(pid)) >= n:
                return True
            time.sleep(1)
        return False

    def wait_turn(ref, timeout=90):
        t0 = time.time()
        rc, out = sh(f"happier session wait {ref} --timeout {timeout}", timeout + 30)
        return rc, out, time.time() - t0

    machine.wait_for_unit("happier-server")
    try:
        machine.wait_until_succeeds("curl -sf http://127.0.0.1:3005/health", timeout=120)
    finally:
        print(machine.execute("journalctl -u happier-server --no-pager | tail -40")[1])
    machine.succeed("mkdir -p /tmp/w /tmp/dispatch/claude && chown -R alice /tmp/w /tmp/dispatch")

    with subtest("account, settings (backend roletest) and daemon"):
        print(sh("env DIST=${dist} SECRET_VALUE=${secretValue} BACKENDS_JSON=\"$(cat /etc/happier-dispatch/backends.json)\" node ${./happier-secrets/setup.mjs}")[1])
        machine.succeed("su - alice -c '${exports} nohup happier daemon start-sync > /tmp/daemon.log 2>&1 &'")
        machine.wait_until_succeeds("su - alice -c '${exports} happier auth status --json' | grep -q '\"daemonRunning\": *true'", timeout=120)

    with subtest("Q1: a fixed variable of the backend entry reaches the backend"):
        a = create("--title a --tag a1 --prompt \"echo first\"")
        la = wait_start(a)[0]
        print(f"RESULT Q1: start line of session a: {la}")
        print(f"RESULT Q1: role={field(la, 'role')} (entry: literal implementer); saved secret {'reaches' if field(la, 'secret') == '${expected}' else 'MISSING'}")
        assert field(la, "role") == "implementer", "the literal variable of the backend entry did not reach the backend"
        assert field(la, "secret") == "${expected}", "the saved secret did not reach a session that the CLI started"
        pa = pid_of(la)
        wait_trace(pa, r"^session/prompt ")
        rc, out, dt = wait_turn(a)
        print(f"RESULT Q8: session wait after the first prompt: rc={rc} after {dt:.1f} s\n{out}")

    with subtest("Q2: the ID of a backend entry from the CLI"):
        rc, out = sh(f"happier session actions execute {a} agents.backends.list --input-json \"{{\\\"includeDisabled\\\":true,\\\"limit\\\":50}}\" --json")
        print(f"agents.backends.list: rc={rc}\n{out}")
        print(f"RESULT Q2: 'happier session actions execute <session> agents.backends.list' rc={rc}; roletest in output: {'acpBackend:roletest' in out or 'roletest' in out}")
        rc2, out2 = sh("happier session actions list --json")
        print(f"actions list: rc={rc2}; backend actions: {[l.strip() for l in out2.splitlines() if 'backend' in l.lower()][:20]}")

    with subtest("Q3: --env of session create, and its precedence over the backend entry"):
        b = create("--title b --tag b1 --env HAPPIEST_FUNNEL_ROLE=verifier --env HAPPIEST_FUNNEL_STARTER=dispatcher --prompt \"echo b\"")
        lb = wait_start(b)[0]
        print(f"RESULT Q3: start line of session b: {lb}")
        print(f"RESULT Q3: --env HAPPIEST_FUNNEL_STARTER (not in the entry) -> starter={field(lb, 'starter')}")
        print(f"RESULT Q3: --env HAPPIEST_FUNNEL_ROLE=verifier against the entry (implementer) -> role={field(lb, 'role')}")
        assert field(lb, "starter") == "dispatcher", "--env does not reach the backend (plan 06 relies on it for HAPPIEST_FUNNEL_STARTER)"
        wait_turn(b)

    with subtest("Q6 and Q4: send to a session whose turn ended, by ID and by tag"):
        machine.succeed(f"su - alice -c '${exports} timeout 120 happier session send {a} \"echo second\"'")
        ok = wait_prompts(pa, 2)
        wait_turn(a)
        print(f"RESULT Q6: send by ID to the idle session a: the same backend process {pa} got the prompt: {ok}; prompts: {len(prompts(pa))}")
        assert ok, "send to an idle session did not reach the backend"
        rc, out = sh("happier session send a1 \"echo third\"")
        print(f"send by tag a1: rc={rc}\n{out}")
        wait_prompts(pa, 3)
        prompts_a = prompts(pa)
        print(f"RESULT Q4: send by tag: rc={rc}; prompts of a now: {len(prompts_a)}")
        rc, out, dt = wait_turn("a1")
        print(f"RESULT Q4: session wait by tag: rc={rc} after {dt:.1f} s")
        assert len(prompts_a) >= 3, "send to an idle session did not reach the backend (by ID and by tag)"
        c = create("--title c --tag a1 --prompt \"echo c\"")
        wait_start(c)
        wait_turn(c)
        rc, out = sh("happier session send a1 \"echo which\"")
        print(f"RESULT Q4: second session with the same tag a1: created ({c}); send a1 then: rc={rc}\n{out}")
        time.sleep(8)
        pc = pid_of(starts(c)[0])
        print(f"RESULT Q4: after 'send a1': prompts of a={len([l for l in trace_of(pa) if l.startswith('session/prompt')])}, of c={len([l for l in trace_of(pc) if l.startswith('session/prompt')])}")
        print(machine.execute("su - alice -c '${exports} happier session list --json' | head -c 3000")[1])

    with subtest("Q5: --permission-mode yolo approves a permission request; the default mode waits"):
        p = create("--title p --tag p1 --permission-mode yolo --prompt permit")
        pp = pid_of(wait_start(p)[0])
        tp = wait_trace(pp, r"^permit ", 90)
        print(f"RESULT Q5: yolo: {[l for l in tp if l.startswith('permit') or l.startswith('response')]}")
        assert any(l == "permit PERMIT allow" for l in tp), "yolo did not approve the permission request"
        q = create("--title q --tag q1 --prompt permit")
        pq = pid_of(wait_start(q)[0])
        tq = wait_trace(pq, r"^permit ", 90)
        print(f"RESULT Q5: default mode: {[l for l in tq if l.startswith('permit') or l.startswith('response')]}")

    def wait_restart(sid, n, timeout=90):
        for _ in range(timeout):
            st = starts(sid)
            if len(st) >= n:
                return st[n - 1]
            time.sleep(1)
        return None

    def q7_report(label, sid, line):
        if not line:
            print(f"RESULT Q7: {label}: the backend did NOT start again; env.log of the session: {starts(sid)}")
            return False
        pn = pid_of(line)
        wait_prompts(pn, 1, 60)
        print(f"RESULT Q7: {label}: the backend started again ({line}); ACP methods of the new process: {trace_of(pn)}")
        return True

    with subtest("Q7: a stopped backend, then send; then resume"):
        print(f"trace of a before the stop: {trace_of(pa)}")
        machine.succeed(f"kill {pa}")
        time.sleep(5)
        print(f"status after the kill: {sh(f'happier session status {a} --json')}")
        rc, out = sh(f"happier session send {a} \"echo after-stop\"")
        print(f"send after the stop: rc={rc}\n{out}")
        q7_report("send only", a, wait_restart(a, 2, 60))
        print(f"status before resume: {sh(f'happier session status {a} --json')}")
        rc, out = sh(f"happier resume {a} --background", 120)
        print(f"resume --background: rc={rc}\n{out}")
        ok = q7_report("after 'happier resume --background'", a, wait_restart(a, 2, 90))
        if not ok:
            rc, out = sh(f"happier session stop {a} 2>&1")
            print(f"session stop: rc={rc}\n{out}")
            time.sleep(5)
            print(f"status after the stop: {sh(f'happier session status {a} --json')}")
            rc, out = sh(f"happier session send {a} \"echo after-session-stop\" 2>&1")
            print(f"send to the stopped session: rc={rc}\n{out}")
            ok = q7_report("after 'session stop', then send", a, wait_restart(a, 2, 90))
        if not ok:
            rc, out = sh(f"happier resume {a} --background 2>&1", 120)
            print(f"resume --background after stop: rc={rc}\n{out}")
            ok = q7_report("after 'session stop' and 'resume --background'", a, wait_restart(a, 2, 90))
        if ok:
            line = starts(a)[-1]
            pn = pid_of(line)
            print(f"RESULT Q7: the queued message after the stop reached the new backend: {len(prompts(pn)) >= 1}; session/load seen: {any(l.startswith('session/load') for l in trace_of(pn))}")
            rc, out = sh(f"happier session send {a} \"echo after-resume\"")
            wait_prompts(pn, 2, 60)
            print(f"RESULT Q7: send after the resume: rc={rc}; prompts of the new process: {len(prompts(pn))}")
        print(machine.execute("ls -t /home/alice/.happier/logs/* 2>/dev/null | head -4 | xargs -r tail -n 60 | cut -c1-400")[1])

    with subtest("Q7b: the clean sequence for the dispatcher: backend gone, session stop, then send twice"):
        d = create("--title d --tag d1 --prompt \"echo d1\"")
        pd = pid_of(wait_start(d)[0])
        wait_turn(d)
        machine.succeed(f"kill {pd}")
        time.sleep(3)
        rc, out = sh(f"happier session stop {d} 2>&1")
        print(f"stop d: rc={rc}\n{out}")
        time.sleep(3)
        rc, out = sh(f"happier session send {d} \"echo d2\" 2>&1")
        print(f"send d2: rc={rc}\n{out}")
        line = wait_restart(d, 2, 90)
        if not line:
            print(f"RESULT Q7b: the backend did NOT start again; env.log: {starts(d)}")
        else:
            pn = pid_of(line)
            got1 = wait_prompts(pn, 1, 60)
            wait_turn(d)
            rc, out = sh(f"happier session send {d} \"echo d3\" 2>&1")
            got2 = wait_prompts(pn, 2, 60)
            print(f"RESULT Q7b: restart {line}; methods {trace_of(pn)}; first send arrived: {got1}; second send arrived: {got2}")
            assert got1 and got2, "the clean sequence (stop, then send) did not deliver both messages"

    with subtest("Q9: notify"):
        rc, out = sh("happier notify -t T -p P")
        print(f"RESULT Q9: happier notify -t T -p P: rc={rc}\n{out}")

    with subtest("diagnostics"):
        print(machine.succeed("cat /tmp/dispatch/env.log"))
        print(machine.succeed("cat /tmp/dispatch/trace"))
  '';
}
