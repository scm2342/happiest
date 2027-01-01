# VM test with k3s and gVisor (plan 03, level "VM (k3s)"; plan 04, K0-2). It applies the real manifest
# (lib.mkK3sManifest) with test images: the daemon container idles (no network for Happier), the test starts
# happiest-launch in it, as the Happier daemon will. Each launch makes a session pod under gVisor with acp-bridge and
# the stub agent. No network, no Claude, no Happier (K0-1, K0-3).
{
  pkgs,
  lib,
  manifest,
  manifestNext,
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
    nix-ro = podVariant "nix-ro" (
      p:
      setSpec {
        volumes = p.spec.volumes ++ [
          {
            name = "nix";
            persistentVolumeClaim = {
              claimName = "happiest-nix-${user}";
              readOnly = true;
            };
          }
        ];
      } p
    );
    nix-rw = podVariant "nix-rw" (
      p:
      setSpec {
        volumes = p.spec.volumes ++ [
          {
            name = "nix";
            persistentVolumeClaim.claimName = "happiest-nix-${user}";
          }
        ];
      } p
    );
    # ADR-0015: one workspace; the old PVC only with subPath.
    two-workspaces = podVariant "two-workspaces" (
      p:
      setSpec {
        volumes = p.spec.volumes ++ [
          {
            name = "ws";
            persistentVolumeClaim.claimName = "happiest-ws-${user}-w1";
          }
        ];
      } p
    );
    old-without-subpath = podVariant "old-without-subpath" (
      p:
      setSpec {
        containers = [
          ((lib.head p.spec.containers) // {
            volumeMounts = [
              {
                name = "workspaces";
                mountPath = "/workspaces";
              }
            ];
          })
        ];
      } p
    );
    # Plan 06: the state of the work funnel is only for the container funnel.
    funnel-pvc = podVariant "funnel-pvc" (
      p:
      setSpec {
        volumes = p.spec.volumes ++ [
          {
            name = "funnel";
            persistentVolumeClaim.claimName = "happiest-funnel-${user}";
          }
        ];
      } p
    );
    # A pod in the namespace of the second instance (refused there: a token for the k8s API).
    next-token = podVariant "next-token" (
      p:
      p
      // {
        metadata = p.metadata // {
          namespace = "happiest-next-${user}";
        };
        spec = p.spec // {
          automountServiceAccountToken = true;
        };
      }
    );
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
  # ADR-0019: the provisioner of the second instance, with tokens of jwt-test-issuer (in place of Keycloak).
  issuer = "https://dc1.example.org/kc/realms/happiest";
  provisionAs = "--as=system:serviceaccount:happiest-next-portal:happiest-provision";
  templateCount = builtins.length (builtins.fromJSON manifestNext.provisionTemplate);
  # Objects that the admission policy happiest-next-provisioner refuses (the user carol exists then).
  provisionCase = name: obj: pkgs.writeText "provision-${name}.json" (builtins.toJSON obj);
  carolLabels = {
    "app.kubernetes.io/name" = "happiest";
    "happiest.dev/user" = "carol";
  };
  provisionCases = {
    role-extra = provisionCase "role-extra" (
      let
        r = lib.findFirst (d: d.kind == "Role") null (builtins.fromJSON manifestNext.provisionTemplate);
        rr = builtins.fromJSON (lib.replaceStrings [ "zzuserzz" ] [ "carol" ] (builtins.toJSON r));
      in
      rr
      // {
        rules = rr.rules ++ [
          {
            apiGroups = [ "" ];
            resources = [ "secrets" ];
            verbs = [ "get" ];
          }
        ];
      }
    );
    other-image = provisionCase "other-image" {
      apiVersion = "apps/v1";
      kind = "Deployment";
      metadata = {
        name = "intruder";
        namespace = "happiest-next-carol";
        labels = carolLabels;
      };
      spec = {
        selector.matchLabels.x = "y";
        template = {
          metadata.labels.x = "y";
          spec = {
            serviceAccountName = "happier-session";
            containers = [
              {
                name = "c";
                image = "docker.io/library/busybox:latest";
              }
            ];
          };
        };
      };
    };
    other-namespace = provisionCase "other-namespace" {
      apiVersion = "v1";
      kind = "Namespace";
      metadata = {
        name = "evil-mallory";
        labels = carolLabels // {
          "happiest.dev/user" = "mallory";
        };
      };
    };
    # A new PVC that selects a volume (for example the volume of another user): refused; an update may only keep the
    # volume that the binder set.
    pvc-volume = provisionCase "pvc-volume" {
      apiVersion = "v1";
      kind = "PersistentVolumeClaim";
      metadata = {
        name = "intruder";
        namespace = "happiest-next-carol";
        labels = carolLabels;
      };
      spec = {
        storageClassName = "happiest-next-retain";
        accessModes = [ "ReadWriteOnce" ];
        resources.requests.storage = "1Gi";
        volumeName = "pv-of-another-user";
      };
    };
    role-kube-system = provisionCase "role-kube-system" {
      apiVersion = "rbac.authorization.k8s.io/v1";
      kind = "Role";
      metadata = {
        name = "happier-daemon";
        namespace = "kube-system";
        labels = carolLabels;
      };
      rules = [ ];
    };
  };
  daemon = "kubectl -n ${ns} exec deploy/happier-daemon-${user} -c daemon --";
  # With stdin (to write files into the pod).
  # Environments (plan 02): a workspace with a .envrc that builds a tool through the Nix builder of the user (no
  # network: a derivation without nixpkgs), and one with a .envrc that fails.
  envrc = pkgs.writeText "envrc" ''
    export HAPPIEST_ENV_TEST=from-envrc
    nix build --out-link .direnv/envtool --impure --file ./tool.nix
    PATH_add "$PWD/.direnv/envtool/bin"
  '';
  toolNix = pkgs.writeText "tool.nix" ''
    derivation {
      name = "envtool";
      system = builtins.currentSystem;
      builder = "/bin/sh";
      PATH = "/bin";
      args = [ "-c" "mkdir -p $out/bin; echo '#!/bin/sh' > $out/bin/envtool; echo 'echo tool-ok' >> $out/bin/envtool; chmod +x $out/bin/envtool" ];
    }
  '';
  badEnvrc = pkgs.writeText "bad-envrc" ''
    echo "this .envrc fails" >&2
    exit 3
  '';
  # Spike F0-5 (subtest "worktrees"): the .envrc of a repository with task worktrees. Each checkout gets its name in a
  # variable, its own tool link (a GC root) and a marker below its root, as the devshell of Magrathea makes the link
  # third_party/nebula and its caches below PRJ_ROOT.
  wtEnvrc = pkgs.writeText "wt-envrc" ''
    export HAPPIEST_WT="$(basename "$PWD")"
    # The same value in each checkout (as CGO_ENABLED=0 of Magrathea): it must stay after a change of the checkout.
    export HAPPIEST_SAME=same
    nix build --out-link .direnv/envtool --impure --file ./tool.nix
    PATH_add "$PWD/.direnv/envtool/bin"
    mkdir -p .cache
    echo "$PWD" > .cache/loaded-by
  '';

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
      diskSize = 12288;
      cores = 4;
    };
    # git-test-server on the VM, for the pods (the proxy in the daemon pod).
    # The Syncthing of the "laptop" (on the VM) for the sync of a workspace: 22001.
    # jwt-test-issuer (the JWKS for the provisioner of the second instance): 48020.
    networking.firewall.allowedTCPPorts = [
      48010
      22001
      48020
    ];
    environment.systemPackages = [
      pkgs.kubectl
      happiest
      pkgs.git
      pkgs.syncthing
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
    import base64, json, shlex, time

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

    def launch(session_id, prompts, extra="", env="", cwd="/workspaces/p1"):
        args = " ".join("--prompt " + shlex.quote(p) for p in prompts)
        envs = env + (f" HAPPIER_SESSION_ID={shlex.quote(session_id)} " if session_id else " ")
        cmd = (f"cd {cwd} && {envs}acp-smoke --cwd {cwd} --timeout 5m {extra} {args}"
               f" -- happiest-launch 2>/tmp/launch.log")
        rc, out = machine.execute(f"${daemon} sh -c {shlex.quote(cmd)}", timeout=600)
        print(machine.execute("${daemon} cat /tmp/launch.log")[1])
        try:
            return json.loads(out)
        except Exception:
            print(f"no JSON (rc {rc}): {out}")
            return {"error": "no JSON", "replies": []}

    def start_held(session_id, cwd="/workspaces/p1", env=""):
        # stdin stays open (sleep), as Happier keeps the pipe open while a session runs. All output away from
        # kubectl exec, else it waits for the background processes.
        cmd = (f"cd {cwd} && (sleep 3600 </dev/null 2>/dev/null | {env} HAPPIER_SESSION_ID={session_id}"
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
    try:
        machine.wait_until_succeeds(
            "kubectl -n ${ns} rollout status deploy/happier-daemon-${user} --timeout=10s", timeout=400)
    finally:
        # The Syncthing of the daemon pod (container sync): its log, for the diagnosis of a start that fails.
        print(machine.execute("kubectl -n ${ns} logs deploy/happier-daemon-${user} -c sync --tail=40; "
                              "kubectl -n ${ns} logs deploy/happier-daemon-${user} -c sync --previous --tail=40")[1])
    daemon_ip = pods("app.kubernetes.io/component=daemon")[0]["status"]["podIP"]
    # The Nix builder of the user puts the closure of the session image into the store of the user; then the
    # launcher mounts the store into the session pods (plan 02, "Environments").
    machine.wait_until_succeeds(
        "kubectl -n ${ns} rollout status deploy/happiest-nix-${user} --timeout=10s", timeout=400)
    print(machine.execute("kubectl -n ${ns} logs deploy/happiest-nix-${user} -c seed")[1])
    nix_ip = pods("app.kubernetes.io/component=nix")[0]["status"]["podIP"]

    with subtest("manifest"):
        pvcs = json.loads(machine.succeed("kubectl -n ${ns} get pvc -o json"))["items"]
        check(all(p["status"]["phase"] == "Bound" for p in pvcs) and len(pvcs) == 5,
              f"five PVCs bound through local-path (with the state of the work funnel): {[p['metadata']['name'] for p in pvcs]}")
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
        rc, out = create("${policyCases.nix-ro}")
        check(rc == 0, f"a session pod can mount the Nix store of its user read-only: {out.strip()}")
        for name, case in [("no-gvisor", "${policyCases.no-gvisor}"), ("secret-volume", "${policyCases.secret-volume}"),
                           ("other-image", "${policyCases.other-image}"), ("other-pvc", "${policyCases.other-pvc}"),
                           ("token", "${policyCases.token}"), ("nix-rw", "${policyCases.nix-rw}"),
                           ("two-workspaces", "${policyCases.two-workspaces}"),
                           ("funnel-pvc", "${policyCases.funnel-pvc}"),
                           ("old-without-subpath", "${policyCases.old-without-subpath}")]:
            rc, out = create(case)
            check(rc != 0 and "happiest-session-pods" in out, f"the policy refuses a pod ({name}): {out.strip()[:160]}")
        rc, out = create("${policyCases.other-ns}")
        check(rc != 0 and "forbidden" in out.lower(), f"the daemon cannot make pods in the namespace of another user: {out.strip()[:160]}")
        for verb, where in [("get secrets", "${ns}"), ("delete persistentvolumeclaims", "${ns}"),
                            ("get pods", "${otherNs}"), ("delete pods", "${otherNs}"),
                            ("patch deployments/happiest-portal", "happiest-portal"),
                            ("create persistentvolumeclaims", "${otherNs}"), ("create deployments", "${ns}")]:
            ans = machine.execute(f"kubectl auth can-i {verb} {shlex.quote('${daemonAs}')} -n {where}")[1].strip()
            check(ans == "no", f"the daemon cannot: {verb} in {where} ({ans})")

    with subtest("a second instance"):
        def names(path):
            docs = [json.loads(d) for d in open(path).read().split("\n---\n") if d.strip()]
            return {(d["kind"], d["metadata"].get("namespace", ""), d["metadata"]["name"]) for d in docs}
        same = names("${manifest}") & names("${manifestNext}")
        check(same == set(), f"no object of the two instances has the same name: {sorted(same)}")
        out = machine.succeed("kubectl apply -f ${manifestNext}")
        print(out)
        check(all(l.rstrip().endswith("created") for l in out.splitlines() if l.strip()),
              "the second instance changes no object of the first one (each object is created)")
        machine.wait_until_succeeds("kubectl -n happiest-next-${user} get serviceaccount happier-daemon-${user}", timeout=120)
        # The API server applies a new admission policy after some seconds.
        probe = ("kubectl --as=system:serviceaccount:happiest-next-${user}:happier-daemon-${user} "
                 "create --dry-run=server -f ${policyCases.next-token} 2>&1")
        machine.wait_until_fails(probe, timeout=120)
        rc, out = machine.execute(probe)
        check(rc != 0 and "'happiest-next-session-pods'" in out and "'happiest-session-pods'" not in out,
              f"in the second instance only its own policy applies: {out.strip()[:200]}")
        rc, out = machine.execute(f"kubectl {shlex.quote('${daemonAs}')} create --dry-run=server -f ${policyCases.token} 2>&1")
        check(rc != 0 and "'happiest-session-pods'" in out and "'happiest-next-session-pods'" not in out,
              f"in the first instance only its own policy applies: {out.strip()[:200]}")
        labels = json.loads(machine.succeed("kubectl get ns happiest-next-${user} -o json"))["metadata"]["labels"]
        check(labels.get("happiest.dev/instance") == "happiest-next", f"the namespace has the label of its instance: {labels}")

    # ADR-0019: the parts of a user at the first portal login, in the second instance.
    with subtest("provisioning at the first login"):
        machine.succeed("jwt-test-issuer keygen --kid k1 /tmp/k1.pem && jwt-test-issuer keygen --kid k1 /tmp/forger.pem")
        machine.succeed("systemd-run --unit jwt-test-issuer jwt-test-issuer serve --listen :48020 /tmp/k1.pem")
        machine.wait_until_succeeds("curl -sf http://127.0.0.1:48020/jwks")
        try:
            for d in ("happiest-provision", "happiest-portal"):
                machine.wait_until_succeeds(f"kubectl -n happiest-next-portal rollout status deploy/{d} --timeout=10s", timeout=300)
        finally:
            print(machine.execute("kubectl -n happiest-next-portal get pods -o wide; "
                                  "kubectl -n happiest-next-portal logs deploy/happiest-provision --tail=20")[1])

        def mint(u, key="/tmp/k1.pem", groups=("happiest-users",), ttl="1h"):
            g = " ".join(f"--group {x}" for x in groups)
            return machine.succeed(f"jwt-test-issuer mint --key {key} --issuer ${issuer} --client happiest-next-portal "
                                   f"--user {u} {g} --ttl {ttl}").strip()

        def pod_ip(app):
            pods = json.loads(machine.succeed(f"kubectl -n happiest-next-portal get pods -l app.kubernetes.io/component={app} -o json"))
            return pods["items"][0]["status"]["podIP"]

        prov, portal = pod_ip("provision"), pod_ip("portal")

        def provision(tok):
            code = machine.succeed(f"curl -s -o /tmp/prov.out -w '%{{http_code}}' -m 90 -X POST "
                                   f"-H 'Authorization: Bearer {tok}' http://{prov}:8080/provision").strip()
            return code, machine.succeed("cat /tmp/prov.out").strip()

        def namespaces():
            return set(machine.succeed("kubectl get ns -o name").split())

        before = namespaces()
        for what, tok, want in [("a forged token", mint("carol", key="/tmp/forger.pem"), "401"),
                                ("an expired token", mint("carol", ttl="-1m"), "401"),
                                ("a token without the group", mint("carol", groups=()), "403"),
                                ("a bad user name", mint("Carol.x"), "403")]:
            code, body = provision(tok)
            check(code == want and namespaces() == before, f"{what} makes nothing: HTTP {code} {body[:80]}")

        tok = mint("carol")
        body = machine.succeed(f"curl -s -m 120 -H 'Authorization: Bearer {tok}' http://{portal}:8080/happiest-next/")
        check("no happiest daemon" not in body and ("being made" in body or "Your daemon" in body),
              "the first login in the portal makes the daemon of carol")
        print(machine.execute("kubectl -n happiest-next-portal logs deploy/happiest-provision --tail=20")[1])
        after = namespaces()
        check(after - before == {"namespace/happiest-next-carol"} and before <= after,
              f"only the namespace of carol is new: {sorted(after - before)}")
        ann = json.loads(machine.succeed("kubectl get ns happiest-next-carol -o json"))["metadata"].get("annotations", {})
        check(ann.get("happiest.dev/provisioned") == "complete", f"the namespace of carol is complete: {ann}")
        kinds = "serviceaccounts,roles,rolebindings,resourcequotas,persistentvolumeclaims,deployments,services,networkpolicies,configmaps"
        objs = machine.succeed(f"kubectl -n happiest-next-carol get {kinds} -l happiest.dev/user=carol -o name").split()
        check(len(objs) + 1 == ${toString templateCount}, f"the objects of the template ({len(objs)} + the namespace = ${toString templateCount}): {objs}")
        others = machine.succeed(f"kubectl get {kinds} -A -l happiest.dev/user=carol -o jsonpath='{{range .items[*]}}{{.metadata.namespace}} {{end}}'").split()
        check(set(others) == {"happiest-next-carol"}, f"no object of carol is outside its namespace: {set(others)}")

        versions = machine.succeed(f"kubectl -n happiest-next-carol get {kinds} -o jsonpath='{{range .items[*]}}{{.metadata.resourceVersion}} {{end}}'")
        code, body = provision(tok)
        check(code == "200" and '"exists"' in body, f"a second login: {code} {body}")
        check(versions == machine.succeed(f"kubectl -n happiest-next-carol get {kinds} -o jsonpath='{{range .items[*]}}{{.metadata.resourceVersion}} {{end}}'"),
              "a second login changes nothing")

        code, body = provision(mint("${user}"))
        nsj = json.loads(machine.succeed("kubectl get ns happiest-next-${user} -o json"))
        managers = {f.get("manager") for f in nsj["metadata"].get("managedFields", [])}
        check(code == "200" and '"exists"' in body and "happiest-provision" not in managers
              and "happiest.dev/provisioned" not in nsj["metadata"].get("annotations", {}),
              f"the namespace of a user in the Nix list stays as it is: {body} {managers}")

        for case, f in [("a Role with one more rule", "${provisionCases.role-extra}"),
                        ("another image", "${provisionCases.other-image}"),
                        ("a namespace of another instance", "${provisionCases.other-namespace}"),
                        ("a Role in kube-system", "${provisionCases.role-kube-system}"),
                        ("a PVC with a volume", "${provisionCases.pvc-volume}")]:
            rc, out = machine.execute(f"kubectl {shlex.quote('${provisionAs}')} apply --server-side --force-conflicts "
                                      f"--field-manager happiest-provision --dry-run=server -f {f} 2>&1")
            check(rc != 0 and "happiest-next-provisioner" in out, f"the policy refuses {case}: {out.strip()[:180]}")

        try:
            machine.wait_until_succeeds("kubectl -n happiest-next-carol rollout status deploy/happier-daemon-carol --timeout=10s", timeout=300)
            check(True, "the daemon of carol runs")
        except Exception:
            print(machine.execute("kubectl -n happiest-next-carol get pods,events -o wide")[1])
            check(False, "the daemon of carol runs")

        # The update of the provisioned users (plan 02, "Provisioning at the first login"): a new template and a
        # restart of the provisioner change the objects of carol; the user of the Nix list and the data stay.
        pvc_uids = machine.succeed("kubectl -n happiest-next-carol get pvc -o jsonpath='{range .items[*]}{.metadata.name}={.metadata.uid} {end}'")
        cm = json.loads(machine.succeed("kubectl -n happiest-next-portal get configmap happiest-provision-template -o json"))
        tmpl = json.loads(cm["data"]["template.json"])
        for o in tmpl:
            if o["kind"] == "Deployment" and o["metadata"]["name"] == "happier-daemon-zzuserzz":
                o["metadata"].setdefault("annotations", {})["happiest.dev/vmtest"] = "template-v2"
        cm["data"]["template.json"] = json.dumps(tmpl)
        doc = json.dumps({"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": cm["metadata"]["name"],
                          "namespace": "happiest-next-portal"}, "data": cm["data"]})
        machine.succeed("echo " + base64.b64encode(doc.encode()).decode() + " | base64 -d > /tmp/template-v2.json")
        machine.succeed("kubectl apply -f /tmp/template-v2.json")
        machine.succeed("kubectl -n happiest-next-portal rollout restart deploy/happiest-provision")
        machine.wait_until_succeeds("kubectl -n happiest-next-portal rollout status deploy/happiest-provision --timeout=10s", timeout=300)
        try:
            machine.wait_until_succeeds("kubectl -n happiest-next-carol get deploy happier-daemon-carol "
                                        "-o jsonpath='{.metadata.annotations.happiest\\.dev/vmtest}' | grep -q template-v2", timeout=120)
            check(True, "a restart of the provisioner applies the new template to carol")
        except Exception:
            check(False, "a restart of the provisioner applies the new template to carol")
        plog = machine.execute("kubectl -n happiest-next-portal logs deploy/happiest-provision --tail=20")[1]
        print(plog)
        check("msg=updated" in plog and "user=carol" in plog, "the provisioner logs the update of carol")
        sven = json.loads(machine.succeed("kubectl -n happiest-next-${user} get deploy happier-daemon-${user} -o json"))
        check("happiest.dev/vmtest" not in sven["metadata"].get("annotations", {})
              and "happiest-provision" not in json.dumps(sven["metadata"].get("managedFields", [])),
              "the user of the Nix list is not touched by the update")
        check(pvc_uids == machine.succeed("kubectl -n happiest-next-carol get pvc -o jsonpath='{range .items[*]}{.metadata.name}={.metadata.uid} {end}'"),
              f"the volumes of carol stay the same objects: {pvc_uids.strip()}")
        machine.succeed("kubectl delete ns happiest-next-carol --wait=false")
        machine.succeed("systemctl stop jwt-test-issuer")
        machine.succeed("kubectl delete -f ${manifestNext} --wait=false")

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
            "mcp hostmcp session_status_get",
            "ls /claude",
            "connect " + daemon_ip + ":7001",
            "model",
            "model /v1/files",
            "env CLAUDE_CODE_OAUTH_TOKEN",
            "env ANTHROPIC_BASE_URL",
            "read /var/run/happiest/claude/token",
            "mcp hostmcp session_spawn_new",
            "mcp hostmcp -list",
            "read /claude/skills/hello/SKILL.md",
            "model",
            "mcp hostmcp get_host_word",
            'mcp hostmcp session_spawn_new {"backendTargetKey":"acpBackend:happiest","directory":"/workspaces/p1",'
            '"environmentVariables":{"HAPPIEST_FUNNEL_TICKET":"forged"},"profileId":"p1"}',
            'mcp hostmcp session_spawn_new {"agentId":"claude"}',
        ]
        s = launch("Sess_A", prompts, "--mcp-http hostmcp=http://127.0.0.1:47999/mcp")
        print(json.dumps(s, indent=1))
        rep = s.get("replies", []) + [""] * len(prompts)
        echo, kernel, write, ident, token, sid, satoken, mcp, ls, proxy = rep[:10]
        model, refused, oauth, baseurl, setup, spawn, tools, skill, limited = rep[10:19]
        notable, spawned, builtin = rep[19:22]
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
        # Questions 38 and 69: all tools of the table of happiest by default, each with its check.
        check("not permitted" in spawn and "SPAWNED" not in spawn,
              f"MCP: happiest-proxy refuses session_spawn_new without a target backend: {spawn[:120]}")
        check(sorted(tools.split(" ", 1)[-1].split(",")) == ["session_spawn_new", "session_status_get"],
              f"MCP: tools/list shows only the tools of the table: {tools}")
        check("not permitted" in notable and "HOSTWORD" not in notable,
              f"MCP: a tool that is not in the table is refused: {notable[:120]}")
        check(spawned.startswith("SPAWNED ") and "acpBackend:happiest" in spawned and "/workspaces/p1" in spawned
              and "environmentVariables" not in spawned and "forged" not in spawned and "profileId" not in spawned,
              f"MCP: a spawn of the backend happiest passes without the environment and the profile of the caller: {spawned[:200]}")
        check("not permitted" in builtin and "SPAWNED" not in builtin,
              f"MCP: a spawn of a built-in agent is refused: {builtin[:120]}")
        mcplog = machine.succeed("${daemon} cat /tmp/mcp.log")
        print(mcplog)
        check(mcplog.count("tools/call session_spawn_new") == 1 and "forged" not in mcplog
              and "get_host_word" not in mcplog,
              "MCP: only the permitted calls reached the MCP server, without the fields of the caller")
        check(ls.split() == [".happiest-managed.json", "CLAUDE.md", "skills", "stub-sessions"],
              f"Claude configuration directory of the session, with the configuration of the user: {ls!r}")
        check(limited.startswith("HTTP 403") and "limit of model requests" in limited,
              f"/model: the limit for each session (modelLimits.perSession = 1): {limited[:120]}")
        check(skill.endswith("skill-from-nix"), f"a skill of the Nix configuration (ConfigMap) in the session: {skill!r}")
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

    # The work funnel (plan 06, step F2): the service in the daemon pod, the routes of the proxy, the role of a session.
    with subtest("work funnel"):
        fn = "${daemon} happiest-funnel --project p1"
        machine.wait_until_succeeds("${daemon} test -S /run/happiest/funnel-local.sock", timeout=120)
        machine.succeed(f"{fn} init p1")
        # The subtest gives one session two tasks: no limit for the implementer (the default is 1).
        machine.succeed(f"{fn} config set roles.implementer.tasks_per_session 0")
        for title in ("first", "second"):
            machine.succeed(f"{fn} create task --title {title} --role implementer --accept ok")
        machine.succeed(f"{fn} mark-ready T-0001")
        machine.succeed(f"{fn} mark-ready T-0002")
        approve = '{"task":"T-0002","commit":"abc1234def"}'
        forged = ('post /funnel/mcp X-Happiest-Role:verifier X-Happiest-Session-Id:Sess_V '
                  '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"approve","arguments":' + approve + '}}')
        prompts = [
            "mcp funnel -list",
            "mcp funnel next_item",
            'mcp funnel heartbeat {"task":"T-0001"}',
            'mcp funnel ask {"item":"T-0001","question":"which?","options":["a","b"],"guess":"a","blocking":true}',
            'mcp funnel heartbeat {"task":"T-0002"}',
            'mcp funnel submit {"task":"T-0002","branch":"happiest/T-0002","commit":"abc1234def","tests":"go test ok"}',
            "mcp funnel approve " + approve,
            forged,
            "post /funnel/hook/SessionStart {}",
            "post /funnel/hook/Stop {}",
            "mcp hostmcp -list",
            "mcp hostmcp session_status_get",
            "mcp hostmcp session_spawn_new",
            "post /mcp/x/1/ {}",
        ]
        # The role comes from a ticket of the service (question 80), as the dispatcher gets one; a role in the
        # environment of the launcher is ignored.
        tk = machine.succeed(f"{fn} ticket implementer").strip()
        s = launch("Sess_I", prompts, "--mcp-http hostmcp=http://127.0.0.1:47999/mcp",
                   env=f"HAPPIEST_FUNNEL_TICKET={tk} HAPPIEST_FUNNEL_ROLE=verifier")
        rep = s.get("replies", []) + [""] * len(prompts)
        print(json.dumps(rep, indent=1))
        (tools, nxt, hb1, ask, hb2, submit, appr, forge, start, stop, htools, hword, hspawn, mcproute) = rep[:14]
        check(not s.get("error"), f"the session with a role ran: {s.get('error', 'ok')}")
        check(tools.startswith("TOOLS ") and "next_item" in tools and "approve" not in tools and "answer" not in tools,
              f"the MCP server funnel shows the tools of the role: {tools}")
        check('"T-0001"' in nxt and "worktree" in nxt, f"next_item gives the first task: {nxt[:120]}")
        check(not hb1.startswith(("TOOLERR", "ERR")), f"heartbeat: {hb1[:80]}")
        check('"T-0002"' in ask and not ask.startswith("TOOLERR"),
              f"a blocking ask parks the first task and gives the second: {ask[:160]}")
        check(not submit.startswith(("TOOLERR", "ERR")), f"submit with a commit ID: {submit[:80]}")
        check(appr.startswith("TOOLERR") and "refused" in appr, f"the service refuses a tool outside may: {appr[:120]}")
        check("isError" in forge and "refused" in forge, f"forged identity headers do not change the role: {forge[:200]}")
        check(start.startswith("HTTP 200") and "additionalContext" in start and "implementer" in start,
              f"the hook SessionStart gives the brief of the role: {start[:120]}")
        about = start[start.find("About this sandbox"):]
        print(about)
        check("About this sandbox" in start and "happiest/" in about and "Nix: " in about,
              f"the hook SessionStart tells the session about its sandbox (git, builds): {about[:160]}")
        check(stop.startswith("HTTP 200") and "block" not in stop, f"the hook Stop without work: {stop[:120]}")
        check(htools.strip() == "TOOLS", f"a session with a role sees no tool of Happier outside its list: {htools!r}")
        check("not permitted" in hword and "not permitted" in hspawn,
              f"a session with a role cannot call other tools of Happier: {hword[:60]} / {hspawn[:60]}")
        check(mcproute.startswith("HTTP 403"), f"the route /mcp reaches only ports that the launcher permitted: {mcproute[:60]}")

        prompts = ["mcp funnel next_item", "mcp funnel approve " + approve,
                   'mcp funnel integrated {"task":"T-0002","commit":"fff0000aaa"}']
        tk = machine.succeed(f"{fn} ticket verifier").strip()
        v = launch("Sess_V", prompts, env=f"HAPPIEST_FUNNEL_TICKET={tk}")
        rep = v.get("replies", []) + [""] * 3
        print(json.dumps(rep, indent=1))
        check('"T-0002"' in rep[0] and not rep[1].startswith("TOOLERR") and not rep[2].startswith("TOOLERR"),
              f"the verifier takes the task, approves and integrates it: {[r[:60] for r in rep[:3]]}")
        out = machine.succeed(f"{fn} --json show T-0002")
        check('"state": "done"' in out and '"integrated_commit": "fff0000aaa"' in out, "the task is done, with the new commit")
        out = machine.succeed(f"{fn} inbox")
        check("Q-0001" in out and "[blocking]" in out, f"the blocking question is in the inbox: {out.strip()[:120]}")
        machine.succeed(f"{fn} answer Q-0001 b")
        out = machine.succeed(f"{fn} --json show T-0001")
        check('"state": "ready"' in out, "the answer puts the parked task back to ready")
        commits = machine.execute("kubectl -n ${ns} exec deploy/happier-daemon-${user} -c funnel -- "
                                  "git -C /var/lib/happiest-funnel/p1 log --format=%s%n%b")[1]
        print(commits)
        check("Funnel-Session: Sess_I" in commits and "Funnel-Role: implementer" in commits,
              "one commit for each operation, with the session and the role in the trailers")

        # A session that the user starts in the project, without a ticket, gets the role inbox (question 80).
        u = launch("Sess_U", ["mcp funnel -list", "post /funnel/hook/Stop {}"])
        rep = u.get("replies", []) + [""] * 2
        check(rep[0].startswith("TOOLS ") and "answer" in rep[0] and "next_item" not in rep[0],
              f"a session of the user in the project has the tools of the role inbox: {rep[0][:160]}")
        check(rep[1].startswith("HTTP 200") and "block" not in rep[1], f"the Stop hook of inbox never blocks: {rep[1][:80]}")
        # A forged ticket gives no role, not inbox.
        f = launch("Sess_F", ["mcp funnel -list"], env="HAPPIEST_FUNNEL_TICKET=forged")
        rep = f.get("replies", []) + [""]
        check(rep[0] == "ERR:no such server", f"a session with a forged ticket gets no MCP server funnel: {rep[0]}")
        # A session outside a project has no role.
        n = launch("Sess_N", ["mcp funnel -list", 'post /funnel/mcp {"jsonrpc":"2.0","id":1,"method":"tools/list"}',
                              "post /funnel/hook/Stop {}",
                              'mcp hostmcp session_spawn_new {"backendTargetKey":"acpBackend:happiest","directory":"/workspaces/p1"}',
                              'mcp hostmcp session_message_send {"sessionId":"Sess_I","message":"x"}',
                              'mcp hostmcp session_transcript_get {"sessionId":"Sess_I"}'],
                   "--mcp-http hostmcp=http://127.0.0.1:47999/mcp", cwd="/tmp")
        rep = n.get("replies", []) + [""] * 6
        check(rep[0] == "ERR:no such server", f"a session without a role gets no MCP server funnel: {rep[0]}")
        check(rep[1].startswith("HTTP 403"), f"a session without a role cannot use the route /funnel/mcp: {rep[1][:60]}")
        check(rep[2] == "HTTP 200 {}", f"a session without a role gets an empty hook answer: {rep[2]}")
        # Questions 69 and 80: the checks of the tools of Happier with the service.
        check("not permitted" in rep[3] and "inbox" in rep[3],
              f"MCP: a spawn into a project of the work funnel is refused: {rep[3][:160]}")
        check("not permitted" in rep[4] and "implementer" in rep[4],
              f"MCP: a message to a session that had a role (the service knows it) is refused: {rep[4][:160]}")
        check("not permitted" in rep[5], f"MCP: a read of a session that had a role is refused: {rep[5][:160]}")
        # Question 97: the session of the user reads a session that had a role in its project, and only reads it.
        u2 = launch("Sess_U", ['mcp hostmcp session_transcript_get {"sessionId":"Sess_I"}',
                               'mcp hostmcp session_message_send {"sessionId":"Sess_I","message":"x"}',
                               'mcp funnel sessions {}',
                               'model',
                               'mcp funnel budget {"window":"cost","amount":0.01}'],
                    "--mcp-http hostmcp=http://127.0.0.1:47999/mcp")
        rep = u2.get("replies", []) + [""] * 5
        print(f"inbox reads: {rep}")
        check(rep[0] != "" and "not permitted" not in rep[0] and not rep[0].startswith("ERR"),
              f"MCP: the role inbox reads a session of its project: {rep[0][:160]}")
        check("not permitted" in rep[1], f"MCP: the role inbox sends no message to a session with a role: {rep[1][:160]}")
        check("Sess_I" in rep[2] and "implementer" in rep[2], f"the tool sessions lists the sessions: {rep[2][:200]}")
        # Question 98: the proxy counts the tokens of the model answer of the session for the project (the fake
        # provider answers with 1000 input and 500 output tokens of Opus 5.5: 0.014 dollars), and the budget of the
        # cost stops the agents.
        check(rep[3].startswith("HTTP 200"), f"the model request of the session of the user: {rep[3][:120]}")
        check('"limit":0.01' in rep[4].replace(" ", ""), f"the role inbox sets the budget of the cost: {rep[4][:200]}")
        machine.wait_until_succeeds(f"{fn} budget | grep -E '^  inbox +1 +1000 '", timeout=60)
        out = machine.succeed(f"{fn} budget")
        print(out)
        check("the agents are stopped" in out and "claude-opus-5-5" in out, "the budget of the cost stops the agents")
        out = machine.succeed(f"{fn} budget cost off")
        check("the agents are stopped" not in out, "without the budget of the cost the agents run again")
        roles = machine.execute("kubectl -n ${ns} exec deploy/happier-daemon-${user} -c funnel -- "
                                "cat /var/lib/happiest-funnel/p1/sessions/roles.json")[1]
        print(f"roles: {roles}")
        check('"Sess_I": "implementer"' in roles and '"Sess_U": "inbox"' in roles and "Sess_F" not in roles,
              f"the service keeps the bound roles: {roles}")

        # Question 119: a session of the user becomes the updates session: it reads, it changes nothing, also after a
        # resume.
        w = launch("Sess_W", ["mcp funnel start_updates {}", "mcp funnel progress {}",
                              'mcp funnel settings {"key":"progress_report","value":"off"}'])
        rep = w.get("replies", []) + [""] * 3
        check("updates session" in rep[0], f"start_updates gives the brief: {rep[0][:160]}")
        check('"running"' in rep[1], f"the updates session reads the progress: {rep[1][:160]}")
        check("may not call settings" in rep[2], f"the updates session changes no setting: {rep[2][:160]}")
        w = launch("Sess_W", ["mcp funnel -list", "post /funnel/hook/SessionStart {}"])
        rep = w.get("replies", []) + [""] * 2
        check("progress" in rep[0] and "answer" not in rep[0] and "settings" not in rep[0],
              f"after a resume the session has the tools of the role updates: {rep[0][:200]}")
        check("You are the updates session" in rep[1], f"after a resume it gets its brief: {rep[1][:200]}")

        # A restart of the proxy: the service gets the new (empty) list; the lease gets the grace time, not an end.
        machine.succeed(f"{fn} config set leases.grace 20s")
        tk = machine.succeed(f"{fn} ticket implementer").strip()
        bg = (f"cd /workspaces/p1 && (HAPPIEST_FUNNEL_TICKET={tk} HAPPIER_SESSION_ID=Sess_R acp-smoke --cwd /workspaces/p1"
              " --timeout 5m --prompt " + shlex.quote("mcp funnel next_item") + " --prompt "
              + shlex.quote('mcp funnel heartbeat {"task":"T-0001"}') + " --prompt permit"
              " -- happiest-launch >/tmp/r.json 2>/tmp/r.log &) </dev/null >/dev/null 2>&1")
        machine.succeed(f"${daemon} sh -c {shlex.quote(bg)}")
        machine.wait_until_succeeds(f"{fn} --json show T-0001 | grep -q '\"session\": \"Sess_R\"'", timeout=180)
        machine.succeed("kubectl -n ${ns} exec deploy/happier-daemon-${user} -c proxy -- kill 1")
        machine.wait_until_succeeds("${daemon} wget -qO- http://127.0.0.1:7001/healthz", timeout=120)
        time.sleep(3)
        out = machine.succeed(f"{fn} --json show T-0001")
        check('"session": "Sess_R"' in out, "after the restart of the proxy the lease stays for the grace time")
        time.sleep(25)
        out = machine.succeed(f"{fn} --json show T-0001")
        check('"state": "ready"' in out and "went away" in out, "after the grace time the task is ready again")
        print(machine.execute("kubectl -n ${ns} logs deploy/happier-daemon-${user} -c funnel --tail=30")[1])
        gone("happiest.dev/session", 60)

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
        rc, _ = machine.execute(f"kubectl -n ${ns} exec intruder -- nc -z -w 3 {nix_ip} 7004")
        check(rc != 0, "an other pod cannot reach the Nix builder")
        rc, _ = machine.execute(f"kubectl -n ${ns} exec intruder -- nc -z -w 3 {daemon_ip} 7005")
        check(rc != 0, "an other pod cannot reach the metrics port")
        for port in (22000, 8384):
            rc, _ = machine.execute(f"kubectl -n ${ns} exec intruder -- nc -z -w 3 {daemon_ip} {port}")
            check(rc != 0, f"an other pod cannot reach the Syncthing of the daemon (port {port})")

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

    with subtest("environments"):
        out = machine.succeed("${daemon} ls /nix-user/nix/var/happiest/seeded").strip()
        check(out.endswith("-closure-info"), f"the builder wrote the marker of the session image: {out}")
        machine.succeed("${daemon} mkdir -p /workspaces/env1/sub /workspaces/env2")
        # Not through the input of `kubectl exec -i`: it sometimes loses the data, and the file is then empty (seen
        # 2026-12-31: an empty .envrc, thus a session without its environment).
        def put_file(src, dest):
            data = machine.succeed(f"base64 -w0 {src}").strip()
            machine.succeed("${daemon} sh -c " + shlex.quote(f"echo {data} | base64 -d > {dest} && test -s {dest}"))

        put_file("${envrc}", "/workspaces/env1/.envrc")
        put_file("${toolNix}", "/workspaces/env1/tool.nix")
        put_file("${badEnvrc}", "/workspaces/env2/.envrc")

        def env_state(pod):
            for _ in range(600):
                for state in ("ready", "failed", "none"):
                    if machine.execute(f"kubectl -n ${ns} exec {pod} -- test -e /tmp/happiest-env/{state}")[0] == 0:
                        return state
                time.sleep(1)
            return "timeout"

        def in_session(pod, command):
            return machine.execute(f"kubectl -n ${ns} exec {pod} -- bash -c {shlex.quote(command)} 2>&1")

        # A build in the builder pod itself (gVisor; the patch of Nix for its pseudoterminal, nix/images.nix).
        rc, out = machine.execute("kubectl -n ${ns} exec deploy/happiest-nix-${user} -c nix -- sh -c "
                                  + shlex.quote("cd /tmp && nix build --impure --no-link --print-out-paths --expr "
                                  + "'derivation { name = \"diag\"; system = builtins.currentSystem; builder = \"/bin/sh\"; PATH = \"/bin\"; args = [ \"-c\" \"echo hi > $out\" ]; }' 2>/dev/null"))
        check(rc == 0 and out.strip().startswith("/nix/store/"), f"a build in the builder pod under gVisor: {out.strip()[-160:]}")
        # Nix must accept the home directory of the builder: else it cannot make its cache directory, and the builder
        # uses no binary cache (seen on a host with Nix 2.35: each package was built from source).
        rc, out = machine.execute("kubectl -n ${ns} exec deploy/happiest-nix-${user} -c nix -- sh -c "
                                  + shlex.quote("nix config show 2>&1 >/dev/null; mkdir -p \"$HOME/.cache/nix\" && echo cache-ok"))
        check("not owned" not in out and "cache-ok" in out, f"Nix accepts the home directory of the builder: {out.strip()[-200:]!r}")
        # The session starts in a sub folder: direnv finds the .envrc above it.
        start_held("env1", "/workspaces/env1/sub")
        pod = pods("happiest.dev/session=env1")[0]["metadata"]["name"]
        state = env_state(pod)
        print(in_session(pod, "cat /tmp/happiest-env/log; cat /tmp/happiest-nix.log")[1])
        print(in_session(pod, "echo HOME=$HOME; ls -la /tmp /tmp/happiest-env \"$HOME\" /workspaces/env1 /workspaces/env1/.direnv; cat /tmp/happiest-env/env.sh")[1])
        print(machine.execute("kubectl -n ${ns} logs deploy/happiest-nix-${user} -c nix --tail=30")[1])
        check(state == "ready", f"the environment of .envrc is ready: {state}")
        rc, out = in_session(pod, 'nix config show 2>&1 >/dev/null; mkdir -p "$HOME/.cache/nix" && echo cache-ok')
        check("not owned" not in out and "cache-ok" in out, f"Nix accepts the home directory of a session: {out.strip()[-200:]!r}")
        # A repository in a directory of another owner (the mount point of a workspace on some storage): git and
        # Nix (libgit2) refuse it without this setting. The test cannot make such a directory in the pod; it checks
        # that the setting is there.
        rc, out = in_session(pod, "git config --global --get-all safe.directory")
        check(rc == 0 and out.split() == ["*"], f"a session has safe.directory for git and Nix: {out.strip()!r}")
        rc, out = in_session(pod, '. "$CLAUDE_ENV_FILE"; envtool; echo "$HAPPIEST_ENV_TEST"')
        check(rc == 0 and out.split() == ["tool-ok", "from-envrc"],
              f"a Bash command of Claude gets the tool and the variable of .envrc: {out.strip()!r}")
        rc, out = in_session(pod, "touch /nix/store/x")
        check(rc != 0, f"the session pod cannot write the store: {out.strip()[:80]}")
        rc, out = in_session(pod, "readlink -f /workspaces/env1/.direnv/envtool")
        check(rc == 0 and out.strip().startswith("/nix/store/"), f"the GC root of the tool is in the workspace: {out.strip()}")
        roots = machine.execute("kubectl -n ${ns} exec deploy/happiest-nix-${user} -- ls /nix/var/nix/gcroots/auto")[1].split()
        check(len(roots) >= 1, f"the builder knows the root in the workspace: {roots}")
        machine.succeed("${daemon} sh -c 'kill -TERM $(cat /tmp/env1.pid)'")
        gone("happiest.dev/session=env1", 30)

        start_held("env2", "/workspaces/env2")
        pod = pods("happiest.dev/session=env2")[0]["metadata"]["name"]
        state = env_state(pod)
        check(state == "failed", f"a .envrc that fails: {state}")
        rc, out = in_session(pod, '. "$CLAUDE_ENV_FILE"; echo cmd-ok')
        check(rc == 0 and "cmd-ok" in out and "failed" in out,
              f"the session works, and a command tells that the environment failed: {out.strip()!r}")
        ready = machine.execute(f"curl -sf -m 3 http://{pods('happiest.dev/session=env2')[0]['status']['podIP']}:7002/ready")[0]
        check(ready == 0, "the session pod stays ready")
        machine.succeed("${daemon} sh -c 'kill -TERM $(cat /tmp/env2.pid)'")
        gone("happiest.dev/session=env2", 30)

        start_held("env0")
        pod = pods("happiest.dev/session=env0")[0]["metadata"]["name"]
        check(env_state(pod) == "none", "a workspace without .envrc gets nothing (question 34)")
        machine.succeed("${daemon} sh -c 'kill -TERM $(cat /tmp/env0.pid)'")
        gone("happiest.dev/session=env0", 30)

    # Spike F0-5 (plan 06, "Code"; plans/spikes/worktree-env.md): one session does two tasks in sequence, each in its
    # own git worktree. For each task it changes into the worktree and runs happiest-env-load there; each Bash command
    # of Claude then runs the file of CLAUDE_ENV_FILE first (in_session does the same).
    with subtest("worktrees"):
        g = "git -c user.name=t -c user.email=t@t"
        machine.succeed("${daemon} mkdir -p /workspaces/wt")
        put_file("${wtEnvrc}", "/workspaces/wt/.envrc")
        put_file("${toolNix}", "/workspaces/wt/tool.nix")
        machine.succeed("${daemon} sh -c " + shlex.quote(
            f"cd /workspaces/wt && git init -q -b main && printf '.direnv/\\n.cache/\\n' > .gitignore"
            f" && git add . && {g} commit -qm init"))
        start_held("wt", "/workspaces/wt")
        pod = pods("happiest.dev/session=wt")[0]["metadata"]["name"]
        check(env_state(pod) == "ready", "worktrees: the start directory (the main checkout) has its environment")
        wt = "/workspaces/wt/.w"
        # Step F6: the session makes the worktrees with the command setup of the answer of next_item (happiest-task).
        ident = "export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@t GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@t; "
        for task in ("T-0001", "T-0002"):
            rc, out = in_session(pod, f"happiest-task worktree --from main {wt}/{task} happiest/{task} happiest/integration")
            print(out)
            check(rc == 0 and f"next: cd {wt}/{task}" in out, f"worktrees: happiest-task makes the worktree of {task} in the session pod")
        rc, out = in_session(pod, "cd /workspaces/wt && grep -x .w/ .git/info/exclude && git status --porcelain && git branch --list happiest/integration")
        check(rc == 0 and out.split() == [".w/", "happiest/integration"],
              f"worktrees: .w is excluded, the main checkout is clean, the base branch exists: {out.split()}")
        # A command of Claude has the environment of acp-bridge: the session entry exports NIX_REMOTE (the builder) before
        # it starts acp-bridge. A shell of kubectl exec does not have it.
        nr = "export NIX_REMOTE=unix:///tmp/nix/daemon.sock; "
        for task in ("T-0001", "T-0002"):
            rc, out = in_session(pod, nr + f'. "$CLAUDE_ENV_FILE"; cd {wt}/{task} && time happiest-env-load; cat /tmp/happiest-env/log')
            print(out)
            check(rc == 0 and env_state(pod) == "ready", f"worktrees: happiest-env-load in {task} (from the shell of the task before)")
            rc, out = in_session(pod, nr + f'. "$CLAUDE_ENV_FILE"; cd {wt}/{task} && echo "$HAPPIEST_WT $HAPPIEST_SAME"; envtool; command -v envtool;'
                                 ' cat .cache/loaded-by; echo "$PATH"')
            lines = out.split("\n")
            print(out)
            check(rc == 0 and lines[0] == f"{task} same" and lines[1] == "tool-ok" and lines[2] == f"{wt}/{task}/.direnv/envtool/bin/envtool"
                  and lines[3] == f"{wt}/{task}", f"worktrees: the next command of Claude has the environment of {task}")
            if task == "T-0002":
                check("T-0001" not in lines[4] and "/workspaces/wt/.direnv" not in lines[4],
                      f"worktrees: the environment of the task before is unloaded: {lines[4]}")
            rc, out = in_session(pod, f"cd {wt}/{task} && echo {task} > work.txt && git add work.txt && {g} commit -qm {task}"
                                 " && git log --oneline -1 && git branch --show-current")
            check(rc == 0 and out.strip().endswith(f"happiest/{task}"), f"worktrees: a commit in {task} from the session pod: {out.strip()!r}")
        rc, out = in_session(pod, "readlink -f /workspaces/wt/.direnv/envtool /workspaces/wt/.w/T-0001/.direnv/envtool"
                             " /workspaces/wt/.w/T-0002/.direnv/envtool")
        check(rc == 0 and len([p for p in out.split() if p.startswith("/nix/store/")]) == 3,
              f"worktrees: each checkout has its own tool link: {out.split()}")
        roots = machine.succeed("kubectl -n ${ns} exec deploy/happiest-nix-${user} -c nix -- sh -c"
                                " 'for r in /nix/var/nix/gcroots/auto/*; do readlink $r; done'").split()
        print(roots)
        check(all(any(r == f"{wt}/{t}/.direnv/envtool" for r in roots) for t in ("T-0001", "T-0002")),
              f"worktrees: the builder has a GC root in each worktree: {roots}")
        # Step F6: the verifier puts the commit of T-0001 onto the target branch and removes the worktree of the task.
        rc, out = in_session(pod, ident + f"happiest-task integrate --from main {wt}/_integration-happiest-integration"
                             f" happiest/integration $(git -C {wt}/T-0001 rev-parse HEAD) 'T-0001: work'"
                             " && git -C /workspaces/wt show happiest/integration:work.txt")
        print(out)
        check(rc == 0 and "commit " in out and out.strip().endswith("T-0001"),
              f"worktrees: happiest-task integrates T-0001 onto happiest/integration in the session pod: {out.strip()!r}")
        rc, out = in_session(pod, f"happiest-task remove {wt}/T-0001 >/dev/null && cd /workspaces/wt && git worktree list && git status --porcelain")
        check(rc == 0 and "T-0001" not in out and "_integration" in out,
              f"worktrees: the session removes the worktree of a done task: {out.strip()!r}")
        machine.succeed("${daemon} sh -c 'kill -TERM $(cat /tmp/wt.pid)'")
        gone("happiest.dev/session=wt", 30)

    # Git through happiest-proxy (plan 02, "Git"; questions 35 to 37): the token from a saved secret goes to the proxy,
    # the session pod has only git configuration, and the push filter permits only refs/heads/happiest/.
    with subtest("git"):
        machine.succeed("mkdir -p /srv/git && git init -q --bare -b main /srv/git/repo.git"
                        " && git -C /srv/git/repo.git config http.receivepack true"
                        " && git clone -q /srv/git/repo.git /tmp/seed && cd /tmp/seed && echo hi > README"
                        " && git add README && git -c user.name=t -c user.email=t@t commit -qm init && git push -q origin HEAD:main")
        machine.succeed("systemd-run --unit git-test-server git-test-server --listen :48010 --root /srv/git"
                        " --user tester --token gitea-secret --git ${pkgs.git}/bin/git")
        machine.wait_until_succeeds("curl -sf -u tester:gitea-secret 'http://127.0.0.1:48010/repo.git/info/refs?service=git-upload-pack' >/dev/null")

        def git_in(pod, command):
            return machine.execute(f"kubectl -n ${ns} exec {pod} -- bash -c {shlex.quote(command)} 2>&1")

        start_held("git0", env="")
        pod = pods("happiest.dev/session=git0")[0]["metadata"]["name"]
        rc, out = git_in(pod, "cd /tmp && git clone https://git.test/repo.git r0")
        check(rc != 0 and "HAPPIEST_GIT_TOKEN_TEST" in out, f"without a saved secret: a clear message: {out.strip()[-200:]}")
        machine.succeed("${daemon} sh -c 'kill -TERM $(cat /tmp/git0.pid)'")
        gone("happiest.dev/session=git0", 30)

        start_held("git1", env="HAPPIEST_GIT_TOKEN_TEST=tester:gitea-secret")
        pod = pods("happiest.dev/session=git1")[0]["metadata"]["name"]
        rc, out = git_in(pod, "cd /tmp && git clone -q https://git.test/repo.git r && cat r/README")
        check(rc == 0 and out.strip().endswith("hi"), f"clone through the proxy with the token of the user: {out.strip()[-200:]}")
        rc, out = git_in(pod, "cd /tmp && git clone -q gitea@git.test:repo.git rs && cat rs/README")
        check(rc == 0 and out.strip().endswith("hi"), f"clone with the SSH URL of a host whose user is not git: {out.strip()[-200:]}")
        rc, out = git_in(pod, "cd /tmp/r && git checkout -qb happiest/t && echo x > f && git add f"
                              " && git commit -qm t && git log -1 --format=%an/%ae && git push -q origin happiest/t")
        check(rc == 0 and "${user}/${user}@happiest" in out, f"commit and push to happiest/t: {out.strip()[-200:]}")
        rc, out = git_in(pod, "cd /tmp/r && git push origin HEAD:main")
        check(rc != 0 and "push refused for refs/heads/main" in out, f"the push filter refuses main: {out.strip()[-200:]}")
        rc, out = git_in(pod, "cd /tmp/r && git push origin HEAD:refs/tags/v1")
        check(rc != 0 and "push refused" in out, f"the push filter refuses a tag: {out.strip()[-120:]}")
        branches = machine.succeed("git -C /srv/git/repo.git for-each-ref --format='%(refname)'").split()
        check(sorted(branches) == ["refs/heads/happiest/t", "refs/heads/main"], f"the host has main and happiest/t only: {branches}")
        rc, out = git_in(pod, "env; cat /proc/1/environ 2>/dev/null | tr '\\0' '\\n'")
        check("gitea-secret" not in out, "the session pod does not have the git token")
        status = machine.succeed("${daemon} wget -qO- http://127.0.0.1:7001/status")
        check('"gitTokens":["test"]' in status and "gitea-secret" not in status, f"/status names the host, not the token: {status.strip()}")
        machine.succeed("${daemon} sh -c 'kill -TERM $(cat /tmp/git1.pid)'")
        gone("happiest.dev/session=git1", 30)
        print(machine.execute("journalctl -u git-test-server --no-pager | tail -20")[1])
        mx = machine.succeed("${daemon} wget -qO- http://127.0.0.1:7005/metrics")
        print(mx)
        check('happiest_git_requests_total{host="test",result="refused_push",user="${user}"} 2' in mx
              and 'result="git-receive-pack"' in mx and 'happiest_claude_token{user="${user}"} 1' in mx,
              "the metrics count the git requests and show the Claude token")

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

    # Workspaces (ADR-0015, question 29): happiest-workspace in the terminal of the daemon pod makes the PVC and adds it
    # to the Deployments of the daemon and of the Nix builder. A session pod mounts only its workspace.
    with subtest("workspaces"):
        out = machine.succeed("${daemon} happiest-workspace new w1 --size 1Gi 2>&1")
        print(out)
        time.sleep(3)
        for d in ("happier-daemon-${user}", "happiest-nix-${user}"):
            machine.wait_until_succeeds(f"kubectl -n ${ns} rollout status deploy/{d} --timeout=10s", timeout=400)
        out = machine.succeed("${daemon} happiest-workspace list")
        print(out)
        check("w1" in out and "Bound" in out and "true" in out, "happiest-workspace list shows the new workspace, mounted")
        rc, out = machine.execute("${daemon} sh -c 'echo from-daemon > /workspaces/w1/f && ls /workspaces'")
        check(rc == 0 and "w1" in out.split() and "p1" in out.split(), f"the daemon pod sees all workspaces: {out.split()}")
        nix = "kubectl -n ${ns} exec deploy/happiest-nix-${user} -c nix --"
        rc, _ = machine.execute(f"{nix} test -e /workspaces/w1/f")
        check(rc == 0, "the Nix builder sees the new workspace (the GC roots of nix-direnv)")
        rc, _ = machine.execute(f"{nix} touch /workspaces/w1/g")
        check(rc != 0, "the Nix builder cannot write the workspace")
        rc, out = machine.execute("${daemon} happiest-workspace new p1 2>&1")
        check(rc != 0 and "exists" in out, f"a name of a directory of the old volume is refused: {out.strip()[-120:]}")

        def ws_session(sid, cwd):
            start_held(sid, cwd)
            pod = pods(f"happiest.dev/session={sid}")[0]["metadata"]["name"]
            rc, out = machine.execute(f"kubectl -n ${ns} exec {pod} -- sh -c "
                                      + shlex.quote("pwd; ls /workspaces | tr '\n' ' '; echo; echo s > ./from-session && echo w-ok") + " 2>&1")
            machine.succeed(f"${daemon} sh -c 'kill -TERM $(cat /tmp/{sid}.pid)'")
            gone(f"happiest.dev/session={sid}", 30)
            return [x.strip() for x in out.strip().split("\n")]

        out = ws_session("ws1", "/workspaces/w1")
        print(out)
        check(out[:3] == ["/workspaces/w1", "w1", "w-ok"], f"a session in w1 sees only w1 and writes there: {out}")
        check(machine.succeed("${daemon} cat /workspaces/w1/from-session").strip() == "s", "the daemon sees the file of the session")
        out = ws_session("ws0", "/workspaces/p1")
        check(out[:3] == ["/workspaces/p1", "p1", "w-ok"], f"a session in the old volume sees only its directory: {out}")

        # The policy happiest-daemon-changes (server dry run: no change if a case passes by mistake).
        def as_daemon(args):
            return machine.execute(f"kubectl -n ${ns} ${daemonAs} {args} --dry-run=server 2>&1")
        def pvc(name, size="1Gi", sc="happiest-retain", ws=None):
            return json.dumps({"apiVersion": "v1", "kind": "PersistentVolumeClaim",
                               "metadata": {"name": name, "labels": {"app.kubernetes.io/component": "workspace",
                                            "happiest.dev/user": "${user}", "happiest.dev/workspace": ws or name.split("-")[-1]}},
                               "spec": {"accessModes": ["ReadWriteOnce"], "storageClassName": sc,
                                        "resources": {"requests": {"storage": size}}}})
        rc, out = machine.execute(f"echo {shlex.quote(pvc('happiest-ws-${user}-w2'))} | kubectl -n ${ns} ${daemonAs} create -f - --dry-run=server 2>&1")
        check(rc == 0, f"the daemon can make a workspace PVC: {out.strip()[-120:]}")
        for name, body in [("other name", pvc("happiest-claude-x", ws="x")), ("too large", pvc("happiest-ws-${user}-w3", size="500Gi")),
                           ("other StorageClass", pvc("happiest-ws-${user}-w4", sc="local-path"))]:
            rc, out = machine.execute(f"echo {shlex.quote(body)} | kubectl -n ${ns} ${daemonAs} create -f - --dry-run=server 2>&1")
            check(rc != 0 and "happiest-daemon-changes" in out, f"the policy refuses a PVC ({name}): {out.strip()[-140:]}")

        def patch(d, p):
            return as_daemon(f"patch deploy/{d} --type=strategic -p {shlex.quote(json.dumps(p))}")
        def tpl(spec):
            return {"spec": {"template": {"spec": spec}}}
        rc, out = patch("happier-daemon-${user}", tpl({
            "volumes": [{"name": "ws-w9", "persistentVolumeClaim": {"claimName": "happiest-ws-${user}-w9"}}],
            "containers": [{"name": "daemon", "volumeMounts": [{"name": "ws-w9", "mountPath": "/workspaces/w9"}]}]}))
        check(rc == 0, f"the daemon can add a workspace volume to its Deployment: {out.strip()[-120:]}")
        for name, d, p in [
            ("an other image", "happier-daemon-${user}", tpl({"containers": [{"name": "daemon", "image": "docker.io/library/busybox:latest"}]})),
            ("a Secret volume", "happier-daemon-${user}", tpl({"volumes": [{"name": "ws-s", "secret": {"secretName": "claude-oauth-${user}"}}]})),
            ("an other PVC", "happiest-nix-${user}", tpl({"volumes": [{"name": "ws-x", "persistentVolumeClaim": {"claimName": "happier-home-${user}"}}]})),
            ("a mount at another path", "happiest-nix-${user}", tpl({"containers": [{"name": "nix", "volumeMounts": [{"name": "ws-w1", "mountPath": "/etc/x"}]}]})),
            ("the runtime class", "happiest-nix-${user}", tpl({"runtimeClassName": None})),
            ("the command", "happiest-nix-${user}", tpl({"containers": [{"name": "nix", "command": ["/bin/sh"]}]})),
            ("the service account", "happiest-nix-${user}", tpl({"serviceAccountName": "happier-daemon-${user}"})),
        ]:
            rc, out = patch(d, p)
            check(rc != 0 and ("happiest-daemon-changes" in out or "forbidden" in out.lower()),
                  f"the policy refuses a change of the Deployment ({name}): {out.strip()[-140:]}")
        # k3s applies the manifest again (for example after a deploy): the workspace volume stays.
        machine.succeed("kubectl apply -f ${manifest}")
        vols = machine.succeed("kubectl -n ${ns} get deploy/happier-daemon-${user} -o jsonpath='{.spec.template.spec.volumes[*].name}'").split()
        check("ws-w1" in vols, f"a new apply of the manifest keeps the workspace volume: {vols}")

    # Sync of a workspace with a laptop (plan 02, "Workspaces"): Syncthing in the container sync of the daemon pod, and
    # a Syncthing on the VM as the laptop. No network: a direct address instead of discovery and relays.
    with subtest("sync with a laptop"):
        machine.succeed("mkdir -p /tmp/laptop/w1 /tmp/laptop-st")
        machine.succeed("systemd-run --unit laptop-st -E STGUIAPIKEY=laptop-key -E STNODEFAULTFOLDER=1 -E HOME=/tmp/laptop-st"
                        " syncthing serve --home /tmp/laptop-st --no-browser --no-upgrade --gui-address http://127.0.0.1:8385")
        lapc = "curl -sf -H 'X-API-Key: laptop-key'"
        lapu = "http://127.0.0.1:8385"
        lap = f"{lapc} {lapu}"
        machine.wait_until_succeeds(f"{lap}/rest/system/status", timeout=120)
        laptop_id = json.loads(machine.succeed(f"{lap}/rest/system/status"))["myID"]
        opts = json.dumps({"listenAddresses": ["tcp://0.0.0.0:22001"], "globalAnnounceEnabled": False,
                           "localAnnounceEnabled": False, "relaysEnabled": False, "urAccepted": -1})
        machine.succeed(f"{lapc} -X PATCH -d {shlex.quote(opts)} {lapu}/rest/config/options")
        if '"requiresRestart":true' in machine.succeed(f"{lap}/rest/config/restart-required").replace(" ", ""):
            machine.succeed(f"{lapc} -X POST {lapu}/rest/system/restart")
            time.sleep(3)
            machine.wait_until_succeeds(f"{lap}/rest/system/status", timeout=120)
        machine.wait_until_succeeds("${daemon} happiest-sync id", timeout=120)
        daemon_id = machine.succeed("${daemon} happiest-sync id").strip()
        check(len(daemon_id) > 50 and daemon_id != laptop_id, f"happiest-sync id gives the device ID of the daemon: {daemon_id}")
        pairing = json.loads(machine.succeed("${daemon} wget -qO- http://127.0.0.1:7003/pairing"))
        check(pairing.get("syncDeviceId") == daemon_id, f"the pairing port (the portal) shows the device ID: {pairing}")
        out = machine.succeed(f"${daemon} happiest-sync pair {laptop_id} --name laptop --address tcp://192.168.1.1:22001")
        print(out)
        machine.succeed("${daemon} sh -c 'mkdir -p /workspaces/w1/.git && echo secret > /workspaces/w1/.git/config"
                        " && echo from-daemon > /workspaces/w1/sync-me.txt'")
        out = machine.succeed("${daemon} happiest-sync share w1 laptop")
        print(out)
        dev = json.dumps({"deviceID": daemon_id, "name": "daemon", "addresses": ["dynamic"]})
        machine.succeed(f"{lapc} -X PUT -d {shlex.quote(dev)} {lapu}/rest/config/devices/{daemon_id}")
        folder = json.dumps({"id": "ws-w1", "label": "w1", "path": "/tmp/laptop/w1", "type": "sendreceive",
                             "devices": [{"deviceID": daemon_id}], "rescanIntervalS": 5})
        machine.succeed(f"{lapc} -X PUT -d {shlex.quote(folder)} {lapu}/rest/config/folders/ws-w1")
        rc, _ = machine.execute("timeout 180 sh -c 'until test -s /tmp/laptop/w1/sync-me.txt; do sleep 1; done'")
        print(machine.execute("${daemon} happiest-sync status")[1])
        print(machine.execute("kubectl -n ${ns} logs deploy/happier-daemon-${user} -c sync --tail=30")[1])
        check(rc == 0 and machine.succeed("cat /tmp/laptop/w1/sync-me.txt").strip() == "from-daemon",
              "a file of the workspace arrives on the laptop")
        check(machine.execute("test -e /tmp/laptop/w1/.git")[0] != 0, ".git of the workspace is not synced")
        machine.succeed("echo from-laptop > /tmp/laptop/w1/back.txt")
        machine.succeed(f"{lapc} -X POST '{lapu}/rest/db/scan?folder=ws-w1'")
        rc, _ = machine.execute("${daemon} timeout 120 sh -c 'until test -s /workspaces/w1/back.txt; do sleep 1; done'", timeout=150)
        check(rc == 0, "a file of the laptop arrives in the workspace")
        out = machine.succeed("${daemon} happiest-sync status")
        check("laptop" in out and "true" in out and "w1" in out, "happiest-sync status: the laptop is connected, w1 is shared")
        machine.succeed("${daemon} happiest-sync unshare w1")
        machine.succeed("systemctl stop laptop-st")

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
        check(len(before) == 6, f"six volumes of the user (one workspace, the work funnel): {sorted(before)}")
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
