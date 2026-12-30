# VM test of the build gate (plan 02, "Build gate"; plan 04, phase 2; IDEA-0010; questions 43 to 45, 48, 49): k3s with
# gVisor and the real manifest on the node `machine`, and a build machine outside the cluster on the node `remote`
# (sshd, Nix with the system feature kvm). The node `machine` uses the NixOS module of happiest (nix/module.nix, plan
# 09): gVisor, the RuntimeClass, the manifest and the images come from it. A session in a workspace on the list builds a derivation that needs kvm on
# the remote machine; a session in another workspace does not. The builder pod has no key; only the builder reaches
# the port of the gate; the limit of the user makes a queue. No network.
#
# With allBuilds (the check build-gate-all; plan 09, question 92): the machine takes each build of a workspace on the
# list, and the Nix builder of the user builds nothing. The user of the machine has no trust at its Nix daemon, as the
# user of a nixda coordinator; the machine signs its builds.
{
  pkgs,
  lib,
  manifestSettings,
  module,
  happiest,
  keys,
  allBuilds ? false,
}:
let
  user = "sven";
  ns = "happiest-${user}";
  daemon = "kubectl -n ${ns} exec deploy/happier-daemon-${user} -c daemon --";
  # The forced command of the build machine: it logs the user and whether the token came, checks the token of the
  # user authtoken (as nixbuild.net), waits for the delay of the queue check, then runs the Nix daemon.
  forced = pkgs.writeShellScript "gate-forced" ''
    tok=none
    if [ -n "''${NIXBUILDNET_TOKEN:-}" ]; then tok=set; fi
    echo "user=$USER token=$tok" >> /var/lib/gate-log/machine.log
    if [ "$USER" = authtoken ] && [ "''${NIXBUILDNET_TOKEN:-}" != nbt-test ]; then
      echo "bad token" >&2
      exit 1
    fi
    sleep "$(cat /var/lib/gate-log/delay 2>/dev/null || echo 0)"
    exec ${pkgs.nix}/bin/nix-daemon --stdio
  '';
  # Each key is good for the user authtoken (nixbuild.net does not need to know the key of a token).
  anyKey = pkgs.writeShellScript "gate-any-key" ''echo "$1 $2"'';
  # A derivation that needs kvm (as runNixOSTest); the builder pod has no kvm.
  kvmDrv =
    name:
    "derivation { name = \"${name}\"; system = builtins.currentSystem; builder = \"/bin/sh\"; requiredSystemFeatures = [ \"kvm\" ]; args = [ \"-c\" \"echo built > $out\" ]; }";
  kvmScript = ''
    with subtest("a workspace on the list"):
        print(machine.succeed("${daemon} happiest-workspace new w1 --size 1Gi 2>&1"))
        time.sleep(3)
        for d in ("happier-daemon-${user}", "happiest-nix-${user}"):
            machine.wait_until_succeeds(f"kubectl -n ${ns} rollout status deploy/{d} --timeout=10s", timeout=400)
        daemon_ip = pods("app.kubernetes.io/component=daemon")[0]["status"]["podIP"]
        pod = start_held("g1", "/workspaces/w1")["metadata"]["name"]
        rc, out = nix_build(pod, "kvm-admin")
        print(out)
        print(machine.execute("kubectl -n ${ns} exec deploy/happiest-nix-${user} -c nix -- ps -eo pid,args")[1])
        print(proxy_log()[-3000:])
        print(nix_log()[-3000:])
        print(machine_log())
        check(rc == 0 and "/nix/store/" in out, f"a derivation that needs kvm builds on the build machine: {out.strip()[-200:]}")
        check("user=builder token=none" in machine_log(), "the gate used the key of the admin (no token of the user)")
        rc, out = in_pod(pod, "cat $(NIX_REMOTE=unix:///tmp/nix/daemon.sock nix-store -q --outputs $(NIX_REMOTE=unix:///tmp/nix/daemon.sock nix-instantiate --expr " + shlex.quote(${builtins.toJSON (kvmDrv "kvm-admin")}) + "))")
        check(rc == 0 and out.strip().endswith("built"), f"the result is in the store of the user: {out.strip()[-120:]}")
        stop("g1")

    with subtest("a workspace not on the list"):
        machine.succeed("${daemon} mkdir -p /workspaces/p1")
        seen = machine_log()
        pod = start_held("g0", "/workspaces/p1")["metadata"]["name"]
        rc, out = nix_build(pod, "kvm-unlisted")
        print(out)
        check(rc != 0 and "kvm" in out, f"the build fails with the message of Nix about the missing feature: {out.strip()[-240:]}")
        check(machine_log() == seen, "nothing of it reached the build machine")
        stop("g0")

    with subtest("no key in the builder pod"):
        spec = json.loads(machine.succeed("kubectl -n ${ns} get deploy/happiest-nix-${user} -o json"))["spec"]["template"]["spec"]
        vols = [v for v in spec.get("volumes", []) if "secret" in v]
        envs = [e["name"] for c in spec["containers"] for e in c.get("env", [])]
        check(not vols and not any("TOKEN" in e or "KEY" in e for e in envs), f"no Secret and no token in the builder: {vols} {envs}")
        rc, out = machine.execute("kubectl -n ${ns} exec deploy/happiest-nix-${user} -c nix -- sh -c 'ls /var/run/happiest 2>&1; env' 2>&1")
        check("nbt" not in out and "PRIVATE KEY" not in out, "the builder environment has no credential")

    with subtest("only the builder reaches the port of the gate"):
        probe = f"timeout 5 bash -c '</dev/tcp/{daemon_ip}/7006' && echo open || echo closed"
        rc, out = machine.execute("kubectl -n ${ns} exec deploy/happiest-nix-${user} -c nix -- bash -c " + shlex.quote(probe))
        check("open" in out, f"the builder reaches the gate: {out.strip()}")
        pod = start_held("g9", "/workspaces/w1")["metadata"]["name"]
        time.sleep(5)
        rc, out = in_pod(pod, probe)
        check("closed" in out, f"a session pod does not reach the gate: {out.strip()}")
        stop("g9")

    with subtest("the token of the user"):
        pod = start_held("g2", "/workspaces/w1", env="HAPPIEST_NIXBUILD_TOKEN=nbt-test")["metadata"]["name"]
        rc, out = nix_build(pod, "kvm-token")
        print(out)
        print(machine_log())
        check(rc == 0, f"a build with the token of the user: {out.strip()[-200:]}")
        check("user=authtoken token=set" in machine_log(), "the gate used the token (user authtoken, NIXBUILDNET_TOKEN)")
        rc, out = in_pod(pod, "env")
        check("nbt-test" not in out, "the token is not in the session pod")

    with subtest("the queue at the limit of the user"):
        # buildLimits.maxParallel = 1 is the maxJobs of the entry: Nix in the builder counts the load of the entry for
        # all sessions of the user, thus a second build waits for the first one.
        remote.succeed("echo 15 > /var/lib/gate-log/delay")
        n0 = machine_log().count("user=")
        in_pod(pod, "cat > /tmp/first.nix <<'EOF'\n" + ${builtins.toJSON (kvmDrv "kvm-first")} + "\nEOF")
        machine.succeed(f"kubectl -n ${ns} exec {pod} -- sh -c " + shlex.quote(
            "cd /tmp && nohup sh -c 'NIX_REMOTE=unix:///tmp/nix/daemon.sock nix build --impure --no-link --file /tmp/first.nix"
            " > /tmp/first.log 2>&1; echo $? > /tmp/first.rc' </dev/null >/dev/null 2>&1 &"))
        remote.wait_until_succeeds(f"test $(grep -c user= /var/lib/gate-log/machine.log) -gt {n0}", timeout=60)
        start = time.time()
        rc, out = nix_build(pod, "kvm-second")
        waited = time.time() - start
        rc1, out1 = in_pod(pod, "cat /tmp/first.rc 2>/dev/null; tail -3 /tmp/first.log")
        print(out, out1)
        check(rc == 0 and out1.strip().startswith("0") and waited >= 10,
              f"a second build waits for the first one, then both end normally ({waited:.0f} s)")
        # The connection limit of the gate (4 × maxParallel) as a guard: from the builder pod (only the builder reaches
        # the gate), four connections hold the slots, a fifth waits for queueTimeout (10 s), then the gate refuses it.
        remote.succeed("echo 30 > /var/lib/gate-log/delay")
        builder = "kubectl -n ${ns} exec deploy/happiest-nix-${user} -c nix --"
        before = proxy_log().count("gate: build")
        for k in range(4):
            machine.succeed(builder + " sh -c " + shlex.quote(
                f"nohup sh -c 'sleep 45 | ssh happiest-gate-w1-m0 nix-daemon --stdio > /tmp/hold{k}.out 2>&1' </dev/null >/dev/null 2>&1 &"))
        machine.wait_until_succeeds(f"test $(kubectl -n ${ns} logs deploy/happier-daemon-${user} -c proxy | grep -c 'gate: build') -ge {before + 4}", timeout=60)
        start = time.time()
        rc, out = machine.execute(builder + " sh -c " + shlex.quote("timeout 60 ssh -x -a happiest-gate-w1-m0 nix-daemon --stdio </dev/null") + " 2>&1")
        waited = time.time() - start
        print(out)
        check(rc != 0 and "is full" in out and waited >= 9,
              f"a fifth connection waits in the queue, then the gate refuses it ({waited:.0f} s): {out.strip()[-200:]}")
        machine.wait_until_succeeds(builder + " sh -c '! pgrep -f \"[h]appiest-gate-w1\"'", timeout=120)
        remote.succeed("echo 0 > /var/lib/gate-log/delay")
        metrics = machine.succeed(f"curl -sf -m 5 http://{daemon_ip}:7005/metrics || true")
        print("\n".join(l for l in metrics.splitlines() if "build" in l))
        stop("g2")

  '';
  allScript = ''
    def drv(name, script="echo built > $out", extra="", pre=""):
        return (pre + 'derivation { name = "' + name + '"; system = builtins.currentSystem; builder = "/bin/sh"; '
                + extra + ' args = [ "-c" "' + script + '" ]; }')

    def build_expr(pod, expr, args="--no-link --print-out-paths"):
        cmd = ("cd /tmp && NIX_REMOTE=unix:///tmp/nix/daemon.sock timeout 240 nix build --impure " + args
               + f" --expr {shlex.quote(expr)}")
        rc, out = in_pod(pod, cmd)
        print(out)
        return rc, out

    def store_path(out):
        paths = [l for l in out.splitlines() if l.startswith("/nix/store/")]
        return paths[-1] if paths else ""

    def on_remote(path):
        return path != "" and remote.execute(f"test -e {path}")[0] == 0

    with subtest("all builds of a workspace on the list go to the machine"):
        print(machine.succeed("${daemon} happiest-workspace new w1 --size 1Gi 2>&1"))
        time.sleep(3)
        for d in ("happier-daemon-${user}", "happiest-nix-${user}"):
            machine.wait_until_succeeds(f"kubectl -n ${ns} rollout status deploy/{d} --timeout=10s", timeout=400)
        pod = start_held("a1", "/workspaces/w1")["metadata"]["name"]
        print(remote.succeed("sudo -u hostuser nix store info --json 2>&1 || true"))
        rc, out = build_expr(pod, drv("plain"))
        print(machine.execute("kubectl -n ${ns} exec deploy/happiest-nix-${user} -c nix -- ps -eo pid,args")[1])
        print(proxy_log()[-3000:])
        print(nix_log()[-3000:])
        print(machine_log())
        check(rc == 0 and on_remote(store_path(out)),
              f"a derivation without a feature builds on the machine: {out.strip()[-200:]}")
        check("user=hostuser token=none" in machine_log(), "the gate used the key of the admin for the user hostuser")
        check("noLocal=true" in nix_log() or '"noLocal":true' in nix_log(), "the builder got the entry and builds nothing itself")
        rc, out = in_pod(pod, f"cat {store_path(out)}")
        check(rc == 0 and out.strip().endswith("built"), f"the result is in the store of the user: {out.strip()[-120:]}")

    with subtest("a source path as an input"):
        pre = 'let src = builtins.toFile "src.txt" "from-source\n"; in '
        rc, out = build_expr(pod, drv("with-source", script="read l < ''${src}; echo $l > $out", pre=pre))
        ok = rc == 0 and on_remote(store_path(out))
        rc, text = in_pod(pod, f"cat {store_path(out)}")
        check(ok and text.strip().endswith("from-source"),
              f"the machine accepts a source path from a user without trust: {out.strip()[-200:]}")

    with subtest("a derivation that prefers a local build"):
        rc, out = build_expr(pod, drv("prefer-local", extra="preferLocalBuild = true; allowSubstitutes = false;"))
        check(rc == 0 and on_remote(store_path(out)), f"it builds on the machine: {out.strip()[-200:]}")
        # As writeText and a NixOS VM test: without this, the builder makes the input without a signature, and the
        # machine refuses it.
        local = "let a = " + drv("local-in", script="echo in > $out", extra="preferLocalBuild = true;") + "; in " + drv("local-user", script="read l < ''${a}; echo $l-used > $out")
        rc, out = build_expr(pod, local)
        check(rc == 0 and on_remote(store_path(out)), f"a build with such an input builds on the machine: {out.strip()[-200:]}")

    with subtest("a derivation that needs kvm"):
        rc, out = build_expr(pod, drv("needs-kvm", extra='requiredSystemFeatures = [ "kvm" ];'))
        check(rc == 0 and on_remote(store_path(out)), f"it builds on the machine: {out.strip()[-200:]}")

    with subtest("a build with an input that the machine built"):
        chain = "let a = " + drv("chain-a", script="echo a > $out") + "; in " + drv("NAME", script="read l < ''${a}; echo $l-NAME > $out")
        rc, out = build_expr(pod, chain.replace("NAME", "chain-b"))
        ok = rc == 0 and on_remote(store_path(out))
        rc, text = in_pod(pod, f"cat {store_path(out)}")
        check(ok and text.strip().endswith("a-chain-b"), f"the second derivation uses the result of the first: {out.strip()[-200:]}")
        # The machine loses the first result (a garbage collection). The store of the user has it, with the
        # signature of the machine: the builder gives it back for the next build.
        rc, a_path = build_expr(pod, drv("chain-a", script="echo a > $out"))
        a_path = store_path(a_path)
        b_path = store_path(out)
        print(in_pod(pod, f"NIX_REMOTE=unix:///tmp/nix/daemon.sock nix path-info --sigs {a_path}")[1])
        remote.succeed(f"nix-store --delete {b_path} {a_path}")
        check(not on_remote(a_path), "the machine does not have the first result any more")
        rc, out = build_expr(pod, chain.replace("NAME", "chain-c"))
        check(rc == 0 and on_remote(store_path(out)) and on_remote(a_path),
              f"the machine accepts its own result from the store of the user (signed): {out.strip()[-300:]}")

    with subtest("import from a derivation"):
        ifd = "import (" + drv("ifd", script="echo 42 > $out") + ")"
        rc, out = in_pod(pod, "cd /tmp && NIX_REMOTE=unix:///tmp/nix/daemon.sock timeout 240 nix eval --impure --expr " + shlex.quote(ifd))
        print(out)
        check(rc == 0 and out.strip().endswith("42"), f"the evaluation gets the result of a build on the machine: {out.strip()[-200:]}")
        stop("a1")

    with subtest("a workspace not on the list builds in the builder"):
        machine.succeed("${daemon} mkdir -p /workspaces/p1")
        seen = machine_log()
        pod = start_held("a0", "/workspaces/p1")["metadata"]["name"]
        rc, out = build_expr(pod, drv("unlisted"))
        check(rc == 0 and not on_remote(store_path(out)) and machine_log() == seen,
              f"the build runs in the builder of the user, and nothing reaches the machine: {out.strip()[-200:]}")
        rc, out = build_expr(pod, drv("unlisted-kvm", extra='requiredSystemFeatures = [ "kvm" ];'))
        check(rc != 0 and "kvm" in out, "a derivation that needs kvm fails there, as without the gate")
        stop("a0")

    with subtest("a result of the builder without a signature does not stay in the way"):
        # All workspaces of a user share one store. A result that the builder made itself (a workspace that is not on
        # the list, or before it came onto the list) has no signature: the machine refuses it as an input, and Nix does
        # not build it again. The builder drops such results at its start, but not one that a GC root keeps (direnv).
        pod = start_held("a2", "/workspaces/p1")["metadata"]["name"]
        left = drv("left", script="echo left > $out")
        rc, out = build_expr(pod, left)
        left_path = store_path(out)
        rc2, out = build_expr(pod, "let a = " + left + "; in " + drv("left-user", script="read l < ''${a}; echo $l > $out"))
        left_user = store_path(out)
        rc3, out = build_expr(pod, drv("rooted", script="echo rooted > $out"))
        rooted = store_path(out)
        check(rc == rc2 == rc3 == 0 and not on_remote(left_path), "the builder made three results itself")
        builder = "kubectl -n ${ns} exec deploy/happiest-nix-${user} -c nix --"
        machine.succeed(f"{builder} nix-store --realise {rooted} --add-root /nix/var/nix/gcroots/test-rooted")
        stop("a2")
        pod = start_held("a3", "/workspaces/w1")["metadata"]["name"]
        dep = "let a = " + left + "; in " + drv("needs-left", script="read l < ''${a}; echo $l-used > $out")
        rc, out = build_expr(pod, dep)
        check(rc != 0 and "lacks a signature" in out, f"the machine refuses the result without a signature: {out.strip()[-200:]}")
        stop("a3")
        machine.succeed("kubectl -n ${ns} rollout restart deploy/happiest-nix-${user}")
        machine.wait_until_succeeds("kubectl -n ${ns} rollout status deploy/happiest-nix-${user} --timeout=10s", timeout=400)
        print(nix_log()[-3000:])
        def in_store(path):
            return machine.execute(f"{builder} test -e {path}")[0] == 0
        kept = [in_store(p) for p in (left_path, left_user, rooted)]
        check(kept == [False, False, True],
              f"the start of the builder drops the results without a signature, not the one with a GC root: {kept}")
        pod = start_held("a4", "/workspaces/w1")["metadata"]["name"]
        rc, out = build_expr(pod, dep)
        check(rc == 0 and on_remote(store_path(out)) and on_remote(left_path),
              f"then the machine builds the input too: {out.strip()[-200:]}")
        stop("a4")

  '';
in
pkgs.testers.runNixOSTest {
  name = if allBuilds then "build-gate-all" else "build-gate";

  nodes.machine = {
    imports = [ module ];
    services.happiest = {
      enable = true;
      settings = manifestSettings;
    };
    virtualisation = {
      memorySize = 4096;
      diskSize = 12288;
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
      disable = [
        "metrics-server"
        "servicelb"
        "traefik"
      ];
      images = [ pkgs.k3s.airgap-images ];
    };
  };

  # The build machine outside the cluster (question 45).
  nodes.remote = {
    virtualisation.memorySize = 1024;
    services.openssh = {
      enable = true;
      hostKeys = [ ];
      extraConfig = ''
        HostKey /etc/ssh/gate_host_key
        AcceptEnv NIXBUILDNET_TOKEN
        Match User authtoken
          AuthorizedKeysCommand /etc/ssh/gate-any-key %t %k
          AuthorizedKeysCommandUser nobody
        Match User builder,authtoken,hostuser
          ForceCommand ${forced}
      '';
    };
    # sshd refuses a command in /nix/store (the directory is writable by the group nixbld): a copy in /etc.
    environment.etc."ssh/gate-any-key" = {
      source = anyKey;
      mode = "0755";
    };
    environment.etc."ssh/gate_host_key" = {
      source = "${keys}/host";
      mode = "0600";
    };
    users.users.builder = {
      isNormalUser = true;
      openssh.authorizedKeys.keyFiles = [ "${keys}/admin.pub" ];
    };
    users.users.authtoken.isNormalUser = true;
    # The user of the check build-gate-all: not in trusted-users.
    users.users.hostuser = {
      isNormalUser = true;
      openssh.authorizedKeys.keyFiles = [ "${keys}/admin.pub" ];
    };
    # The log of the forced command for both users: not in /tmp (fs.protected_regular in a sticky directory).
    systemd.tmpfiles.rules = [
      "d /var/lib/gate-log 0777 root root - -"
      "f /var/lib/gate-log/machine.log 0666 root root - -"
    ];
    nix.settings = {
      system-features = [
        "kvm"
        "nixos-test"
        "big-parallel"
      ];
      trusted-users = [
        "builder"
        "authtoken"
      ];
      substituters = lib.mkForce [ ];
      # The machine signs its builds and trusts its own key: the builder of a user can give a result back to it
      # (after a garbage collection of the machine).
      secret-key-files = [ "${keys}/sign" ];
      trusted-public-keys = [ (lib.removeSuffix "\n" (builtins.readFile "${keys}/sign.pub")) ];
    };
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

    def start_held(session_id, cwd, env=""):
        cmd = (f"cd {cwd} && (sleep 3600 </dev/null 2>/dev/null | {env} HAPPIER_SESSION_ID={session_id}"
               f" happiest-launch >/dev/null 2>/tmp/{session_id}.log & echo $! > /tmp/{session_id}.pid)"
               " </dev/null >/dev/null 2>&1")
        machine.succeed(f"${daemon} sh -c {shlex.quote(cmd)}")
        machine.wait_until_succeeds(
            f"kubectl -n ${ns} wait --for=condition=Ready pod -l happiest.dev/session={session_id} --timeout=10s",
            timeout=300)
        return pods(f"happiest.dev/session={session_id}")[0]

    def stop(session_id):
        machine.succeed(f"${daemon} sh -c 'kill -TERM $(cat /tmp/{session_id}.pid)'")
        gone(f"happiest.dev/session={session_id}", 30)

    def in_pod(pod, command, timeout=600):
        return machine.execute(f"kubectl -n ${ns} exec {pod} -- bash -c {shlex.quote(command)} 2>&1", timeout=timeout)

    def nix_build(pod, name):
        expr = ${builtins.toJSON (kvmDrv "NAME")}.replace("NAME", name)
        cmd = ("cd /tmp && NIX_REMOTE=unix:///tmp/nix/daemon.sock timeout 240 nix build --impure --no-link --print-out-paths"
               f" --expr {shlex.quote(expr)}")
        return in_pod(pod, cmd)

    def proxy_log():
        return machine.succeed("kubectl -n ${ns} logs deploy/happier-daemon-${user} -c proxy")

    def nix_log():
        return machine.succeed("kubectl -n ${ns} logs deploy/happiest-nix-${user} -c nix")

    def machine_log():
        return remote.succeed("cat /var/lib/gate-log/machine.log 2>/dev/null || true")

    remote.wait_for_unit("sshd")
    machine.wait_for_unit("k3s")
    machine.wait_until_succeeds("kubectl get serviceaccount default", timeout=300)
    # The module put the RuntimeClass and the manifest into the manifests directory of k3s: k3s applies them.
    machine.wait_until_succeeds("kubectl get runtimeclass gvisor", timeout=300)
    machine.wait_until_succeeds("kubectl -n ${ns} get deploy/happier-daemon-${user} deploy/happiest-nix-${user}", timeout=300)
    # The key of the admin (question 49), out of band; then a restart of the daemon pod, so that the proxy has it.
    machine.succeed("kubectl -n ${ns} create secret generic happiest-build-${user} --from-file=ssh-key=${keys}/admin")
    machine.succeed("kubectl -n ${ns} rollout restart deploy/happier-daemon-${user}")
    machine.wait_until_succeeds("kubectl -n ${ns} rollout status deploy/happier-daemon-${user} --timeout=10s", timeout=400)
    machine.wait_until_succeeds("kubectl -n ${ns} rollout status deploy/happiest-nix-${user} --timeout=10s", timeout=400)
    daemon_ip = pods("app.kubernetes.io/component=daemon")[0]["status"]["podIP"]

  ''
  + (if allBuilds then allScript else kvmScript)
  + ''
    print("\n".join(results))
    failed = [r for r in results if r.startswith("FAIL")]
    assert not failed, "\n".join(failed)
  '';
}
