# VM test with k3s and gVisor (plan 03, level "VM (k3s)"; plan 04, K0-2). It applies the real manifest
# (lib.mkK3sManifest) with test images: the daemon container idles (no network for Happier), the test starts
# happiest-launch in it, as the Happier daemon will. Each launch makes a session pod under gVisor with acp-bridge and
# the stub agent. No network, no Claude, no Happier (K0-1, K0-3).
{
  pkgs,
  lib,
  manifest,
  images,
  happiest,
}:
let
  user = "sven";
  ns = "happiest-${user}";
  # The second user: only for the checks between namespaces (ADR-0014).
  other = "alice";
  otherNs = "happiest-${other}";
  sessionImageRef = "docker.io/library/${(lib.last images).imageName}:${(lib.last images).imageTag}";
  daemonAs = "--as=system:serviceaccount:${ns}:happier-daemon-${user}";
  # A pod as happiest-launch makes it (k8spod.go); the admission subtest changes one field at a time.
  sessionPod = {
    apiVersion = "v1";
    kind = "Pod";
    metadata = {
      name = "policy-probe";
      namespace = ns;
      labels = {
        "app.kubernetes.io/name" = "happiest";
        "app.kubernetes.io/component" = "session";
        "happiest.dev/user" = user;
      };
    };
    spec = {
      runtimeClassName = "gvisor";
      serviceAccountName = "happier-session";
      automountServiceAccountToken = false;
      restartPolicy = "Never";
      securityContext = {
        runAsNonRoot = true;
        runAsUser = 1000;
        seccompProfile.type = "RuntimeDefault";
      };
      containers = [
        {
          name = "agent";
          image = sessionImageRef;
          imagePullPolicy = "Never";
          resources.requests = {
            cpu = "10m";
            memory = "16Mi";
          };
          securityContext = {
            allowPrivilegeEscalation = false;
            capabilities.drop = [ "ALL" ];
          };
        }
      ];
      volumes = [
        {
          name = "tmp";
          emptyDir = { };
        }
        {
          name = "workspaces";
          persistentVolumeClaim.claimName = "happiest-workspaces-${user}";
        }
      ];
    };
  };
  podVariant = name: f: pkgs.writeText "${name}.json" (builtins.toJSON (f sessionPod));
  setSpec = attrs: p: p // { spec = p.spec // attrs; };
  policyCases = {
    ok = podVariant "ok" (p: p);
    no-gvisor = podVariant "no-gvisor" (setSpec { runtimeClassName = null; });
    secret-volume = podVariant "secret-volume" (
      p:
      setSpec {
        volumes = p.spec.volumes ++ [
          {
            name = "s";
            secret.secretName = "claude-oauth-${user}";
          }
        ];
      } p
    );
    other-image = podVariant "other-image" (
      p: setSpec { containers = [ ((lib.head p.spec.containers) // { image = "docker.io/library/busybox:latest"; }) ]; } p
    );
    other-pvc = podVariant "other-pvc" (
      p:
      setSpec {
        volumes = [
          {
            name = "home";
            persistentVolumeClaim.claimName = "happier-home-${user}";
          }
        ];
      } p
    );
    token = podVariant "token" (setSpec { automountServiceAccountToken = true; });
    other-ns = podVariant "other-ns" (
      p:
      p
      // {
        metadata = p.metadata // {
          namespace = otherNs;
          labels = p.metadata.labels // {
            "happiest.dev/user" = other;
          };
        };
      }
    );
  };
  daemon = "kubectl -n ${ns} exec deploy/happier-daemon-${user} -c daemon --";

  # gVisor as a containerd runtime of k3s, as ~/nixos-config modules/nixos/gvisor.nix does it on dc1.
  runscConfig = pkgs.writeText "runsc.toml" ''
    [runsc_config]
      systemd-cgroup = "true"
  '';
  containerdTemplate = pkgs.writeText "config-v3.toml.tmpl" ''
    {{ template "base" . }}

    [plugins.'io.containerd.cri.v1.runtime'.containerd.runtimes.runsc]
      runtime_type = "io.containerd.runsc.v1"

    [plugins.'io.containerd.cri.v1.runtime'.containerd.runtimes.runsc.options]
      TypeUrl = "io.containerd.runsc.v1.options"
      ConfigPath = "${runscConfig}"
  '';
  # The RuntimeClass of the gvisor addon on dc1.
  runtimeClass = pkgs.writeText "runtimeclass.json" (
    builtins.toJSON {
      apiVersion = "node.k8s.io/v1";
      kind = "RuntimeClass";
      metadata.name = "gvisor";
      handler = "runsc";
    }
  );
  # A pod without the labels of happiest, for the NetworkPolicy checks.
  intruder = pkgs.writeText "intruder.json" (
    builtins.toJSON {
      apiVersion = "v1";
      kind = "Pod";
      metadata = {
        name = "intruder";
        namespace = ns;
      };
      spec = {
        securityContext = {
          runAsNonRoot = true;
          runAsUser = 1000;
          seccompProfile.type = "RuntimeDefault";
        };
        containers = [
          {
            name = "intruder";
            resources.requests = {
              cpu = "10m";
              memory = "16Mi";
            };
            image = "docker.io/library/${(lib.head images).imageName}:${(lib.head images).imageTag}";
            imagePullPolicy = "Never";
            command = [
              "/bin/sh"
              "-c"
              "exec sleep 2147483647"
            ];
            securityContext = {
              allowPrivilegeEscalation = false;
              capabilities.drop = [ "ALL" ];
            };
          }
        ];
      };
    }
  );
in
pkgs.testers.runNixOSTest {
  name = "k3s";

  nodes.machine = {
    virtualisation = {
      memorySize = 4096;
      diskSize = 8192;
      cores = 4;
    };
    environment.systemPackages = [
      pkgs.kubectl
      happiest
      pkgs.jq
      pkgs.curl
    ];
    environment.sessionVariables.KUBECONFIG = "/etc/rancher/k3s/k3s.yaml";
    services.k3s = {
      enable = true;
      role = "server";
      # As dc1 (no Traefik), and less load in the VM. CoreDNS and local-path stay: the manifest uses them.
      disable = [
        "metrics-server"
        "servicelb"
        "traefik"
      ];
      # No network in the VM: the images of k3s (pause, CoreDNS, local-path) and of happiest are preloaded.
      images = [ pkgs.k3s.airgap-images ] ++ images;
    };
    systemd.services.k3s.path = [ pkgs.gvisor ];
    systemd.tmpfiles.rules = [
      "d /var/lib/rancher/k3s/agent/etc/containerd 0755 root root - -"
      "L+ /var/lib/rancher/k3s/agent/etc/containerd/config-v3.toml.tmpl - - - - ${containerdTemplate}"
    ];
  };

  testScript = ''
    import json, shlex, time

    results = []
    def check(ok, text):
        results.append(("PASS" if ok else "FAIL") + "  " + text)
        print(results[-1])

    def pods(selector):
        out = machine.succeed(f"kubectl -n ${ns} get pods -l {shlex.quote(selector)} -o json")
        return json.loads(out)["items"]

    def gone(selector, seconds):
        for _ in range(seconds * 2):
            if not pods(selector):
                return True
            time.sleep(0.5)
        return False

    def launch(session_id, prompts, extra="", env=""):
        args = " ".join("--prompt " + shlex.quote(p) for p in prompts)
        envs = env + (f" HAPPIER_SESSION_ID={shlex.quote(session_id)} " if session_id else " ")
        cmd = (f"cd /workspaces/p1 && {envs}acp-smoke --cwd /workspaces/p1 --timeout 5m {extra} {args}"
               f" -- happiest-launch 2>/tmp/launch.log")
        rc, out = machine.execute(f"${daemon} sh -c {shlex.quote(cmd)}", timeout=600)
        print(machine.execute("${daemon} cat /tmp/launch.log")[1])
        try:
            return json.loads(out)
        except Exception:
            print(f"no JSON (rc {rc}): {out}")
            return {"error": "no JSON", "replies": []}

    def start_held(session_id):
        # stdin stays open (sleep), as Happier keeps the pipe open while a session runs. All output away from
        # kubectl exec, else it waits for the background processes.
        cmd = (f"cd /workspaces/p1 && (sleep 3600 </dev/null 2>/dev/null | HAPPIER_SESSION_ID={session_id}"
               f" happiest-launch >/dev/null 2>/tmp/{session_id}.log & echo $! > /tmp/{session_id}.pid)"
               " </dev/null >/dev/null 2>&1")
        machine.succeed(f"${daemon} sh -c {shlex.quote(cmd)}")
        machine.wait_until_succeeds(
            f"kubectl -n ${ns} wait --for=condition=Ready pod -l happiest.dev/session={session_id} --timeout=10s",
            timeout=300)
        return pods(f"happiest.dev/session={session_id}")[0]["status"]["podIP"]

    machine.wait_for_unit("k3s")
    machine.wait_until_succeeds("kubectl get serviceaccount default", timeout=300)
    machine.succeed("kubectl apply -f ${runtimeClass}")
    # The manifest makes the namespace of each user. Then the setup token as `happiest login claude` writes it, and a
    # restart of the daemon pod, so that the proxy has the token at once.
    machine.succeed("kubectl apply -f ${manifest}")
    machine.succeed("kubectl -n ${ns} create secret generic claude-oauth-${user} --from-literal=token=sk-ant-oat01-vmtest")
    machine.succeed("kubectl -n ${ns} rollout restart deploy/happier-daemon-${user}")
    machine.wait_until_succeeds(
        "kubectl -n ${ns} rollout status deploy/happier-daemon-${user} --timeout=10s", timeout=400)
    daemon_ip = pods("app.kubernetes.io/component=daemon")[0]["status"]["podIP"]

    with subtest("manifest"):
        pvcs = json.loads(machine.succeed("kubectl -n ${ns} get pvc -o json"))["items"]
        check(all(p["status"]["phase"] == "Bound" for p in pvcs) and len(pvcs) == 3,
              f"three PVCs bound through local-path: {[p['metadata']['name'] for p in pvcs]}")
        nss = machine.succeed("kubectl get ns -l app.kubernetes.io/name=happiest,app.kubernetes.io/component=namespace -o name").split()
        check(sorted(nss) == ["namespace/${otherNs}", "namespace/${ns}"], f"a namespace for each user: {nss}")
        out = machine.succeed("happiest status 2>&1 || true")
        print(out)
        check("== user ${user}" in out and "== user ${other}" in out, "happiest status finds the users by their namespaces")

    with subtest("admission policy and RBAC for the pods of a daemon"):
        def create(case):
            return machine.execute(f"kubectl {shlex.quote('${daemonAs}')} create --dry-run=server -f {case} 2>&1")
        rc, out = create("${policyCases.ok}")
        check(rc == 0, f"the daemon can make a session pod: {out.strip()}")
        for name, case in [("no-gvisor", "${policyCases.no-gvisor}"), ("secret-volume", "${policyCases.secret-volume}"),
                           ("other-image", "${policyCases.other-image}"), ("other-pvc", "${policyCases.other-pvc}"),
                           ("token", "${policyCases.token}")]:
            rc, out = create(case)
            check(rc != 0 and "happiest-session-pods" in out, f"the policy refuses a pod ({name}): {out.strip()[:160]}")
        rc, out = create("${policyCases.other-ns}")
        check(rc != 0 and "forbidden" in out.lower(), f"the daemon cannot make pods in the namespace of another user: {out.strip()[:160]}")
        for verb, where in [("get secrets", "${ns}"), ("create persistentvolumeclaims", "${ns}"),
                            ("get pods", "${otherNs}"), ("delete pods", "${otherNs}")]:
            ans = machine.execute(f"kubectl auth can-i {verb} {shlex.quote('${daemonAs}')} -n {where}")[1].strip()
            check(ans == "no", f"the daemon cannot: {verb} in {where} ({ans})")

    with subtest("prepare"):
        machine.succeed("${daemon} mkdir -p /workspaces/p1")
        machine.succeed("${daemon} sh -c 'nohup mcp-test-server --listen 127.0.0.1:47999 >/tmp/mcp.url 2>/tmp/mcp.log &'")
        machine.succeed("${daemon} sh -c 'nohup fake-anthropic --listen 127.0.0.1:48000 --expect-token sk-ant-oat01-vmtest >/dev/null 2>/tmp/fake.log &'")
        machine.wait_until_succeeds("${daemon} test -s /tmp/mcp.url")

    with subtest("a session"):
        prompts = [
            "echo hello",
            "kernel",
            "write /workspaces/p1/out.txt from-the-session-pod",
            "id",
            "env HAPPIEST_SESSION_TOKEN",
            "env HAPPIER_SESSION_ID",
            "read /var/run/secrets/kubernetes.io/serviceaccount/token",
            "mcp hostmcp",
            "ls /claude",
            "connect " + daemon_ip + ":7001",
            "model",
            "model /v1/files",
            "env CLAUDE_CODE_OAUTH_TOKEN",
            "env ANTHROPIC_BASE_URL",
            "read /var/run/happiest/claude/token",
        ]
        s = launch("Sess_A", prompts, "--mcp-http hostmcp=http://127.0.0.1:47999/mcp")
        print(json.dumps(s, indent=1))
        rep = s.get("replies", []) + [""] * len(prompts)
        echo, kernel, write, ident, token, sid, satoken, mcp, ls, proxy = rep[:10]
        model, refused, oauth, baseurl, setup = rep[10:15]
        check(not s.get("error"), f"session ran: {s.get('error', 'ok')}")
        check(echo == "hello", "ACP through happiest-launch and acp-bridge")
        host_kernel = machine.succeed("cat /proc/version").strip()
        print(f"kernel in the session pod: {kernel}")
        check(kernel not in ("", host_kernel), "the session pod runs under gVisor")
        check(write == "OK", f"write into the workspace: {write}")
        seen = machine.succeed("${daemon} cat /workspaces/p1/out.txt").strip()
        check(seen == "from-the-session-pod", f"the daemon pod sees the file at the same path: {seen!r}")
        check(ident == "1000:1000", f"uid and gid of the session: {ident}")
        check(len(token) == 64, "the session pod has a session token")
        check(sid == "Sess_A", f"HAPPIER_SESSION_ID in the pod: {sid}")
        check(satoken.startswith("ERR"), f"no service account token in the session pod: {satoken[:40]}")
        check(mcp == "HOSTWORD-99", f"MCP server on the loopback of the daemon through happiest-proxy: {mcp}")
        check(ls == "stub-sessions", f"Claude configuration directory of the session: {ls!r}")
        check(proxy == "OK", f"NetworkPolicy: the session reaches the proxy of its user: {proxy}")
        check(model.startswith("HTTP 200") and "setup-token-ok" in model,
              f"/model: the proxy sends the setup token upstream: {model[:80]}")
        check(refused.startswith("HTTP 403"), f"/model: a path that is not permitted is refused: {refused[:60]}")
        check(oauth == token and "vmtest" not in oauth, "the session has only its session token, not the setup token")
        check(baseurl == f"http://{daemon_ip}:7001/model", f"ANTHROPIC_BASE_URL is the proxy: {baseurl}")
        check(setup.startswith("ERR"), f"the token file is not in the session pod: {setup[:40]}")
        status = machine.succeed("${daemon} wget -qO- http://127.0.0.1:7001/status")
        check('"claudeToken":true' in status and "vmtest" not in status, f"/status: token loaded, not shown: {status.strip()}")
        print(machine.execute("${daemon} cat /tmp/fake.log")[1])
        check(gone("happiest.dev/session", 30), "the session pod is gone after the session")

    with subtest("resume in a new pod"):
        s2 = launch("Sess_A", ["history"], f"--load {s.get('sessionId', 'none')}")
        hist = (s2.get("replies") or [""])[0]
        check(hist.startswith("echo hello | kernel"), f"session/load in a new pod: {hist[:50]}")

    with subtest("a capability probe"):
        p = launch("", ["echo probe"])
        check((p.get("replies") or [""])[0] == "probe", f"probe without a session ID: {p.get('error', 'ok')}")
        check(gone("happiest.dev/session", 30), "the probe pod is gone")

    with subtest("NetworkPolicy"):
        session_ip = start_held("held")
        machine.succeed("kubectl apply -f ${intruder}")
        machine.wait_until_succeeds("kubectl -n ${ns} wait --for=condition=Ready pod/intruder --timeout=10s", timeout=300)
        # Port 7000 accepts only one connection (the launcher holds it), so the check uses the readiness port
        # 7002 of the same pod: it always listens, and the NetworkPolicy permits only 7000 from the daemon.
        rc, _ = machine.execute(f"kubectl -n ${ns} exec intruder -- nc -z -w 3 {session_ip} 7002")
        check(rc != 0, "an other pod cannot reach a session pod")
        rc, _ = machine.execute(f"curl -sf -m 3 http://{session_ip}:7002/ready")
        check(rc == 0, "the port listens (control: the node reaches it)")
        rc, _ = machine.execute(f"kubectl -n ${ns} exec intruder -- nc -z -w 3 {daemon_ip} 7001")
        check(rc != 0, "an other pod cannot reach happiest-proxy")
        rc, _ = machine.execute(f"kubectl -n ${ns} exec intruder -- nc -z -w 3 {daemon_ip} 7003")
        check(rc != 0, "an other pod cannot reach the pairing port")

    # The portal of ADR-0014 (plan 02, "Portal"), without Envoy and Keycloak: it reaches the pairing port of a
    # daemon through its Service; nothing else does; without a token it shows nothing.
    with subtest("portal"):
        machine.wait_until_succeeds("kubectl -n happiest-portal rollout status deploy/happiest-portal --timeout=10s", timeout=300)
        rc, out = machine.execute("kubectl -n happiest-portal exec deploy/happiest-portal -- "
                                  "wget -qO- -T 5 http://happier-daemon.${ns}.svc.cluster.local:7003/pairing")
        check(rc == 0 and '"state"' in out, f"the portal reaches the pairing port of a daemon: {out.strip()}")
        rc, out = machine.execute("kubectl -n happiest-portal exec deploy/happiest-portal -- "
                                  f"wget -qO- -T 5 http://{daemon_ip}:7001/status")
        check(rc != 0, "the portal cannot reach the proxy port of a daemon")
        portal_ip = json.loads(machine.succeed("kubectl -n happiest-portal get pods -o json"))["items"][0]["status"]["podIP"]
        code = machine.succeed(f"curl -s -o /dev/null -w '%{{http_code}}' -m 5 http://{portal_ip}:8080/happiest/").strip()
        check(code == "401", f"the portal without a token: HTTP {code}")
        rc, _ = machine.execute(f"kubectl -n ${ns} exec intruder -- nc -z -w 3 {portal_ip} 8080")
        check(rc != 0, "only the Envoy namespace reaches the portal (not a pod of a user)")
        machine.succeed("kubectl -n ${ns} delete pod intruder --wait=false")

    with subtest("SIGTERM"):
        t0 = time.time()
        machine.succeed("${daemon} sh -c 'kill -TERM $(cat /tmp/held.pid)'")
        ok = gone("happiest.dev/session=held", 10)
        took = time.time() - t0
        print(machine.execute("${daemon} cat /tmp/held.log")[1])
        check(ok, f"SIGTERM: the session pod is gone after {took:.1f} s")

    with subtest("SIGKILL"):
        start_held("kill")
        machine.succeed("${daemon} sh -c 'kill -KILL $(cat /tmp/kill.pid)'")
        ok = gone("happiest.dev/session=kill", 40)
        check(ok, "SIGKILL: the reaper removes the session pod")

    with subtest("a new daemon pod"):
        start_held("old")
        machine.succeed("kubectl -n ${ns} rollout restart deploy/happier-daemon-${user}")
        machine.wait_until_succeeds(
            "kubectl -n ${ns} rollout status deploy/happier-daemon-${user} --timeout=10s", timeout=300)
        check(gone("happiest.dev/session=old", 60), "the reaper of the new daemon pod removes the pods of the old one")

    # ADR-0014: the Claude token from a Happier saved secret. The daemon gives it to happiest-launch as an environment
    # variable (VM test happier-secrets); the launcher gives it to the proxy, not to the session pod. The daemon pod is
    # new here (subtest before), thus no fake-anthropic runs.
    with subtest("the Claude token from a Happier saved secret"):
        machine.succeed("${daemon} sh -c 'nohup fake-anthropic --listen 127.0.0.1:48000 --expect-token sk-ant-oat01-saved >/dev/null 2>/tmp/fake2.log &'")
        time.sleep(1)
        s = launch("Sess_T", ["model", "env HAPPIEST_CLAUDE_TOKEN"], env="HAPPIEST_CLAUDE_TOKEN=sk-ant-oat01-saved")
        model, inpod = (s.get("replies", []) + ["", ""])[:2]
        check(model.startswith("HTTP 200") and "setup-token-ok" in model,
              f"the proxy sends the token of the saved secret upstream: {model[:80]}")
        check("oat01" not in inpod, f"the session pod does not get the token: {inpod[:40]!r}")
        status = machine.succeed("${daemon} wget -qO- http://127.0.0.1:7001/status")
        check('"claudeTokenSource":"session"' in status and "oat01" not in status, f"/status: {status.strip()}")
        check(gone("happiest.dev/session", 30), "the session pod is gone")

    with subtest("leftovers"):
        left = pods("app.kubernetes.io/component=session")
        check(left == [], f"no session pods left: {[p['metadata']['name'] for p in left]}")
        print(machine.execute("kubectl -n ${ns} logs deploy/happier-daemon-${user} -c proxy")[1])

    # happiest remove (plan 02, "Onboarding"): the volumes have Retain (happiest setup sets it); k3s deletes the PVC
    # of a user that goes away from the Nix list (VM test k3s-prune). The data must stay until happiest remove.
    with subtest("remove"):
        def pvs():
            out = json.loads(machine.succeed("kubectl get pv -o json"))["items"]
            return {p["spec"]["claimRef"]["name"]: p for p in out
                    if p["spec"].get("claimRef", {}).get("namespace") == "${ns}"}
        before = pvs()
        check(len(before) == 3, f"three volumes of the user: {sorted(before)}")
        check(all(p["spec"]["persistentVolumeReclaimPolicy"] == "Retain" for p in before.values()),
              "the StorageClass of happiest gives the volumes the reclaim policy Retain")
        paths = {c: p["spec"].get("hostPath", {}).get("path") or p["spec"].get("local", {}).get("path")
                 for c, p in before.items()}
        print(f"volume paths: {paths}")
        machine.succeed("${daemon} sh -c 'echo keep > /claude-sessions/marker'")
        # As k3s does it when the user goes away from the manifest: the PVCs and the Deployment are deleted.
        machine.succeed("kubectl -n ${ns} delete deployment happier-daemon-${user} --wait=false")
        machine.succeed("kubectl -n ${ns} delete pvc happiest-claude-${user} --wait=false")
        machine.wait_until_succeeds(
            "test -z \"$(kubectl -n ${ns} get pvc happiest-claude-${user} --ignore-not-found -o name)\"", timeout=120)
        released = pvs().get("happiest-claude-${user}")
        check(released is not None and released["status"]["phase"] == "Released",
              "Retain: the volume stays after k3s deletes its PVC")
        claude_path = paths.get("happiest-claude-${user}")
        check(claude_path is not None and machine.execute(f"test -e {claude_path}/marker")[0] == 0,
              f"Retain: the data stays on the host ({claude_path})")
        out = machine.succeed("happiest remove --user ${user} --yes 2>&1")
        print(out)
        left = pvs()
        check(left == {}, f"happiest remove deletes the volumes: {sorted(left)}")
        for c, path in paths.items():
            if path:
                machine.wait_until_fails(f"test -e {path}", timeout=120)
        check(True, "happiest remove deletes the data on the host")
        rest = machine.succeed("kubectl -n ${ns} get all,pvc,secret,sa,role,rolebinding,networkpolicy,resourcequota,service "
                               "-l happiest.dev/user=${user} -o name").strip()
        check(rest == "", f"nothing of the user is left: {rest!r}")

    print("\n=== RESULTS ===\n" + "\n".join(results))
    failed = [r for r in results if r.startswith("FAIL")]
    assert not failed, f"{len(failed)} failed:\n" + "\n".join(failed)
  '';
}
