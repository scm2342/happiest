# VM test for spikes F0-1 and F0-2 of the work funnel (plan 04, phase 3): the hooks of Claude Code under the adapter
# claude-agent-acp. The real adapter and the real Claude Code run; fake-anthropic --scripted takes the place of the
# model (no Claude turns). acp-smoke speaks ACP as the Happier daemon does (no elicitation capability). Each scenario
# has its own CLAUDE_CONFIG_DIR, working directory and hook log. The hook program logs its input and answers by mode.
{
  pkgs,
  happiest,
  claudeAgentAcp,
}:
let
  lib = pkgs.lib;
  # hook LOG EVENT MODE [ARG [MAX]]: logs {"event","input"} as one line, then acts by MODE.
  hook = pkgs.writeShellScript "spike-hook" ''
    log=$1 event=$2 mode=$3 arg=''${4:-} max=''${5:-0}
    input=$(${pkgs.coreutils}/bin/cat)
    compact=$(printf '%s' "$input" | ${pkgs.jq}/bin/jq -c . 2>/dev/null || printf '"%s"' unparsable)
    printf '{"event":"%s","mode":"%s","input":%s}\n' "$event" "$mode" "$compact" >> "$log"
    count_file="$log.$event.count"
    n=$(${pkgs.coreutils}/bin/cat "$count_file" 2>/dev/null || echo 0)
    n=$((n + 1))
    echo "$n" > "$count_file"
    case "$mode" in
      log) ;;
      ctx) printf '{"hookSpecificOutput":{"hookEventName":"%s","additionalContext":"%s"}}\n' "$event" "$arg" ;;
      block-once) if [ "$n" -eq 1 ]; then printf '{"decision":"block","reason":"%s"}\n' "$arg"; fi ;;
      block-max) if [ "$n" -le "$max" ]; then printf '{"decision":"block","reason":"%s %s"}\n' "$arg" "$n"; fi ;;
      exit1) echo "spike hook fails with exit code 1" >&2; exit 1 ;;
      exit2) echo "$arg" >&2; exit 2 ;;
      sleep) ${pkgs.coreutils}/bin/sleep "$arg" ;;
      garbage) echo "this is not json" ;;
    esac
    exit 0
  '';
  cmd =
    sc: event: mode: args:
    "${hook} /tmp/sc/${sc}/hooks.log ${event} ${mode} ${lib.concatStringsSep " " args}";
  # settings SC { Event = [ mode args timeout ]; … }
  settings = sc: hooks: settingsWith sc hooks { };
  settingsWith =
    sc: hooks: extra:
    pkgs.writeText "settings-${sc}.json" (
      builtins.toJSON (extra // {
        hooks = lib.mapAttrs (event: h: [
          {
            hooks = [
              (
                {
                  type = "command";
                  command = cmd sc event (builtins.elemAt h 0) (builtins.elemAt h 1);
                }
                // lib.optionalAttrs (builtins.length h > 2) { timeout = builtins.elemAt h 2; }
              )
            ];
          }
        ]) hooks;
      })
    );
  subagentHooks = {
    SessionStart = [
      "log"
      [ ]
    ];
    Stop = [
      "block-once"
      [ "MAIN-STOP-REASON" ]
    ];
    SubagentStop = [
      "log"
      [ ]
    ];
    PreToolUse = [
      "log"
      [ ]
    ];
  };
  s = {
    s1 = settings "s1" {
      SessionStart = [
        "ctx"
        [ "CTX-WORD-PLUM" ]
      ];
      Stop = [
        "block-once"
        [ "STOP-REASON-KIWI" ]
      ];
    };
    s2 = settings "s2" {
      Stop = [
        "block-max"
        [
          "AGAIN-REASON"
          "30"
        ]
      ];
    };
    # Q5 in two permission modes: the default mode of the adapter is auto, and auto mode refuses the tools through a
    # base URL that does not pass its server-side check (found in the first run).
    s3 = settingsWith "s3" subagentHooks { permissions.defaultMode = "bypassPermissions"; };
    s3b = settingsWith "s3b" subagentHooks { permissions.defaultMode = "default"; };
    s4a = settings "s4a" {
      Stop = [
        "exit1"
        [ ]
      ];
    };
    s4b = settings "s4b" {
      Stop = [
        "exit2"
        [ "EXIT2-REASON" ]
      ];
    };
    s4c = settings "s4c" {
      Stop = [
        "sleep"
        [ "30" ]
        3
      ];
    };
    s4d = settings "s4d" {
      Stop = [
        "garbage"
        [ ]
      ];
    };
    s4e = settings "s4e" {
      SessionStart = [
        "exit1"
        [ ]
      ];
    };
    # F0-2: the managed settings (the hooks log into the directory of scenario s5).
    managed = settings "s5" {
      SessionStart = [
        "ctx"
        [ "MANAGED-CTX-FIG" ]
      ];
      Stop = [
        "block-once"
        [ "MANAGED-STOP-REASON" ]
      ];
    };
  };
  disableAll = pkgs.writeText "disable-all.json" (builtins.toJSON { disableAllHooks = true; });
  emptyStop = pkgs.writeText "empty-stop.json" (builtins.toJSON { hooks.Stop = [ ]; });
  env = lib.concatStringsSep " " [
    "HOME=/home/alice"
    "ANTHROPIC_BASE_URL=http://127.0.0.1:48001"
    "CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-fake"
    "DISABLE_AUTOUPDATER=1"
    "DISABLE_TELEMETRY=1"
    "DISABLE_ERROR_REPORTING=1"
    "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1"
  ];
in
pkgs.testers.runNixOSTest {
  name = "claude-hooks";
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
      pkgs.jq
      pkgs.curl
    ];
  };
  testScript = ''
    import json

    machine.wait_for_unit("multi-user.target")
    machine.succeed("nohup fake-anthropic --listen 127.0.0.1:48001 --scripted --record /tmp/req.jsonl >/dev/null 2>/tmp/fake.log &")
    machine.wait_until_succeeds("curl -s -o /dev/null http://127.0.0.1:48001/ || test $? -ne 7", timeout=30)
    machine.succeed("touch /tmp/req.jsonl && chmod 644 /tmp/req.jsonl")

    def prepare(name, user=None, project=None):
        machine.succeed(f"rm -rf /tmp/sc/{name} && mkdir -p /tmp/sc/{name}/config /tmp/sc/{name}/work/.claude")
        if user:
            machine.succeed(f"cp {user} /tmp/sc/{name}/config/settings.json")
        if project:
            machine.succeed(f"cp {project} /tmp/sc/{name}/work/.claude/settings.json")
        machine.succeed(f"chown -R alice /tmp/sc/{name} && chmod -R u+w /tmp/sc/{name}")

    def text_of(r):
        msgs = r.get("messages") or []
        for m in reversed(msgs):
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
                    parts.append("[tool_result] " + json.dumps(b.get("content"))[:80])
            return " | ".join(parts)
        return ""

    def run(name, prompt, timeout=240, extra=""):
        before = len(machine.succeed("cat /tmp/req.jsonl").splitlines())
        rc, out = machine.execute(
            f"su - alice -c '${env} {extra} CLAUDE_CONFIG_DIR=/tmp/sc/{name}/config acp-smoke --cwd /tmp/sc/{name}/work"
            f" --allow --timeout {timeout}s --prompt {prompt} -- claude-agent-acp' 2>/tmp/sc-{name}.err")
        try:
            summary = json.loads(out)
        except Exception:
            summary = {"raw": out[-2000:]}
        reqs = [json.loads(l) for l in machine.succeed("cat /tmp/req.jsonl").splitlines()[before:]]
        hooks = [json.loads(l) for l in machine.succeed(f"cat /tmp/sc/{name}/hooks.log 2>/dev/null || true").splitlines() if l.strip()]
        print(f"===== scenario {name}: exit {rc}, stopReasons {summary.get('stopReasons')}, replies {summary.get('replies')}, error {summary.get('error')}")
        for r in reqs:
            print(f"  request {r['n']} {r.get('method')} {r['path']} model={r.get('model')} tools={len(r.get('tools') or [])}"
                  f" reply={r.get('reply')!r} tool={r.get('replyTool')!r} last_user={text_of(r)[:220]!r}")
        for h in hooks:
            inp = h.get("input")
            keys = sorted(inp.keys()) if isinstance(inp, dict) else inp
            print(f"  hook {h['event']} mode={h['mode']} keys={keys}")
            if isinstance(inp, dict):
                print(f"       stop_hook_active={inp.get('stop_hook_active')!r} last_assistant_message={str(inp.get('last_assistant_message'))[:80]!r}"
                      f" source={inp.get('source')!r} agent={inp.get('agent_type') or inp.get('agent_id')!r}")
        err = machine.succeed(f"tail -c 1500 /tmp/sc-{name}.err || true")
        if err.strip():
            print(f"  stderr of the agent (tail): {err}")
        return summary, reqs, hooks

    def posts(reqs):
        return [r for r in reqs if r["path"].endswith("/v1/messages") and r.get("method") == "POST"]

    def main_reqs(reqs):
        return [r for r in posts(reqs) if r.get("tools") and "SUBTASK" not in text_of(r)]

    def contains(r, word):
        return word in json.dumps(r.get("messages")) or word in json.dumps(r.get("system"))

    with subtest("F0-1 Q1, Q2, Q4: SessionStart context, Stop blocks once, the tool list"):
        prepare("s1", user="${s.s1}")
        summary, reqs, hooks = run("s1", "PLAIN")
        mains = main_reqs(reqs)
        ctx = any(contains(r, "CTX-WORD-PLUM") for r in posts(reqs))
        print(f"RESULT Q1 SessionStart additionalContext reaches the model: {ctx}")
        stops = [h for h in hooks if h["event"] == "Stop"]
        reason_seen = [r["n"] for r in posts(reqs) if contains(r, "STOP-REASON-KIWI")]
        print(f"RESULT Q2 Stop calls: {len(stops)}; requests with the block reason: {reason_seen}; main requests: {len(mains)}")
        if stops and isinstance(stops[0]["input"], dict):
            print(f"RESULT Q2 Stop input fields: {sorted(stops[0]['input'].keys())}")
            print(f"RESULT Q2 Stop input (first call): {json.dumps(stops[0]['input'])[:600]}")
        for r in posts(reqs):
            if contains(r, "STOP-REASON-KIWI"):
                print(f"RESULT Q2 the block reason as the model sees it: {text_of(r)!r}")
                break
        print(f"RESULT Q2 permission_mode in the hook input (no settings, no ACP mode): {stops[0]['input'].get('permission_mode') if stops and isinstance(stops[0]['input'], dict) else None}")
        tools = sorted(set(t for r in mains for t in r.get("tools", [])))
        print(f"RESULT Q4 tools offered to the model: {tools}")
        assert summary.get("stopReasons") == ["end_turn"], summary
        assert ctx, "the additionalContext of SessionStart did not reach the model"
        assert len(stops) >= 2 and reason_seen, "the Stop hook did not continue the turn"
        assert "AskUserQuestion" not in tools, "AskUserQuestion is offered to the model"

    with subtest("F0-1 Q3: a Stop hook that always blocks (the hook stops after 30)"):
        prepare("s2", user="${s.s2}")
        summary, reqs, hooks = run("s2", "PLAIN", timeout=300)
        stops = [h for h in hooks if h["event"] == "Stop"]
        active = [h["input"].get("stop_hook_active") if isinstance(h["input"], dict) else None for h in stops]
        print(f"RESULT Q3 Stop calls: {len(stops)}; main requests: {len(main_reqs(reqs))}; stop_hook_active by call: {active}")
        print(f"RESULT Q3 stopReasons: {summary.get('stopReasons')}; replies: {summary.get('replies')}")
        assert summary.get("stopReasons") == ["end_turn"] and len(stops) < 30, "Claude Code has no cap for Stop blocks"

    with subtest("F0-1 Q5: a sub-agent, the main Stop hook blocks once"):
        for name, mode, settings_file in [("s3", "bypassPermissions", "${s.s3}"), ("s3b", "default", "${s.s3b}")]:
            prepare(name, user=settings_file)
            summary, reqs, hooks = run(name, "SUBAGENT", timeout=300)
            sub = [r["n"] for r in posts(reqs) if "SUBTASK" in text_of(r)]
            tools_called = [r.get("replyTool") for r in posts(reqs) if r.get("replyTool")]
            events = []
            for h in hooks:
                inp = h["input"] if isinstance(h["input"], dict) else {}
                events.append((h["event"], inp.get("stop_hook_active"), inp.get("permission_mode"), inp.get("agent_type"),
                               str(inp.get("last_assistant_message"))[:30]))
                if h["event"] == "Stop":
                    print(f"RESULT Q5 [{mode}] background_tasks in a Stop input: {json.dumps(inp.get('background_tasks'))[:400]}")
            print(f"RESULT Q5 [{mode}] tool calls of the model: {tools_called}; requests of the sub-agent: {sub}")
            print(f"RESULT Q5 [{mode}] hook events in order (event, stop_hook_active, permission_mode, agent_type, last message): {events}")
            print(f"RESULT Q5 [{mode}] permission requests: {summary.get('permissionRequests')}")
            print(f"RESULT Q5 [{mode}] stopReasons: {summary.get('stopReasons')}; replies: {[x[-200:] for x in summary.get('replies', [])]}")
            sub_stops = [h for h in hooks if h["event"] == "SubagentStop"]
            main_stops = [h for h in hooks if h["event"] == "Stop"]
            late = [r["n"] for r in posts(reqs) if "background-task event" in text_of(r)]
            print(f"RESULT Q5 [{mode}] requests after the turn, from a background notification: {late}")
            assert sub, f"[{mode}] the sub-agent did not run"
            assert sub_stops, f"[{mode}] SubagentStop did not fire"
            assert all(isinstance(h["input"], dict) and not h["input"].get("agent_type") for h in main_stops), \
                f"[{mode}] the Stop hook fired for the sub-agent"
            assert summary.get("stopReasons") == ["end_turn"], summary
            if sub_stops and isinstance(sub_stops[0]["input"], dict):
                print(f"RESULT Q5 [{mode}] SubagentStop input fields: {sorted(sub_stops[0]['input'].keys())}")

    with subtest("F0-1 Q6: hooks that fail"):
        for name, label in [("s4a", "Stop exit 1"), ("s4b", "Stop exit 2"), ("s4c", "Stop timeout (sleep 30, timeout 3)"),
                            ("s4d", "Stop with output that is not JSON"), ("s4e", "SessionStart exit 1")]:
            prepare(name, user={"s4a": "${s.s4a}", "s4b": "${s.s4b}", "s4c": "${s.s4c}", "s4d": "${s.s4d}", "s4e": "${s.s4e}"}[name])
            summary, reqs, hooks = run(name, "PLAIN", timeout=240)
            reason = [r["n"] for r in posts(reqs) if contains(r, "EXIT2-REASON")]
            print(f"RESULT Q6 {label}: stopReasons {summary.get('stopReasons')}, error {summary.get('error')},"
                  f" hook calls {len(hooks)}, main requests {len(main_reqs(reqs))}, requests with the stderr text {reason}")
            assert summary.get("stopReasons") == ["end_turn"], f"{label}: the turn did not end normally: {summary}"
            if name != "s4b":
                assert len(main_reqs(reqs)) == 1, f"{label}: the failed hook continued the turn"
            else:
                assert len(main_reqs(reqs)) > 1 and reason, "Stop exit 2 did not continue the turn with the stderr text"

    with subtest("F0-2 Q7: managed settings, and settings that try to disable them"):
        machine.succeed("mkdir -p /etc/claude-code && cp ${s.managed} /etc/claude-code/managed-settings.json && chmod 644 /etc/claude-code/managed-settings.json")
        print(machine.succeed("ls -la /etc/claude-code"))
        machine.fail("su - alice -c 'echo x >> /etc/claude-code/managed-settings.json'")
        print("RESULT Q7 the agent user cannot write the managed settings")
        results = {}
        for case, user, project in [("managed only", None, None),
                                    ("project disableAllHooks", None, "${disableAll}"),
                                    ("user disableAllHooks", "${disableAll}", None),
                                    ("project empty Stop list", None, "${emptyStop}")]:
            prepare("s5", user=user, project=project)
            summary, reqs, hooks = run("s5", "PLAIN")
            ctx = any(contains(r, "MANAGED-CTX-FIG") for r in posts(reqs))
            stops = len([h for h in hooks if h["event"] == "Stop"])
            results[case] = (ctx, stops)
            print(f"RESULT Q7 {case}: managed SessionStart context reached the model {ctx}; managed Stop calls {stops};"
                  f" stopReasons {summary.get('stopReasons')}")
        machine.succeed("rm -rf /etc/claude-code")
        assert results["managed only"][0] and results["managed only"][1] >= 2, f"managed hooks did not run: {results}"

    with subtest("the model of a role: ANTHROPIC_MODEL in the environment of the agent reaches the model request"):
        prepare("s6")
        summary, reqs, hooks = run("s6", "PLAIN")
        default_models = sorted(set(r.get("model") for r in main_reqs(reqs)))
        prepare("s7")
        summary, reqs, hooks = run("s7", "PLAIN", extra="ANTHROPIC_MODEL=opus")
        alias_models = sorted(set(r.get("model") for r in main_reqs(reqs)))
        prepare("s8")
        summary, reqs, hooks = run("s8", "PLAIN", extra="ANTHROPIC_MODEL=claude-test-model-1")
        id_models = sorted(set(r.get("model") for r in main_reqs(reqs)))
        print(f"RESULT model: default {default_models}; ANTHROPIC_MODEL=opus {alias_models};"
              f" ANTHROPIC_MODEL=claude-test-model-1 {id_models}")
        assert alias_models and all("opus" in (m or "") for m in alias_models), f"the alias opus did not reach the request: {alias_models}"
        assert id_models == ["claude-test-model-1"], f"the model ID did not reach the request: {id_models}"

    print(machine.succeed("tail -40 /tmp/fake.log"))
  '';
}
