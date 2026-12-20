# The NixOS module of happiest for a host with k3s (plan 09, "A NixOS module of happiest"): gVisor as a runtime of the
# containerd of k3s with its RuntimeClass, the manifest of lib.mkK3sManifest in the manifests directory of k3s, and the
# images in its images directory. The module does not enable k3s, and it makes no Secret (`happiest setup`, out of
# band). A cluster with its own way to apply manifests uses lib.mkK3sManifest directly.
{ mkK3sManifest }:
{
  config,
  lib,
  pkgs,
  ...
}:
let
  cfg = config.services.happiest;
  manifest = mkK3sManifest ({ inherit pkgs; } // cfg.settings);
  runscConfig = pkgs.writeText "runsc.toml" ''
    [runsc_config]
      systemd-cgroup = "true"
  '';
  # k3s reads config-v3.toml.tmpl for containerd 2. services.k3s.containerdConfigTemplate writes config.toml.tmpl.
  containerdTemplate = pkgs.writeText "config-v3.toml.tmpl" ''
    {{ template "base" . }}

    [plugins.'io.containerd.cri.v1.runtime'.containerd.runtimes.runsc]
      runtime_type = "io.containerd.runsc.v1"

    [plugins.'io.containerd.cri.v1.runtime'.containerd.runtimes.runsc.options]
      TypeUrl = "io.containerd.runsc.v1.options"
      ConfigPath = "${runscConfig}"
  '';
in
{
  options.services.happiest = {
    enable = lib.mkEnableOption "happiest on the k3s of this host";
    settings = lib.mkOption {
      type = lib.types.attrsOf lib.types.anything;
      default = { };
      example = lib.literalExpression ''
        {
          users = [ "sven" ];
          portal.enable = false;
          funnel.enable = true;
        }
      '';
      description = ''
        The arguments of lib.mkK3sManifest of the happiest flake (without pkgs): the users, the instance, the
        build machines, the work funnel and the other options of the manifest.
      '';
    };
    gvisor.enable = lib.mkOption {
      type = lib.types.bool;
      default = true;
      description = ''
        Add runsc (gVisor) as a runtime of the containerd of k3s, and the RuntimeClass `gvisor`. Set it to false
        when the host has them from another module.
      '';
    };
    manifest = lib.mkOption {
      type = lib.types.package;
      readOnly = true;
      description = "The manifest of this host (the result of lib.mkK3sManifest).";
    };
  };

  config = lib.mkIf cfg.enable {
    assertions = [
      {
        assertion = config.services.k3s.enable;
        message = "services.happiest needs services.k3s.enable (a server node).";
      }
    ];
    services.happiest.manifest = manifest;
    services.k3s = {
      images = manifest.images;
      manifests = {
        happiest.source = manifest;
      }
      // lib.optionalAttrs cfg.gvisor.enable {
        happiest-gvisor.content = {
          apiVersion = "node.k8s.io/v1";
          kind = "RuntimeClass";
          metadata.name = "gvisor";
          handler = "runsc";
        };
      };
    };
    systemd.services.k3s.path = lib.mkIf cfg.gvisor.enable [ pkgs.gvisor ];
    systemd.tmpfiles.rules = lib.mkIf cfg.gvisor.enable [
      "d /var/lib/rancher/k3s/agent/etc/containerd 0755 root root - -"
      "L+ /var/lib/rancher/k3s/agent/etc/containerd/config-v3.toml.tmpl - - - - ${containerdTemplate}"
    ];
  };
}
