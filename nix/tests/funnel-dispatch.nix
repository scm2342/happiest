# VM test (step F3, plan 04 phase 3; plan 06 "The dispatcher"): the dispatcher of the work funnel with a real
# Happier server (light flavor) and daemon in the VM, the service happiest-funnel, and the one backend entry
# `happiest` (question 80). There is no proxy and no cluster: the backend command registers its session at the
# service as happiest-proxy would do (the role from /sessions/bind with the ticket of the dispatcher, then the events
# "registered" and "gone"), and runs the stub agent. The stub agent runs a worker
# script for each prompt (STUB_AGENT_ON_PROMPT): the worker calls the tools of the funnel on the session socket with
# the headers that the proxy would set. The Accept lines of F3 print a line "RESULT ...".
{
  pkgs,
  happier,
  happierServer,
  happiest,
}:
let
  dist = "${happier}/lib/node_modules/@happier-dev/cli/dist";
  curl = "${pkgs.curl}/bin/curl";
  jq = "${pkgs.jq}/bin/jq";
  sock = "/tmp/fn/funnel.sock";
  # The worker of a session: one run for each prompt. It follows the answers of the tools (the next task).
  worker = pkgs.writeShellScript "funnel-worker" ''
    SID=$HAPPIER_SESSION_ID
    ROLE=$HAPPIEST_FUNNEL_ROLE
    text=$(cat)
    log() { echo "$SID $ROLE $*" >> /tmp/fn/worker.log; }
    mcp() {
      ${curl} -s --unix-socket ${sock} -X POST http://funnel/mcp -H 'Content-Type: application/json' \
        -H "X-Happiest-User: alice" -H "X-Happiest-Session-Id: $SID" -H "X-Happiest-Role: $ROLE" \
        -H "X-Happiest-Project: p" \
        -d "$(${jq} -cn --arg n "$1" --argjson a "$2" '{jsonrpc:"2.0",id:1,method:"tools/call",params:{name:$n,arguments:$a}}')" \
        | ${jq} -r '.result.content[0].text'
    }
    next_of() { ${jq} -r '.next.task.id // empty' <<<"$1" 2>/dev/null; }
    if [ "$ROLE" = inbox ]; then # a session that the user started: it lists the items with a tool of its role
      out=$(mcp list_items '{"type":"task"}')
      if ${jq} -e '.tasks' <<<"$out" >/dev/null 2>&1; then log "inbox listed"; else log "inbox refused $out"; fi
      echo inbox
      exit 0
    fi
    work() { # $1 task, $2 title: prints the answer of the last tool (it has the next task)
      case "$2" in
        ask*)
          if [ ! -e "/tmp/fn/asked-$1" ]; then
            touch "/tmp/fn/asked-$1"
            log asked "$1"
            mcp ask "{\"item\":\"$1\",\"question\":\"which way for $1?\",\"options\":[\"a\",\"b\"],\"guess\":\"a\",\"blocking\":true}"
            return
          fi ;;
        die*)
          if [ ! -e "/tmp/fn/died-$1" ]; then
            touch "/tmp/fn/died-$1"
            log dying "$1"
            kill -TERM "$PPID"
            sleep 60
            exit 0
          fi ;;
      esac
      log submitted "$1"
      mcp submit "{\"task\":\"$1\",\"branch\":\"happiest/$1\",\"commit\":\"c0ffee''${1#T-}\",\"tests\":\"ok\"}"
    }
    if [ "$ROLE" = verifier ]; then
      ans=$(mcp next_item '{}')
      while id=$(next_of "$ans"); [ -n "$id" ]; do
        state=$(${jq} -r '.next.task.state' <<<"$ans")
        if [ "$state" = review ]; then
          commit=$(${jq} -r '.next.task.submitted_commit' <<<"$ans")
          mcp approve "{\"task\":\"$id\",\"commit\":\"$commit\"}" >/dev/null
          log approved "$id"
        fi
        ans=$(mcp integrated "{\"task\":\"$id\",\"commit\":\"1e7''${id#T-}\"}")
        log integrated "$id"
      done
      echo verified
      exit 0
    fi
    ans=""
    if [[ $text =~ Continue\ with\ your\ task\ (T-[0-9]+) ]]; then
      t=''${BASH_REMATCH[1]}
      mcp heartbeat "{\"task\":\"$t\"}" >/dev/null
      log resumed "$t"
      ans=$(work "$t" "$(mcp get_item "{\"id\":\"$t\"}" | ${jq} -r .title)")
    else
      ans=$(mcp next_item '{}')
    fi
    while id=$(next_of "$ans"); [ -n "$id" ]; do
      mcp heartbeat "{\"task\":\"$id\"}" >/dev/null
      log claimed "$id"
      ans=$(work "$id" "$(${jq} -r '.next.task.title' <<<"$ans")")
    done
    log idle
    echo idle
  '';
  # The backend command of the one entry `happiest`: it gets the role of the session from the service with the ticket
  # (as happiest-proxy: /sessions/bind), registers the session, runs the stub agent, and reports the end of the
  # session. The role spec ends at once without a call: a failed start.
  backend = pkgs.writeShellScript "funnel-backend" ''
    SID=$HAPPIER_SESSION_ID
    TICKET=''${HAPPIEST_FUNNEL_TICKET:-}
    post() { ${curl} -s --unix-socket ${sock} -X POST "http://funnel$1" -H 'Content-Type: application/json' -d "$2" >/dev/null; }
    ROLE=""
    if [ -n "$SID" ]; then
      ROLE=$(${curl} -s --unix-socket ${sock} -X POST http://funnel/sessions/bind -H 'Content-Type: application/json' \
        -H 'X-Happiest-User: alice' \
        -d "$(${jq} -cn --arg s "$SID" --arg t "$TICKET" '{session:$s,project:"p",ticket:$t}')" | ${jq} -r '.role // empty')
    fi
    export HAPPIEST_FUNNEL_ROLE=$ROLE
    echo "pid=$$ session=''${SID:-NONE} role=''${ROLE:-none} ticket=$([ -n "$TICKET" ] && echo yes || echo none)" >> /tmp/fn/env.log
    [ -n "$SID" ] && post /sessions/registered "{\"session\":\"$SID\",\"role\":\"$ROLE\",\"project\":\"p\"}"
    if [ "$ROLE" = spec ] && [ -n "$SID" ]; then
      sleep 2
      post /sessions/gone "{\"session\":\"$SID\"}"
      exit 1
    fi
    export STUB_AGENT_ON_PROMPT=${worker} STUB_AGENT_TRACE=/tmp/fn/trace CLAUDE_CONFIG_DIR=/tmp/fn/claude
    ${happiest}/bin/stub-agent "$@" <&0 &
    child=$!
    trap 'kill $child 2>/dev/null' TERM INT
    wait $child
    wait $child
    [ -n "$SID" ] && post /sessions/gone "{\"session\":\"$SID\"}"
    exit 0
  '';
  # The one backend entry `happiest` (question 80). It sets no role and no ticket: the dispatcher gives the ticket with
  # `--env`, and a variable of the entry would win over it (spike F0-3).
  backends = builtins.toJSON [
    {
      id = "happiest";
      name = "happiest";
      title = "happiest";
      command = "${backend}";
      capabilities.supportsLoadSession = true;
      env = { };
    }
  ];
  # The Happier CLI of the dispatcher, with a log of each call.
  happierLogged = pkgs.writeShellScript "happier-logged" ''
    echo "$*" >> /tmp/fn/happier.log
    exec ${happier}/bin/happier "$@"
  '';
  env = {
    HAPPIER_SERVER_URL = "http://127.0.0.1:3005";
    HAPPIER_HOME_DIR = "/home/alice/.happier";
    HAPPIER_FEATURE_BUG_REPORTS__ENABLED = "0";
    HAPPIEST_USER = "alice";
  };
  exports = pkgs.lib.concatStringsSep " " (pkgs.lib.mapAttrsToList (k: v: "${k}=${v}") env);
  fn = "${happiest}/bin/happiest-funnel --socket /tmp/fn/local.sock --project p";
in
pkgs.testers.runNixOSTest {
  name = "funnel-dispatch";
  nodes.machine = {
    virtualisation = {
      memorySize = 3072;
      cores = 2;
      diskSize = 4096;
    };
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
      pkgs.jq
      pkgs.git
    ];
    environment.etc."funnel-dispatch/backends.json".text = backends;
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
        return machine.execute(f"su - alice -c '${exports} timeout {timeout} {cmd}'")

    def ok(cmd, timeout=180):
        rc, out = sh(cmd, timeout)
        assert rc == 0, f"{cmd}: rc={rc}\n{out}"
        return out

    def bg(cmd, log):
        machine.succeed(f"su - alice -c '${exports} nohup {cmd} > {log} 2>&1 &'")

    def flog(name):
        return machine.succeed(f"cat /tmp/fn/{name} 2>/dev/null || true")

    def wait_log(name, pattern, timeout=180):
        for _ in range(timeout):
            if re.search(pattern, flog(name), re.M):
                return flog(name)
            time.sleep(1)
        diag()
        raise Exception(f"no {pattern!r} in {name}")

    def diag():
        for n in ["worker.log", "env.log", "happier.log", "dispatch.log", "serve.log", "trace"]:
            print(f"== {n}\n" + flog(n)[-4000:])
        print(machine.execute("tail -60 /tmp/fn/daemon.log")[1])

    def check(cond, msg=""):
        if not cond:
            diag()
            raise AssertionError(msg)

    def task(title, role="implementer"):
        t = json.loads(ok(f"${fn} --json create task --title {title} --role {role} --accept ok"))
        ok(f"${fn} mark-ready {t['id']}")
        return t["id"]

    def sessions_of(pattern):
        return sorted(set(re.findall(r"^(\S+) \S+ " + pattern, flog("worker.log"), re.M)))

    def creates(role):
        return len(re.findall(r"^session create --backend acpBackend:happiest --path \S+ --tag funnel-p-" + role + r" ",
                              flog("happier.log"), re.M))

    machine.wait_for_unit("happier-server")
    machine.wait_until_succeeds("curl -sf http://127.0.0.1:3005/health", timeout=120)
    machine.succeed("mkdir -p /tmp/fn/claude /tmp/fn/state /tmp/ws/p && chown -R alice /tmp/fn /tmp/ws")

    with subtest("Happier, the service, the project and the dispatcher"):
        print(ok("env DIST=${dist} SECRET_VALUE=unused BACKENDS_JSON=\"$(cat /etc/funnel-dispatch/backends.json)\" node ${./happier-secrets/setup.mjs}"))
        bg("happier daemon start-sync", "/tmp/fn/daemon.log")
        machine.wait_until_succeeds("su - alice -c '${exports} happier auth status --json' | grep -q '\"daemonRunning\": *true'", timeout=120)
        bg("${happiest}/bin/happiest-funnel --state /tmp/fn/state serve --session-socket ${sock} --local-socket /tmp/fn/local.sock", "/tmp/fn/serve.log")
        machine.wait_until_succeeds("test -S /tmp/fn/local.sock", timeout=60)
        ok("${happiest}/bin/happiest-funnel --socket /tmp/fn/local.sock init p --owner alice")
        # The subtests give one session more than one task: no limit for the implementer (the default is 1).
        ok("${happiest}/bin/happiest-funnel --socket /tmp/fn/local.sock --project p config set roles.implementer.tasks_per_session 0")
        bg("${happiest}/bin/happiest-funnel --socket /tmp/fn/local.sock dispatch --happier ${happierLogged} --workspaces /tmp/ws --finish-grace 0s", "/tmp/fn/dispatch.log")

    with subtest("a task that becomes ready starts a session without the user"):
        t1 = task("plain-one")
        out = wait_log("worker.log", r" implementer submitted " + t1 + "$")
        wait_log("worker.log", r" verifier integrated " + t1 + "$")
        impl = sessions_of("claimed " + t1)
        envs = flog("env.log")
        print(f"RESULT F3-start: the dispatcher started {impl} for {t1}; a verifier integrated it; env: {envs.strip()}")
        check(len(impl) == 1 and "role=implementer ticket=yes" in envs)
        check("--env HAPPIEST_FUNNEL_TICKET=" in flog("happier.log"), "the dispatcher gives a ticket")
        check("--permission-mode yolo" in flog("happier.log"))
        impl = impl[0]

    with subtest("a parked task continues without the user"):
        t2 = task("ask-two")
        t3 = task("plain-three")
        wait_log("worker.log", r" asked " + t2 + "$")
        wait_log("worker.log", r" submitted " + t3 + "$")
        wait_log("happier.log", r"^notify -t happiest: question ")
        qs = json.loads(ok("${fn} --json list --type question --state open"))
        qid = [q for q in qs.get("questions", []) if q.get("item") == t2][0]["id"]
        ok(f"${fn} answer {qid} b")
        wait_log("worker.log", r" submitted " + t2 + "$")
        again = sessions_of("submitted " + t2)
        print(f"RESULT F3-parked: {t2} parked on {qid}, the session took {t3}; after the answer {again} did {t2}")
        check(again == [impl], f"the task went to {again}, not to the session that had it ({impl})")
        check(len(re.findall("^notify -t happiest: question " + qid, flog("happier.log"), re.M)) == 1)

    with subtest("a session whose backend ends while it holds a task is stopped and woken (session/load)"):
        t4 = task("die-four")
        wait_log("worker.log", r" dying " + t4 + "$")
        wait_log("happier.log", r"^session stop " + impl + "$")
        wait_log("worker.log", r" resumed " + t4 + "$")
        wait_log("worker.log", r" submitted " + t4 + "$")
        hl = flog("happier.log")
        i_stop = hl.index("session stop " + impl)
        i_send = hl.index("session send " + impl, i_stop)
        print(f"RESULT F3-wake: stop then send for {impl}: {i_stop < i_send}; session/load in the trace: {'session/load' in flog('trace')}")
        check(i_stop < i_send and "session/load" in flog("trace"))

    with subtest("an idle session whose backend ended is woken by a later task (session/load)"):
        line = [l for l in flog("env.log").splitlines() if f"session={impl} " in l][-1]
        m = re.search(r"pid=(\d+)", line)
        if m is None:
            diag()
            raise AssertionError(line)
        pid = m.group(1)
        loads = flog("trace").count("session/load")
        stops = flog("happier.log").count("session stop " + impl)
        machine.succeed(f"kill -TERM {pid}")
        for _ in range(120):
            if flog("happier.log").count("session stop " + impl) > stops:
                break
            time.sleep(1)
        else:
            diag()
            raise Exception("the dispatcher did not stop the session whose backend ended")
        time.sleep(5)
        t5 = task("plain-five")
        wait_log("worker.log", r" submitted " + t5 + "$")
        who = sessions_of("submitted " + t5)
        print(f"RESULT F3-later: {t5} was done by {who}; new session/load: {flog('trace').count('session/load') > loads}")
        check(who == [impl] and flog("trace").count("session/load") > loads)

    with subtest("after a restart of the service and the dispatcher, a ready task starts a session"):
        machine.succeed("pkill -f '[h]appiest-funnel --socket /tmp/fn/local.sock dispatch' || true")
        machine.succeed("pkill -f '[h]appiest-funnel --state /tmp/fn/state serve' || true")
        time.sleep(2)
        bg("${happiest}/bin/happiest-funnel --state /tmp/fn/state serve --session-socket ${sock} --local-socket /tmp/fn/local.sock", "/tmp/fn/serve2.log")
        machine.wait_until_succeeds("test -S /tmp/fn/local.sock", timeout=60)
        before = creates("implementer")
        bg("${happiest}/bin/happiest-funnel --socket /tmp/fn/local.sock dispatch --happier ${happierLogged} --workspaces /tmp/ws --finish-grace 0s", "/tmp/fn/dispatch2.log")
        t6 = task("plain-six")
        wait_log("worker.log", r" submitted " + t6 + "$")
        print(f"RESULT F3-restart: {t6} done after the restart by {sessions_of('submitted ' + t6)}; new creates: {creates('implementer') - before}")
        check(creates("implementer") - before == 1, "no new session after the restart")

    with subtest("after 2 failed starts of a role the dispatcher stops it and sends one notification"):
        task("spec-seven", role="spec")
        wait_log("happier.log", r"^notify -t happiest: role spec stopped", timeout=420)
        time.sleep(20)
        n = len(re.findall(r"^notify -t happiest: role spec stopped", flog("happier.log"), re.M))
        print(f"RESULT F3-failed: spec creates {creates('spec')}, notifications {n}")
        check(creates("spec") == 2 and n == 1, flog("happier.log"))

    with subtest("a session that the user starts in the project gets the role inbox (question 80)"):
        out = ok("happier session create --backend acpBackend:happiest --path /tmp/ws/p --title mine --prompt hello --json")
        m = re.search(r'"(?:sessionId|id)":\s*"([^"]+)"', out)
        if m is None:
            diag()
            raise AssertionError(out)
        sid = m.group(1)
        wait_log("worker.log", "^" + re.escape(sid) + r" inbox inbox listed$")
        line = [l for l in flog("env.log").splitlines() if f"session={sid} " in l][-1]
        print(f"RESULT Q80-inbox: {line}")
        check("role=inbox ticket=none" in line, line)
        roles = machine.succeed("cat /tmp/fn/state/p/sessions/roles.json")
        print(f"RESULT Q80-roles: {roles}")
        check(f'"{sid}": "inbox"' in roles and '": "implementer"' in roles, roles)

    # The third run: ended sessions leave the list of the app. This runs the real commands `happier session
    # set-title` and `happier session archive`.
    with subtest("the dispatcher gives the sessions titles and archives the ended sessions"):
        hl = flog("happier.log")
        check(re.search(r"^session set-title \S+ (implementer|verifier) T-\d+: ", hl, re.M) is not None,
              "a session with a task got a title")
        check(re.search(r"^session create .* --title implementer: starting ", hl, re.M) is not None,
              "a new session has a title with its role")
        ok("${happiest}/bin/happiest-funnel --socket /tmp/fn/local.sock --project p config set archive_sessions 1s")
        wait_log("dispatch2.log", r"dispatch: archived")
        time.sleep(5)
        hl = flog("happier.log")
        n = len(re.findall(r"^session archive ", hl, re.M))
        archived = machine.succeed("cat /tmp/fn/state/p/sessions/archived.json")
        listed = sh("happier session list --archived --json")[1]
        print(f"RESULT archive: {n} archive calls; recorded: {archived}; warnings: "
              + str(re.findall(r".*session archive.*", flog("dispatch2.log"))[:3]))
        print(f"RESULT archive-list: {listed[:600]}")
        check(n >= 1 and archived.count('"') >= 2, "the dispatcher archived a session and recorded it")
        check(sid not in archived, "the session of the user is not archived")

    diag()
  '';
}
