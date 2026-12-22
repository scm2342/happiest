# VM test for step F4 (plan 04, phase 3; plan 06 "Hooks: no \"please continue\""): the hooks of the work funnel in
# the managed settings of Claude Code (nix/claude-managed.nix), happiest-funnel-hook, happiest-proxy and the service
# happiest-funnel. The real adapter and the real Claude Code run; fake-anthropic --scripted takes the place of the
# model, behind happiest-proxy (as in a session pod). There is no cluster: a small script registers each session at
# the proxy as the launcher does (with a ticket of the dispatcher for a worker role), and acp-smoke speaks ACP as the
# Happier daemon does, with the MCP server "funnel" and the session token, as the launcher adds it. The Accept lines
# of F4 print a line "RESULT ...".
{
  pkgs,
  happiest,
  claudeAgentAcp,
  claudeManaged,
}:
let
  # register SOCKET KEY ID PROJECT TICKET OUT: one registration (the first line of the launcher); the reply goes to
  # OUT; the registration stays while the script runs.
  register = pkgs.writeText "register.py" ''
    import json, socket, sys
    sock, key, sid, project, ticket, out = sys.argv[1:7]
    s = socket.socket(socket.AF_UNIX)
    s.connect(sock)
    s.sendall((json.dumps({"key": key, "id": sid, "pod": "pod-" + key, "project": project, "ticket": ticket}) + "\n").encode())
    line = s.makefile().readline()
    with open(out, "w") as f:
        f.write(line)
    s.recv(1)
  '';
  # A proxy that takes the connection and never answers (the hook ends at its own limit).
  silent = pkgs.writeText "silent.py" ''
    import socket, time
    s = socket.socket()
    s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    s.bind(("127.0.0.1", 7009))
    s.listen(16)
    conns = []
    while True:
        c, _ = s.accept()
        conns.append(c)
  '';
  # The workers run without a person (question 70): no permission request.
  userSettings = pkgs.writeText "settings.json" (builtins.toJSON { permissions.defaultMode = "bypassPermissions"; });
  fn = "${happiest}/bin/happiest-funnel --socket /tmp/fh/local.sock --project p";
  # The local operation dispatch_view, as the dispatcher sends it.
  viewRequest = pkgs.writeText "view-request.json" (
    builtins.toJSON {
      tool = "dispatch_view";
      project = "p";
      user = "alice";
    }
  );
  base = pkgs.lib.concatStringsSep " " [
    "HOME=/home/alice"
    "HAPPIEST_USER=alice"
    "DISABLE_AUTOUPDATER=1"
    "DISABLE_TELEMETRY=1"
    "DISABLE_ERROR_REPORTING=1"
    "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1"
    # The fake model calls the tools of the funnel only when the request offers them.
    "ENABLE_TOOL_SEARCH=false"
  ];
in
pkgs.testers.runNixOSTest {
  name = "funnel-hooks";
  nodes.machine = {
    virtualisation = {
      memorySize = 3072;
      cores = 2;
      diskSize = 4096;
    };
    users.users.alice = {
      isNormalUser = true;
      uid = 1000;
    };
    environment.systemPackages = [
      happiest
      claudeAgentAcp
      pkgs.python3
      pkgs.jq
      pkgs.curl
      pkgs.git
    ];
    # As in the session image: the managed settings, and the hook program at /bin.
    environment.etc."claude-code/managed-settings.json".source =
      "${claudeManaged}/etc/claude-code/managed-settings.json";
    systemd.tmpfiles.rules = [ "L+ /bin/happiest-funnel-hook - - - - ${happiest}/bin/happiest-funnel-hook" ];
  };
  testScript = ''
    import json, re, time

    def sh(cmd, timeout=300):
        return machine.execute(f"su - alice -c '${base} timeout {timeout} {cmd}'")

    def ok(cmd, timeout=300):
        rc, out = sh(cmd, timeout)
        assert rc == 0, f"{cmd}: rc={rc}\n{out}"
        return out

    def bg(cmd, log):
        machine.succeed(f"su - alice -c '${base} nohup {cmd} > {log} 2>&1 &'")

    def diag():
        for f in ["serve.log", "proxy.log", "fake.log"]:
            print(f"== {f}\n" + machine.succeed(f"tail -c 4000 /tmp/fh/{f} 2>/dev/null || true"))

    def check(cond, msg=""):
        if not cond:
            diag()
            raise AssertionError(msg)

    def task(title):
        t = json.loads(ok(f"${fn} --json create task --title {title} --role implementer --accept ok"))
        ok(f"${fn} mark-ready {t['id']}")
        return t["id"]

    def tasks():
        return {t["id"]: t for t in json.loads(ok("${fn} --json list --type task")).get("tasks", [])}

    def text_of(r):
        for m in reversed(r.get("messages") or []):
            if m.get("role") != "user":
                continue
            c = m.get("content")
            if isinstance(c, str):
                return c
            parts = []
            for b in c or []:
                if b.get("type") == "text":
                    parts.append(b.get("text", ""))
                elif b.get("type") == "tool_result":
                    parts.append("[tool_result] " + json.dumps(b.get("content"))[:160])
            return " | ".join(parts)
        return ""

    def contains(r, word):
        return word in json.dumps(r.get("messages")) or word in json.dumps(r.get("system"))

    def session(name, ticket, project="p", proxy_hooks="http://127.0.0.1:7001"):
        """Registers a session, runs one prompt, gives the summary and the main model requests."""
        machine.succeed(f"rm -rf /tmp/fh/sc/{name} && mkdir -p /tmp/fh/sc/{name}/config /tmp/fh/sc/{name}/work"
                        f" && cp ${userSettings} /tmp/fh/sc/{name}/config/settings.json && chown -R alice /tmp/fh/sc/{name}"
                        f" && chmod -R u+w /tmp/fh/sc/{name}")
        proj, tick = project or '""', ticket or '""'
        bg(f"python3 ${register} /tmp/fh/proxy.sock k-{name} S-{name} {proj} {tick} /tmp/fh/sc/{name}/reg.json",
           f"/tmp/fh/sc/{name}/reg.log")
        machine.wait_until_succeeds(f"test -s /tmp/fh/sc/{name}/reg.json", timeout=30)
        reg = json.loads(machine.succeed(f"cat /tmp/fh/sc/{name}/reg.json"))
        tok = reg["token"]
        print(f"== session {name}: role {reg.get('role')!r}")
        before = len(machine.succeed("cat /tmp/fh/req.jsonl").splitlines())
        env = (f"ANTHROPIC_BASE_URL=http://127.0.0.1:7001/model CLAUDE_CODE_OAUTH_TOKEN={tok} HAPPIEST_SESSION_TOKEN={tok}"
               f" HAPPIEST_PROXY_URL={proxy_hooks} CLAUDE_CONFIG_DIR=/tmp/fh/sc/{name}/config")
        mcp = f"--mcp-http funnel=http://127.0.0.1:7001/funnel/mcp --mcp-header X-Happiest-Session:{tok}" if reg.get("role") else ""
        start = time.time()
        rc, out = sh(f"env {env} acp-smoke --cwd /tmp/fh/sc/{name}/work --allow --timeout 280s --prompt PLAIN {mcp}"
                     f" -- claude-agent-acp 2>/tmp/fh/sc-{name}.err", timeout=300)
        took = time.time() - start
        try:
            summary = json.loads(out)
        except Exception:
            summary = {"raw": out[-2000:]}
        reqs = [json.loads(l) for l in machine.succeed("cat /tmp/fh/req.jsonl").splitlines()[before:]]
        mains = [r for r in reqs if r["path"].endswith("/v1/messages") and r.get("method") == "POST" and r.get("tools")]
        print(f"== {name}: exit {rc} after {took:.0f} s, stopReasons {summary.get('stopReasons')}, replies {summary.get('replies')},"
              f" error {summary.get('error')}")
        for r in mains:
            funnel_tools = [t for t in r.get("tools", []) if t.startswith("mcp__funnel__")]
            print(f"  request {r['n']} funnel tools {len(funnel_tools)} reply={r.get('reply')!r} tool={r.get('replyTool')!r}"
                  f" last_user={text_of(r)[:300]!r}")
        err = machine.succeed(f"tail -c 1500 /tmp/fh/sc-{name}.err || true")
        if err.strip():
            print(f"  stderr of the agent (tail): {err}")
        return reg, summary, mains, took

    def metric(route, result):
        out = machine.succeed("curl -s http://127.0.0.1:7005/metrics")
        m = re.search(r'happiest_funnel_requests_total\{[^}]*result="' + result + r'"[^}]*route="' + route + r'"[^}]*\} (\d+)', out) or \
            re.search(r'happiest_funnel_requests_total\{[^}]*route="' + route + r'"[^}]*result="' + result + r'"[^}]*\} (\d+)', out)
        return int(m.group(1)) if m else 0

    machine.wait_for_unit("multi-user.target")
    machine.succeed("mkdir -p /tmp/fh/state && echo sk-ant-oat01-fake > /tmp/fh/token && touch /tmp/fh/req.jsonl && chown -R alice /tmp/fh")
    print(machine.succeed("ls -la /bin/happiest-funnel-hook /etc/claude-code/ && cat /etc/claude-code/managed-settings.json"))

    with subtest("the model, the service and the proxy"):
        bg("fake-anthropic --listen 127.0.0.1:48001 --scripted --record /tmp/fh/req.jsonl", "/tmp/fh/fake.log")
        bg("happiest-funnel --state /tmp/fh/state serve --session-socket /tmp/fh/funnel.sock --local-socket /tmp/fh/local.sock",
           "/tmp/fh/serve.log")
        machine.wait_until_succeeds("test -S /tmp/fh/local.sock", timeout=60)
        ok("happiest-funnel --socket /tmp/fh/local.sock init p --owner alice")
        # The first subtest gives one session two tasks: no limit for the implementer (the default is 1).
        ok("${fn} config set roles.implementer.tasks_per_session 0")
        bg("happiest-proxy --listen 127.0.0.1:7001 --socket /tmp/fh/proxy.sock --reap-interval 0 --claude-token-file /tmp/fh/token"
           " --model-upstream http://127.0.0.1:48001 --funnel-socket /tmp/fh/funnel.sock --metrics-listen 127.0.0.1:7005",
           "/tmp/fh/proxy.log")
        machine.wait_until_succeeds("curl -sf http://127.0.0.1:7001/healthz", timeout=60)
        bg("python3 ${silent}", "/tmp/fh/silent.log")

    with subtest("F4: a session does two tasks in sequence without a message"):
        t1, t2 = task("first"), task("second")
        ticket = ok("${fn} ticket implementer").strip()
        reg, summary, mains, _ = session("impl", ticket)
        ts = tasks()
        states = {i: (ts[i]["state"], ts[i].get("submitted_by")) for i in (t1, t2)}
        ready_reason = [r["n"] for r in mains if "call next_item" in text_of(r) and "Stop hook" in text_of(r)]
        held_reason = [r["n"] for r in mains if "You hold " + t2 in text_of(r)]
        ctx = any(contains(r, "Your role: implementer") for r in mains)
        print(f"RESULT F4-two-tasks: one prompt; {states}; Stop reasons 'call next_item' in {ready_reason},"
              f" 'You hold {t2}' in {held_reason}; SessionStart context reached the model: {ctx};"
              f" stopReasons {summary.get('stopReasons')}")
        check(reg.get("role") == "implementer", reg)
        check(states[t1] == ("review", "S-impl") and states[t2] == ("review", "S-impl"), states)
        check(ready_reason and held_reason and ctx)
        check(summary.get("stopReasons") == ["end_turn"], summary)

    with subtest("F4: a session without a role stops as today"):
        t3 = task("third")
        hooks_before = metric("hook", "no_role")
        reg, summary, mains, _ = session("plain", "", project="")
        n = metric("hook", "no_role") - hooks_before
        print(f"RESULT F4-no-role: role {reg.get('role')!r}; main requests {len(mains)}; hook calls without a role {n};"
              f" {t3} is {tasks()[t3]['state']}; stopReasons {summary.get('stopReasons')}")
        # SessionStart, UserPromptSubmit and Stop.
        check(not reg.get("role") and len(mains) == 1 and n >= 3, (reg, len(mains), n))
        check(tasks()[t3]["state"] == "ready" and summary.get("stopReasons") == ["end_turn"])

    with subtest("a session of the user (the role inbox) is idle after its turn: the hooks Stop and UserPromptSubmit"):
        def idle_of(sid):
            out = ok("curl -s --unix-socket /tmp/fh/local.sock -H Content-Type:application/json"
                     " -d @${viewRequest} http://happiest-funnel/op")
            view = json.loads(out)["result"]
            return [sv.get("idle_since") for sv in view.get("sessions", []) if sv["id"] == sid]
        prompts_before = metric("hook", "ok")
        reg, summary, mains, _ = session("inbox", "")
        idle = idle_of("S-inbox")
        n = metric("hook", "ok") - prompts_before
        print(f"RESULT inbox-idle: role {reg.get('role')!r}; hook calls {n}; idle_since {idle}; main requests {len(mains)};"
              f" stopReasons {summary.get('stopReasons')}")
        check(reg.get("role") == "inbox" and summary.get("stopReasons") == ["end_turn"], (reg, summary))
        # SessionStart, UserPromptSubmit and Stop of the one turn.
        check(n >= 3, n)
        check(len(idle) == 1 and idle[0], idle)

    with subtest("F4: the session stops when the proxy does not answer the hooks"):
        ticket = ok("${fn} ticket implementer").strip()
        reg, summary, mains, took = session("silent", ticket, proxy_hooks="http://127.0.0.1:7009")
        print(f"RESULT F4-no-answer: role {reg.get('role')!r}; main requests {len(mains)}; {t3} is {tasks()[t3]['state']};"
              f" {took:.0f} s; stopReasons {summary.get('stopReasons')}")
        check(reg.get("role") == "implementer" and len(mains) == 1, (reg, len(mains)))
        check(tasks()[t3]["state"] == "ready" and summary.get("stopReasons") == ["end_turn"])

    print(machine.succeed("curl -s http://127.0.0.1:7005/metrics | grep happiest_funnel || true"))
    diag()
  '';
}
