# VM test: what the auto-deploy of k3s (the way of dc1: files in /var/lib/rancher/k3s/server/manifests) does with
# objects that go away from a manifest file, or with a manifest file that goes away. `happiest remove` and the removal
# of a user from the Nix list depend on it (plan 02, "Onboarding"). The test records the behaviour; it does not fail
# on it, so that the log answers the question for each k3s version.
{ pkgs }:
let
  dir = "/var/lib/rancher/k3s/server/manifests";
  obj = kind: name: extra: builtins.toJSON ({
    apiVersion = "v1";
    inherit kind;
    metadata = {
      inherit name;
      namespace = "default";
    };
  } // extra);
  pvc = obj "PersistentVolumeClaim" "data" {
    spec = {
      accessModes = [ "ReadWriteOnce" ];
      resources.requests.storage = "1Mi";
    };
  };
  cm = name: obj "ConfigMap" name { data.x = "1"; };
  full = pkgs.writeText "full.yaml" "${cm "keep"}\n---\n${cm "dropped"}\n---\n${pvc}\n";
  less = pkgs.writeText "less.yaml" "${cm "keep"}\n";
  other = pkgs.writeText "other.yaml" "${cm "whole"}\n";
in
pkgs.testers.runNixOSTest {
  name = "k3s-prune";
  nodes.machine = {
    virtualisation = {
      memorySize = 2048;
      cores = 2;
    };
    environment.systemPackages = [ pkgs.kubectl ];
    environment.sessionVariables.KUBECONFIG = "/etc/rancher/k3s/k3s.yaml";
    services.k3s = {
      enable = true;
      role = "server";
      disable = [
        "metrics-server"
        "servicelb"
        "traefik"
        "local-storage"
        "coredns"
      ];
      images = [ pkgs.k3s.airgap-images ];
    };
  };
  testScript = ''
    import time

    def exists(kind, name):
        return machine.succeed(f"kubectl get {kind} {name} --ignore-not-found -o name").strip() != ""

    def wait_for(cond, seconds=90):
        for _ in range(seconds):
            if cond():
                return True
            time.sleep(1)
        return False

    machine.wait_for_unit("k3s")
    machine.wait_until_succeeds("kubectl get --raw /readyz", timeout=180)
    machine.succeed("cp ${full} ${dir}/t.yaml && cp ${other} ${dir}/other.yaml")
    assert wait_for(lambda: exists("pvc", "data") and exists("cm", "dropped") and exists("cm", "whole")), "not applied"
    print("RESULT applied: cm keep, cm dropped, pvc data, cm whole")

    # Objects go away from a file.
    machine.succeed("cp ${less} ${dir}/t.yaml")
    wait_for(lambda: not exists("cm", "dropped"), 60)
    print(f"RESULT object removed from the file: ConfigMap deleted by k3s = {not exists('cm', 'dropped')}")
    print(f"RESULT object removed from the file: PVC deleted by k3s = {not exists('pvc', 'data')}")
    print(f"RESULT the remaining object stays = {exists('cm', 'keep')}")

    # A file goes away.
    machine.succeed("rm ${dir}/other.yaml")
    wait_for(lambda: not exists("cm", "whole"), 60)
    print(f"RESULT file removed: its ConfigMap deleted by k3s = {not exists('cm', 'whole')}")
  '';
}
