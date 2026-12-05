# IDEA-0010: Build machines outside gVisor, through a build gate

- Status: New. The build gate: promoted to phase 2 of 04 and 02, "Build gate" (user, 2026-12-03). The machines
  behind the gate: New (first nixbuild.net; questions 46 and 47 open).
- Date: 2026-12-03
- Related ADRs: ADR-0008 (the gateway as the only way out: the gate is a route of `happiest-proxy`), ADR-0009 (no
  effect: the gate is not part of the runtime), ADR-0012 (the proxy holds the credentials), ADR-0013 (two conflicts,
  questions 44 and 45), ADR-0015 (makes question 39 easier), ADR-0016 (the work funnel needs the gate for the checks of
  Magrathea, and some sessions raise the load; 07)

## Idea

The Nix builder of the user (`happiest-nix-<user>`) sends expensive builds to build machines outside gVisor. A build
gate in `happiest-proxy` is the only path to these machines. The gate holds their credentials. The machines behind
the gate can change without a change to the projects or to the sessions.

### Why the projects need no change

Facts from the manual of Nix 2.34 (`nix.conf`):

- Nix adds the system feature `kvm` only when `/dev/kvm` is accessible. The features `nixos-test`, `benchmark` and
  `big-parallel` are always present.
- A derivation declares `requiredSystemFeatures`. Only a machine with all these features builds it. A NixOS VM test
  (`runNixOSTest`) declares `kvm` and `nixos-test`.
- The setting `builders` lists the remote machines: the maximum number of jobs, a speed factor, the supported
  features and the mandatory features. A machine with a mandatory feature builds only derivations with this feature.
- `builders` is a setting of the Nix daemon. Thus it applies to the sessions too, although they are untrusted clients.
- `max-jobs` limits only the local builds. The `maxJobs` of each machine limits the remote builds. Thus a
  `--max-jobs 6` of a project (magrathea) does not limit the remote builds.

The Nix builder of happiest has no `/dev/kvm` (gVisor). Thus Nix sends each VM test to a machine in `builders` with
`kvm`. The project only declares what it needs. The environment selects the machine.

### The build gate

- The Nix builder of the user has one entry in `builders`: the gate (for example `ssh-ng://happiest-gate`), with the
  features `kvm` and `nixos-test`, and `kvm` as a mandatory feature. Later, without the mandatory feature, for all
  builds (`max-jobs = 0`).
- Nix starts `ssh` for each remote build. In the builder image, `ssh` for the host `happiest-gate` is a small program
  of `happiest-nix`. It connects over TCP to the gate port of `happiest-proxy` and copies stdin and stdout. The
  builder pod has no key.
- The gate opens the connection to a machine (`nix-daemon --stdio` over SSH, with the key of the gate) and copies
  the bytes in both directions. The gate does not have to read the protocol of Nix.
- One connection is one remote build. Thus the gate knows the number of running builds without help from Nix.
- The entry in `builders` has a high `maxJobs` (for example 50). The gate keeps a connection in a queue until a
  machine has a free slot. Thus the gate also knows the number of waiting builds: the demand for a scaler.
- The NetworkPolicy permits only the Nix builder of the user to the gate port. A build in the builder can also
  connect to the gate. This gives nothing more: the gate is the gate of the same user, with the same limits.
- The remote machine trusts the gate (the client of the remote Nix daemon must be trusted to import store paths
  without signatures). The builder copies the results back into the store of the user.
- The gate limits the parallel builds and the build time each month, for each user. Metrics: running and waiting
  builds, builds by machine and result, build time.
- The machines and their credentials are a list in the manifest builder (for example `buildMachines`). The
  credentials come from Secrets out of band, mounted only into the container `proxy`. An alternative for
  nixbuild.net: a token of the user in a Happier saved secret, as for the Claude token (ADR-0014).

Test (VM test `k3s`): a second VM is a remote builder with a test feature (for example `happiest-test`) and an SSH
key. A derivation that requires this feature builds there. The key is not in the builder pod. Only the builder pod
reaches the gate port. A build stays in the queue when the limit of parallel builds is reached.

### The machines behind the gate (options)

| | A: nixbuild.net | B: self-build on EC2 | C: own hardware | D: KVM node in k3s |
|---|---|---|---|---|
| KVM | Yes (x86_64, "Early Access") | Yes (nested virtualization) | Yes (native) | Yes (nested virtualization) |
| Cost of one full check of magrathea | ≈ €0.80 (estimate) | ≈ $0.05–0.15 (estimate) | Electricity only | Part of dc1 |
| Fixed cost | None, 25 free CPU hours each month | Disks of the warm pool, ≈ $10 each month (estimate) | ≈ $4,000 once (estimate) | A larger dc1 |
| Start time | Seconds | 10–45 s (estimate) | None (always on) | None |
| Peaks | Elastic | Elastic, up to our maximum | One machine | One node |
| Work to build | Small: the gate only | Large: gate, scaler, image, cache | Medium: gate, host, network | Medium |
| The source code leaves our machines | Yes | No (our AWS account) | No | No |
| Recommended | First step | When cost or the source code is a problem | For the base load | No |

**A: nixbuild.net.** A remote Nix builder as a service in Germany (`eu.nixbuild.net`). On 2026-12-03 the only public
service of this type with KVM (garnix closed on 2026-07-15; the other services with KVM are CI runners only).

- Price: €0.12 for each CPU hour without VAT, 25 free CPU hours each month. The time counts from the start of the
  sandbox until the result is stored, multiplied by the allocated CPUs. Results that exist already cost nothing.
- Limits: 1 to 16 vCPU for each build (2 by default), no hard memory limit, a timeout of 12 h, a limit of CPU hours
  each month.
- Access: SSH keys or Biscuit tokens with a time limit and a limit of CPU hours. A token that can build can also
  read all store paths of the account. Thus one account for each trust domain (each user).
- Estimate for magrathea: one full check ≈ 33 tests × 4 min × 3 vCPU ≈ 6.6 CPU hours ≈ €0.80. Three full checks
  each work day ≈ €50 each month.
- magrathea has the command `check-remote` for nixbuild.net already. Through the gate it is not necessary.

**B: self-build on EC2.** A small "nixbuild.net" for our own use. Since 2026-02-16, AWS gives nested
virtualization on instances that are not bare metal: first C8i, M8i and R8i, later more Intel families. Query the
list with `aws ec2 describe-instance-types --filters Name=processor-info.supported-features,Values=nested-virtualization`.
AMD and Graviton do not have it.

- Parts: the gate (above), a scaler that starts and stops EC2 instances from the demand of the gate, a NixOS image
  (AMI) from the flake with the features `kvm` and `nixos-test` and the sandbox of Nix, and the cache (IDEA-0009).
  An ephemeral machine loses its store when it stops.
- Existing software: nix-grpc-store (Mic92; "Stable"; a scheduler with fair shares, a Helm chart, the metric
  `nix_grpc_sched_system` for an autoscaler, KVM builds on Kubernetes since 2026-10-20; the clients need a Nix with
  its plugin), nix-build-heaven (one Spot instance for each session, experimental), yensid (garnix, a proxy with a
  list of machines that can change). None of them has an autoscaler for our case.
- Cost: c8i.2xlarge (8 vCPU, 16 GiB) $0.375 each hour on demand, $0.16 as Spot (eu-central-1, 2026-12-03). EC2 bills
  each second, with a minimum of 60 s.
- Nested virtualization is slower than bare metal: general data gives 6 to 15 % for work that uses the CPU. No
  measurement on EC2 yet.
- Do not use `.metal` instances: AWS says that they can need 20 minutes or more before they are reachable. They
  cost more than $4 each hour.

**C: own hardware.** For example a Framework Desktop with the AMD Ryzen AI Max+ 395.

- 16 cores, 32 threads, 128 GB memory (soldered), native KVM (AMD-V).
- The DIY Edition with 128 GB costs $3,449 (USD, October 2026), without storage, fan and cable. With a 2 TB SSD
  approximately $4,000. In October and November 2026 it was out of stock (pre-order).
- Estimate: space for 25 to 30 VMs of 1 vCPU and 1 GB at the same time, approximately 7 VM tests of magrathea.
- It connects to dc1 through an overlay network (Nebula with magrathea, or WireGuard). Only the gate reaches it.
  The upload speed of the site limits the first copy of a large closure.
- Break-even against nixbuild.net (estimate, without electricity): at €50 each month after 6 to 7 years, at €300
  each month after approximately one year.
- One machine: no elasticity, no redundancy. Good with A or B for the peaks: the gate selects the machine.

**D: a KVM node in the k3s cluster.** A node with nested virtualization, a device plugin for `/dev/kvm`, builder pods
with `runc` (gVisor gives no `/dev/kvm`). Not recommended: code that is not trusted runs with KVM on a node of the
cluster. A report of July 2026 describes a flaw in KVM (16 years old) that lets a guest escape.

Not suitable: Hetzner Cloud and Fly.io (no nested virtualization), CI runner services (CI jobs only), Hercules CI
and Cachix (no hosted builder with KVM).

### How many machines (options B and C)

- Nix counts jobs, not CPU or memory. One slot for an average VM test: approximately 4 vCPU and 4 GB. A machine with
  16 vCPU has `maxJobs = 4`.
- Number of machines = the waiting `kvm` builds of the gate divided by the slots of one machine, rounded up, with a
  maximum.
- Start machines at once. Stop a machine after 5 to 10 minutes without a build. A warm pool of stopped instances
  keeps the start short.
- A full check cannot be faster than its longest test. More machines than (total work ÷ longest test) do not help.
- A separate pool for `kvm`, with `kvm` as a mandatory feature. Spot instances, with on-demand as the fallback.
- If a machine declares `kvm` but has no `/dev/kvm`, QEMU uses emulation (TCG): the tests do not fail, but they
  become very slow. The image must check `/dev/kvm` before it declares the feature.

## Reason

- happiest cannot run NixOS VM tests: gVisor gives no `/dev/kvm`. magrathea has approximately 33 VM tests with
  approximately 120 VMs (1 vCPU and 1 GB each, `edge-k3s` 2 vCPU and 4 GB) in its `check`.
- gVisor on EC2 is slow: EC2 gives it no hardware support. The KVM platform of gVisor does not help: the
  documentation of gVisor says that `systrap` is better inside a VM.
- The builder runs builds with `sandbox = false` and as one user (`build-users-group` is empty, `nix/images.nix`).
  A build can read all files of the builder pod. Thus a credential for a build machine must not be in the builder.
- A build machine with a normal Linux kernel can use the sandbox of Nix. When all builds go there, a build of
  workspace A cannot read workspace B (question 39, option C).

## Notes

- The source of the facts: the research of 2026-12-03 (the Typst document `research/build-offload.typ`, not in git).
- Measurements before a decision on B or C: one full check of magrathea on nixbuild.net (time and CPU hours), one on
  a c8i.4xlarge with nested virtualization, the start time of a NixOS AMI (new and stopped), and, for C, one on a
  machine with 16 cores.
- Questions 43 to 49 (05). Decided 2026-12-03: 43, 44 (a list of workspaces), 45 (no KVM in the cluster: option D
  rejected), 48 (`kvm` first), 49 (the token of the user, else the account of the admin). Open: 46, 47.
- `preferLocalBuild = true`, the evaluation and import-from-derivation stay in the builder, under gVisor.
- Nix has no API for a list of machines that changes (Nix issue #523). The gate with one fixed address avoids this.
- Nix 2.32 has the experimental setting `external-builders`. It is for local helper programs (for example
  emulation), not for remote builds. Not used.
- Options B and C need the cache of IDEA-0009 (B always, C only for results that more users share). The
  substituters of the builder come from the admin (IDEA-0009, "Substituters of the builder").
- ADR-0009: the gate is in the proxy, not in the runtime. A row in "kagent fit" of 02.
