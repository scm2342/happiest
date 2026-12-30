# 09 – The single-host instance: one NixOS host with nixda

Status: **draft** (2026-12-20). The first development of happiest used a k3s cluster and a configuration
repository of a company. The user takes happiest private (question 89). The new target is one NixOS machine of
the operator, outside a data centre. The same machine can run nixda (a Nix remote builder that starts cloud
machines on demand) as a hybrid coordinator: the builds run on the host first, and an overflow goes to AWS EC2
(question 91). The first project is Hotblack (08).

This document is general. The data of a real host (its name, its addresses, its hardware, its network) are not in
this repository: they are in the NixOS configuration of the operator.

happiest stays usable on a cluster with many users (question 89). This document adds a second way of delivery; it
removes nothing.

## The host

| Part | Content |
|------|---------|
| The system | NixOS, from the configuration repository of the operator |
| The network | No public port for happiest. The operator reaches the host with SSH; `kubectl` runs on the host |
| k3s | One node, server and agent. No Traefik. The network policies of k3s. The storage `local-path` |
| gVisor | `runsc` as a runtime of the containerd of k3s; the RuntimeClass `gvisor` (as the VM test `k3s`) |
| happiest | One instance `happiest`, the work funnel on, no portal, one user |
| nixda | `services.nixda`: a hybrid coordinator; the workers on EC2 |
| The Nix daemon of the host | Builds for the host and for the sessions (below) |

- Happier Cloud stays the relay (question 2). The daemon pod connects out. Thus the phone needs no way into the
  network of the host.
- The parts for the first cluster (gVisor, the way to apply a manifest) were in the repository of the company; they
  are not available.

## A NixOS module of happiest

Until now, happiest gives a manifest (`lib.mkK3sManifest`) and images, and the cluster repository does the rest.
An open source user with one NixOS host needs the rest too. Default of the agent: the flake of happiest exports a
NixOS module (`nixosModules.default`, the options below `services.happiest`; `nix/module.nix`). Built 2026-12-20:

- It adds `runsc` to k3s (the containerd configuration, the path of the unit) and applies the RuntimeClass.
- It puts the manifest of `mkK3sManifest` into the manifests directory of k3s, and the images into the images
  directory of k3s. `services.happiest.settings` has the arguments of `mkK3sManifest`.
- It does not enable k3s itself, and it makes no Secret. The secrets stay out of band (`happiest setup`).
- `services.happiest.gvisor.enable = false` is for a host that has gVisor from another module.
- The VM tests `build-gate` and `build-gate-all` use the module. To do: the VM test `k3s` and the other tests with
  k3s still have their own copy of this configuration.

`lib.mkK3sManifest` stays for a cluster that has its own way to apply manifests.

The onboarding is `happiest setup --user <name>` on the host, with the kubeconfig of k3s (02, "Onboarding"). The
portal and the provisioning at the first login stay off.

## The path of a build

The user decided (question 92): on this instance all builds of a session go to the Nix daemon of the host.

1. A session runs a Nix command. It reaches the Nix builder of the user, as today (02, "Environments").
2. The builder evaluates. It builds nothing: each build goes to the entry of the gate (the mechanism is below).
3. The gate (port 7006 of `happiest-proxy`) connects with OpenSSH to the host: the Unix user `nixda`, whose forced
   command is `nix-daemon --stdio`. The key is in the Secret `happiest-build-<user>` (02, "Build gate", the second
   credential). The host key is in `buildMachines`.
4. The Nix daemon of the host has the build hook of nixda. A build runs on the host while the host has a free
   build slot. If it has none, the hook sends the build to an EC2 worker ("local first", below).
5. The builder copies the result into the store of the user, as today.

Changes in happiest (step F9 of 04):

- A machine of `buildMachines` gets the option `allBuilds` (default off). With it, the entry of the gate has no
  mandatory feature, and the daemon of the builder cannot build. Question 48 stays the default.
- "Cannot build": the daemon of the builder gets a `system` that no derivation has. `max-jobs` 0 is not sufficient:
  the Nix client sends its own `max-jobs`, and a derivation with `preferLocalBuild` (for example `writeText`) then
  builds in the builder. The machine refuses such a result as an input, because it has no signature. Found by the
  VM test `build-gate-all`. The builtin derivations (`fetchurl`) stay in the builder; their results are
  content-addressed.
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

Checked in the VM test `build-gate-all` (2026-12-20; the machine has a user without trust and signs its builds):

- A source path that the builder copies to the machine needs no signature.
- A derivation that needs `kvm`, a derivation with `preferLocalBuild`, and a build with such an input build on the
  machine.
- Import-from-derivation operates.
- The machine loses a result (a garbage collection). The builder gives it back for the next build, and the machine
  accepts it because of its own signature. Thus the host must sign its builds and trust its key; nixda does this.
- A workspace that is not on the list builds in the builder, as before.

- The store of the user has a result that the builder made itself, without a signature: the machine refuses it as an
  input. After a restart of the builder, the machine builds it.

### One store, more than one workspace

All workspaces of a user share one store. A workspace that is not on the list fills it with results of the builder,
and these have no signature. The same is true for the time before a workspace came onto the list. A build of a
workspace on the list then fails with "lacks a signature by a trusted key", and Nix does not build the input again,
because the store has it (seen 2026-12-30). Question 112:

- `buildWorkspaces.<user> = [ "*" ]` puts all workspaces of the user on the list. This is the correct value for an
  instance where all builds go to the host. A session outside a workspace still builds in the builder.
- With a machine with `allBuilds` and a list that is not empty, the builder deletes these results at its start, before
  it takes connections (`happiest-nix serve --drop-unsigned`). It keeps a path that a GC root needs: the image, and the
  environments of direnv. A result that such a root keeps can still stop a build.
- Not done: a signature key in the builder. A build there has no sandbox, thus the host must not trust it.

Not checked: `nix develop` and `direnv` in a session when the builder builds nothing; a real flake.

### Risk: code of an agent builds on the host

A session writes derivations, and the Nix daemon of the host builds them. The limit is the sandbox of Nix, not
gVisor. A VM test also gets `/dev/kvm` of the host. This is the same trust as a build of the user on the laptop
today, and less isolation than a build machine outside the cluster (question 45). The user decided for it
(questions 91 and 92). Two measures in the configuration of the host:

- An operator can have a binary cache that all hosts of the operator write to and trust. The user decided
  (question 94): the host of the instance does not upload to such a cache. Then no path from a derivation of an
  agent goes to the other hosts. The host can still substitute from the cache.
- The Unix user `nixda` has only the forced command, and only the key of the gate.

## nixda: the rule "local first"

The hybrid mode of nixda (its plan 10) selects by feature: a pool with `requireAnyFeature` takes each build that
needs one of the features, and the host builds the rest. On a slow host this is correct. On a fast host
with KVM it sends each VM test to EC2, also when the host has no load.

The new rule is work in the nixda repository (its plan 12 and question 25):

- A first design used the hook protocol: the Nix daemon tells the hook if a local build slot is free, and the hook
  declines while it is free. A VM test of nixda showed on 2026-12-20 that this is wrong: `max-jobs` is a limit of
  one connection to the Nix daemon, not of the host. The gate of happiest makes one connection for each build.
  Thus no build went to EC2, and the host had no limit.
- The design now: the host is a worker of its own pool `local` in nixda. nixda counts the builds of this pool for
  all connections, as for an EC2 worker. The pools have an order: a build goes to the pool `local` while it has a
  free slot, else to the EC2 pool.
- The number of slots of the pool `local` is the point of the overflow. The cost limits of nixda (workers, vCPUs,
  instance hours for each day) stay the guard for the cost.
- `buildLimits.maxParallel` of the gate must be more than the slots of the pool `local`. Else Nix in the builder
  never sends sufficient builds for an overflow. This is also the switch of the operator: with a limit that is not
  more than the local slots, each build of happiest stays on the host and costs nothing.
- The gate connects as a client of nixda: the Unix user of the nixda clients, with the key of the gate. happiest
  needs no Unix user of its own on the host.
- Not counted against the local slots (nixda): a build with `preferLocalBuild`, a build while the nixda daemon does
  not run, and a build of another client of the Nix daemon.

Steps e and f of plan 10 of nixda (the configuration of the host, the first build on AWS) then use this host.
The actions of the user for AWS stay as in that plan: the CA for IAM Roles Anywhere, the change of the
SCP, `tofu apply`, the upload of the worker image.

## Data on one host

- The PVCs (the state of the funnel, the workspaces, the store of the user) are on one disk (`local-path`).
- The code of a task is safe when its branch is pushed (`happiest/…`, 02, "Git").
- The state repository of the funnel has the items, the questions and the answers. The user decided (question
  96): one time each day, it goes to a private git repository of the operator, with a `git push`. Default of
  the agent: a CronJob in the namespace of the user pushes it, with a deploy key of that repository in a Secret
  (out of band). The key can write only this repository. IDEA-0007 (a backup of the workspaces) stays an idea.

## Steps (04, step F9)

| Step | Where | Content | Test |
|------|-------|---------|------|
| a | happiest | The NixOS module; the VM test `k3s` uses it | the VM test `k3s` |
| b | happiest | `allBuilds` for a machine of the gate; the builder with `max-jobs` 0 | the VM test `build-gate` |
| c | nixda | The host as a worker of a pool `local`; the order of the pools (plan 12 of nixda). Done 2026-12-20 in nixda | VM tests of nixda |
| d | the user | Push happiest and nixda to a git host; add both as inputs of the configuration of the host | |
| e | the configuration of the host | The host: k3s, the module of happiest, `services.nixda`, the user `nixda` and the key of the gate, the sops secrets (prepared by the agent) | the evaluation, offline |
| f | the user | The install of the machine; the AWS actions; the deploy; `happiest setup`; the login of Happier and of Claude | |
| g | the host | A session from the phone. One VM test of Hotblack through the gate, on the host. One forced overflow to EC2 | by hand, one time; then 08 |

Steps a, b and c do not depend on the machine. Step e needs the data of the machine (the disk, the name).

## Open points

- The sizes for a host: the number of builds on the host, the quota of the namespace and the sizes of the PVCs.
  First values for a host with 6 cores and 32 GB of memory: 3 builds with 4 cores each, a quota of 8 CPU and 20 GiB.
- The connection of the host: an EC2 build copies its inputs from the host or from the substituters of the worker (the
  risk of plan 10 of nixda).
