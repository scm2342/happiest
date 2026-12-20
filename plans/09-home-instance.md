# 09 – The home instance: one NixOS host with nixda

Status: **draft** (2026-12-20). The first development of happiest used a k3s cluster and a configuration
repository of a company. The user takes happiest private (question 89). The new target is one NixOS machine at
the home of the user, in the configuration `~/nixos`. The same machine runs nixda (`~/plang/go/nixda`) as a hybrid
coordinator: the builds run on the host first, and an overflow goes to AWS EC2 (question 91). The first project is
Hotblack (08).

The machine does not exist in `~/nixos` yet. It is a desktop computer, approximately as the laptop `laptop1`; the
user gives the exact data later. This document does not give sizes.

happiest stays usable on a cluster with many users (question 89). This document adds a second way of delivery; it
removes nothing.

## The host

| Part | Content |
|------|---------|
| The system | NixOS from `~/nixos` (easy-hosts, sops-nix, lollypops; the install with `install-host`) |
| The network | Behind the router of the home. No public port for happiest. The mesh network of the user for SSH and `kubectl` |
| k3s | One node, server and agent. No Traefik. The network policies of k3s. The storage `local-path` |
| gVisor | `runsc` as a runtime of the containerd of k3s; the RuntimeClass `gvisor` (as the VM test `k3s`) |
| happiest | One instance `happiest`, the work funnel on, no portal, one user |
| nixda | `services.nixda`: a hybrid coordinator; the workers on EC2 |
| The Nix daemon of the host | Builds for the host and for the sessions (below) |

- Happier Cloud stays the relay (question 2). The daemon pod connects out. Thus the phone needs no way into the
  home network.
- `~/nixos` has k3s only on the host `server1`, without gVisor and without a module for manifests. The parts for
  dc1 were in the repository of the company; they are not available.

## A NixOS module of happiest

Until now, happiest gives a manifest (`lib.mkK3sManifest`) and images, and the cluster repository does the rest.
An open source user with one NixOS host needs the rest too. Default of the agent: the flake of happiest exports a
NixOS module (`nixosModules.default`, the options below `services.happiest`):

- It adds `runsc` to k3s (the containerd configuration, the path of the unit) and applies the RuntimeClass.
- It puts the manifest of `mkK3sManifest` into the manifests directory of k3s, and the images into the images
  directory of k3s. The options of the module are the arguments of `mkK3sManifest`.
- It does not enable k3s itself, and it makes no Secret. The secrets stay out of band (`happiest setup`).
- The VM test `k3s` uses the module, so that the test and the host have the same configuration.

`lib.mkK3sManifest` stays for a cluster that has its own way to apply manifests.

The onboarding is `happiest setup --user <name>` from the laptop, with a kubeconfig of the host through the mesh
network (02, "Onboarding"). The portal and the provisioning at the first login stay off.

## The path of a build

The user decided (question 92): on this instance all builds of a session go to the Nix daemon of the host.

1. A session runs a Nix command. It reaches the Nix builder of the user, as today (02, "Environments").
2. The builder evaluates. It builds nothing: its `max-jobs` is 0. Each build goes to the entry of the gate.
3. The gate (port 7006 of `happiest-proxy`) connects with OpenSSH to the host: the Unix user `nixda`, whose forced
   command is `nix-daemon --stdio`. The key is in the Secret `happiest-build-<user>` (02, "Build gate", the second
   credential). The host key is in `buildMachines`.
4. The Nix daemon of the host has the build hook of nixda. A build runs on the host while the host has a free
   build slot. If it has none, the hook sends the build to an EC2 worker ("local first", below).
5. The builder copies the result into the store of the user, as today.

Changes in happiest (step F9 of 04):

- A machine of `buildMachines` gets the option `allBuilds` (default off). With it, the entry of the gate has no
  mandatory feature, and the builder starts its daemon with `max-jobs` 0. Question 48 stays the default.
- `buildWorkspaces` and `buildLimits` do not change. A workspace that is not on the list builds in the builder, as
  today.
- The NetworkPolicy of the proxy and the firewall of the host permit the connection from the container `proxy` to
  port 22 of the host.

Consequences:

- The builds of a session get the sandbox of Nix of the host. Question 39 (no sandbox in the builder under gVisor)
  does not apply to a workspace of `buildWorkspaces`. Question 48 ("all builds out of gVisor") is answered for this
  instance.
- The users of nixda are not `trusted-users` of the host daemon. nixda refuses an input without a signature of a
  trusted key. With `allBuilds`, each input is from `cache.nixos.org`, from a build of the host or of a worker, or
  is a source path.
- The store of the user has a copy of each result. The disk of the host holds both stores.

To check in a VM test (the test `build-gate` with a host daemon that has a user without trust):

- A source path of a flake that the builder copies to the host needs no signature.
- A build with import-from-derivation operates when the builder has `max-jobs` 0.
- `nix develop` and `direnv` in a session operate when the builder builds nothing.

### Risk: code of an agent builds on the host

A session writes derivations, and the Nix daemon of the host builds them. The limit is the sandbox of Nix, not
gVisor. A VM test also gets `/dev/kvm` of the host. This is the same trust as a build of the user on the laptop
today, and less isolation than a build machine outside the cluster (question 45). The user decided for it
(questions 91 and 92). Two measures in `~/nixos`:

- The hosts of the user sign each local build with the key of the fleet and upload it to the cache of the fleet.
  The user decided (question 94): `scm.binaryCache.upload.enable = false` on this host. Then no path from a
  derivation of an agent goes to the other hosts. The host still substitutes from the cache.
- The Unix user `nixda` has only the forced command, and only the key of the gate.

## nixda: the rule "local first"

The hybrid mode of nixda (its plan 10) selects by feature: a pool with `requireAnyFeature` takes each build that
needs one of the features, and the host builds the rest. On a slow host this is correct. On a desktop computer
with KVM it sends each VM test to EC2, also when the host has no load.

The new rule, as work in the nixda repository (a new question and plan there):

- A pool gets an option for "overflow only". The Nix daemon tells the hook for each derivation if the daemon can
  build it locally now (the field `amWilling` of the hook protocol; spike S-4 of nixda). With the option, the hook
  declines while this field is 1. The daemon then builds on the host. When the field is 0 (no free slot, or a
  feature that the host does not have), the hook uses the pool as today.
- `services.nixda.localBuilds.maxJobs` is the number of builds on the host. It sets the point of the overflow.
- The cost limits of nixda (workers, vCPUs, instance hours for each day) stay the guard for the cost.
- To check in the VM test `hybrid` of nixda: the value of `amWilling` when the slots are full and when a feature
  is missing; a build that waits for a worker must not block a free local slot.

Steps e and f of plan 10 of nixda (the configuration of the host, the first build on AWS) then use the new host,
not `host1`. The actions of the user for AWS stay as in that plan: the CA for IAM Roles Anywhere, the change of the
SCP, `tofu apply`, the upload of the worker image.

## Data on one host

- The PVCs (the state of the funnel, the workspaces, the store of the user) are on one disk (`local-path`).
- The code of a task is safe when its branch is pushed (`happiest/…`, 02, "Git").
- The state repository of the funnel has the items, the questions and the answers. The user decided (question
  96): one time each day, it goes to a private repository on the Gitea of the user, with a `git push`. Default of
  the agent: a CronJob in the namespace of the user pushes it, with a deploy key of that repository in a Secret
  (out of band). The key can write only this repository. IDEA-0007 (a backup of the workspaces) stays an idea.

## Steps (04, step F9)

| Step | Where | Content | Test |
|------|-------|---------|------|
| a | happiest | The NixOS module; the VM test `k3s` uses it | the VM test `k3s` |
| b | happiest | `allBuilds` for a machine of the gate; the builder with `max-jobs` 0 | the VM test `build-gate` |
| c | nixda | The rule "local first" | the VM test `hybrid` of nixda |
| d | the user | Push happiest and nixda to the Gitea of the user; the inputs in `~/nixos` (the lock needs the network) | |
| e | `~/nixos` | The new host: k3s, the module of happiest, `services.nixda`, the user `nixda` and the key of the gate, the sops secrets (prepared by the agent) | the evaluation, offline |
| f | the user | The install of the machine; the AWS actions; the deploy; `happiest setup`; the login of Happier and of Claude | |
| g | the host | A session from the phone. One VM test of Hotblack through the gate, on the host. One forced overflow to EC2 | by hand, one time; then 08 |

Steps a, b and c do not depend on the machine. Step e needs the data of the machine (the disk, the name).

## Open points

- The data of the machine: the CPU, the memory, the disk. They set `localBuilds.maxJobs`, the quota of the
  namespace and the sizes of the PVCs.
- The name of the host in `~/nixos` and in the mesh network.
- The home connection: an EC2 build copies its inputs from the host or from the substituters of the worker (the
  risk of plan 10 of nixda).
