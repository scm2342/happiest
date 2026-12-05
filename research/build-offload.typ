#import "template.typ": concept-doc, callout, kv

#show: concept-doc.with(
  title: "Expensive builds outside the sandbox of happiest",
  subtitle: "Research for the development of magrathea with happiest · Draft · 2026-12-03",
)
#show table: set par(justify: false)

= Summary

happiest cannot run the NixOS VM tests of magrathea. The Nix builder of each user runs under gVisor. gVisor gives
no `/dev/kvm`, and gVisor is slow on EC2 because EC2 gives it no hardware support. This document examines where the
expensive builds can run instead.

The most important result: *the projects need no change.* Each NixOS VM test declares the system features `kvm`
and `nixos-test`. Nix sends a build to a machine that has the features of the build. Thus the environment selects
the machine, and the project only declares what it needs.

#callout(kind: "key", title: "Recommendations")[
  + *Put a build gate into `happiest-proxy`.* The gate holds the credentials of the build machines and is the only
    path to them. The Nix builder of the user gets one entry in `builders`: the gate. The machines behind the gate
    can change without a change to the projects or to the sessions.
  + *Start with nixbuild.net behind the gate*, only for builds that need `kvm`. It costs approximately €0.80 for
    one full check of magrathea. Measure the real cost and the real duration for one month.
  + *Then send all builds out of gVisor* (`max-jobs = 0` in the Nix builder of the user). This removes the slow
    builds under gVisor. It also helps with question 39, because a build machine can use the sandbox of Nix.
  + *Decide on the long-term machines with the measured data:*
    - Option B is the self-build: a pool of EC2 instances with nested virtualization. Use it when the source must
      stay in the AWS account, or when nixbuild.net costs too much.
    - Option C is own hardware, for example a Framework Desktop with the Ryzen AI Max+ 395. Use it for a constant
      base load. nixbuild.net or option B takes the peaks.
  + *Do not put KVM into the k3s node of dc1.* A build machine runs code that is not trusted, with KVM. Keep it
    on a separate machine.
]

The table compares the options. Section 4 gives the details.

#table(
  columns: (auto, 1fr, 1fr, 1fr),
  [], [A: nixbuild.net], [B: self-build on EC2], [C: own hardware],
  [KVM], [Yes (x86_64, "Early Access")], [Yes (nested, C8i/M8i/R8i and more)], [Yes (native, AMD-V)],
  [Cost of one full check], [≈ €0.80 (estimate)], [≈ \$0.05–0.15 (estimate)], [Electricity only],
  [Fixed cost], [None (25 free CPU hours each month)], [Disks of the warm pool, ≈ \$10/month (estimate)],
    [≈ \$4,000 once (USD, the EUR price was not found)],
  [Start time], [Seconds], [10–45 s (estimate)], [None (always on)],
  [Peaks], [Elastic], [Elastic, up to a limit that we set], [Fixed: one machine],
  [Effort to build], [Small: the gate only], [Large: gate, scaler, images, cache], [Medium: gate, host, network],
  [Source code leaves our machines], [Yes], [No (our AWS account)], [No],
)

= The problem

== The load of magrathea

The data comes from `nix eval` of the checks of magrathea (2026-12-03):

- `check` has approximately 33 VM tests with approximately 120 VMs. Tests that are not part of `check` (`chaos`,
  the spikes) are not counted.
- Almost all VMs have 1 vCPU and 1 GB of memory. A test has 1 to 7 VMs.
- The largest VM is in `edge-k3s`: 2 vCPU and 4 GB.
- Each VM test declares `requiredSystemFeatures = [ "kvm" "nixos-test" ]` (from `runNixOSTest`).
- The command `check` runs at most 6 builds at the same time (`--max-jobs 6`). The reason is the CPU of the
  laptop of the developer: with more builds, the VM tests got too little CPU.
- magrathea has the command `check-remote` already. It sends all builds to nixbuild.net. Its cost is not measured.

The load is irregular. A full check runs some times each day. An agent that works on one feature runs one VM test
many times.

== The limits of happiest

- The Nix builder of each user (`happiest-nix-<user>`) runs under gVisor. gVisor gives no `/dev/kvm`.
- gVisor on EC2 uses the platform `systrap`. The KVM platform of gVisor does not help on EC2. The documentation of
  gVisor says that `systrap` is better than KVM inside a VM.
- The builder runs builds with `sandbox = false` (refer to 02, "Environments"). A build can read all files of the
  builder pod. Thus a credential in the builder pod is not safe.

= How Nix selects a machine

The facts in this section come from the manual of Nix 2.34 (`nix.conf`).

- Nix adds the system feature `kvm` only when `/dev/kvm` is accessible. The features `nixos-test`, `benchmark` and
  `big-parallel` are always present.
- A derivation can declare `requiredSystemFeatures`. Only a machine with all these features can build it.
- The setting `builders` lists the remote machines. Each machine has a maximum number of jobs (`maxJobs`), a speed
  factor, the supported features and the mandatory features.
- A machine with a mandatory feature builds only derivations that require this feature.
- `max-jobs` limits only the *local* builds. Thus the `--max-jobs 6` of magrathea does not limit the remote builds.
  The `maxJobs` of each machine limits them.
- With `builders-use-substitutes = true`, a remote machine gets the dependencies from its substituters. The local
  machine does not have to send them.

#callout(kind: "key", title: "Consequence")[
  The Nix builder of happiest has no `kvm` feature. Thus Nix sends each VM test to a machine in `builders` that has
  `kvm`. The `builders` setting is on the side of the Nix daemon. Thus it applies to the sessions too, although the
  sessions are untrusted clients of Nix. magrathea and other projects need no change.
]

Limits of this mechanism:

- Nix counts jobs, not CPU or memory. A test with 7 VMs and a test with 1 VM use one job each.
- The list of machines is static. Nix has no API for a list that changes (Nix issue \#523 is open). Nix loses time
  on a machine in the list that does not answer.
- Derivations with `preferLocalBuild = true` always build locally. The evaluation and import-from-derivation also
  stay local, under gVisor.

Nix 2.32 added the experimental setting `external-builders`. It gives a derivation to a local program, for example
for emulation. It is not made for remote builds. This document does not use it.

= Options

== A: nixbuild.net

nixbuild.net is a remote Nix builder as a service, in Germany (`eu.nixbuild.net`). On 2026-12-03 it was the only
public service of this type with KVM. garnix closed on 2026-07-15. The other services with KVM are CI runners only
(for example Blacksmith, WarpBuild), not Nix builders.

#kv[Price][€0.12 for each CPU hour, without VAT. 25 free CPU hours each month. The time counts from the start of the
  sandbox until the result is stored, multiplied by the allocated CPUs. Results that exist already cost nothing.]
#kv[Limits][1 to 16 vCPU for each build, 2 vCPU by default. No hard memory limit: a build that has too little memory
  starts again with more. Timeout 12 h. A limit of CPU hours for each month is available.]
#kv[Access][SSH keys or access tokens (Biscuit). A token can have a time limit and a limit of CPU hours. Caution: a
  token that can build can also read all store paths of the account. Thus use one account for each trust domain.
  SSH keys get all permissions by default.]
#kv[Cost estimate][One full check: 33 tests × 4 min × 3 vCPU ≈ 6.6 CPU hours ≈ €0.80. Three full checks each work
  day ≈ €50 each month. 20 single VM tests each day ≈ €7 each month. These numbers are estimates.]
#kv[Risks][The source code goes to the service. KVM is still "Early Access". The service is a single company.]

== B: Self-build: a pool of build machines on EC2

This option builds a small "nixbuild.net" for our own use. Since 2026-02-16, AWS gives nested virtualization on
instances that are not bare metal. The first families were C8i, M8i and R8i. Later lists also have families of the
7th generation (for example c7i, m7i). Query the current list with
`aws ec2 describe-instance-types --filters Name=processor-info.supported-features,Values=nested-virtualization`.
AMD and Graviton instances do not have it.

=== Parts

+ *The gate.* One fixed address for the Nix builder of the user, in `happiest-proxy` or next to it. The gate:
  - holds the credentials of the build machines,
  - sends each build to a free machine,
  - counts the builds that wait. This number is the demand.
+ *The scaler.* It starts and stops EC2 instances from the demand. It uses a warm pool: stopped instances with their
  disk. A stopped instance costs only its disk, and it starts faster than a new instance.
+ *The image.* A NixOS image (AMI) from our flake. It has the Nix daemon with the features `kvm` and `nixos-test`,
  the sandbox of Nix, and no secrets.
+ *The cache.* niks3 on S3 (IDEA-0009). An ephemeral machine loses its store when it stops. The cache keeps the
  results for the other machines.

=== Existing software for the gate

#kv[nix-grpc-store (Mic92)][A remote store and build farm over gRPC with mTLS. The README says "Stable". It has a
  Helm chart and a scheduler with fair shares for each client. The metric `nix_grpc_sched_system` gives the queued
  and free slots for each feature set, for an autoscaler. A document of 2026-10-20 describes KVM builds on
  Kubernetes. It has no autoscaler. The clients need a Nix with its plugin. This is the best candidate.]
#kv[nix-build-heaven][A gate that starts one AWS Spot instance for each session and stops it when the session is
  idle. Experimental (2 stars). The README does not mention `kvm`.]
#kv[yensid (garnix)][A proxy for remote builders, with load balancing and short SSH certificates. The list of
  machines can change at run time. No autoscaler.]
#kv[Own gate in Go][A small SSH proxy in `happiest-proxy` (ADR-0010: Go). Each SSH session is one build. Thus the
  gate knows the demand without help from Nix. More work, but the same pattern as the other routes of the proxy.]

=== Costs (estimates, eu-central-1, 2026-12-03)

- c8i.2xlarge (8 vCPU, 16 GiB): \$0.375 for each hour on demand, \$0.16 as Spot. A c8i.4xlarge costs
  approximately two times more.
- EC2 bills each second, with a minimum of 60 seconds. Thus a short idle time before the stop costs little.
- A full check of 10 to 20 minutes on one or two c8i.4xlarge Spot instances costs approximately \$0.05 to \$0.15.
- Nested virtualization is slower than bare metal. General data for nested KVM gives 6 to 15 % for work that uses
  the CPU. We expect 1.2 to 2 times the time on bare metal for a VM test. There is no measurement for EC2 yet.

#callout(kind: "trap", title: "Do not use .metal instances")[
  AWS says that a `.metal` instance can need 20 minutes or more after the state "running". Users report 5 to 7
  minutes. The jobs take approximately 10 minutes. A `.metal` instance also costs more than \$4 for each hour.
]

=== Effort

This option has the most work: the gate, the scaler, the image, the cache, the network, the monitoring and the
limits of cost. Its operation is also work: images, updates, Spot interruptions.

== C: Own hardware

An own machine with native KVM, for example a Framework Desktop with the AMD Ryzen AI Max+ 395:

#kv[Hardware][16 cores and 32 threads, up to 5.1 GHz. 128 GB LPDDR5X memory, soldered. Mini-ITX board, 4.5 litre
  case. AMD-V gives native KVM.]
#kv[Price][The DIY Edition with 128 GB costs \$3,449 (USD, October 2026). Storage, fan and cable are not included.
  With a 2 TB SSD, approximately \$4,000. The EUR price was not found. In October and November 2026 the machine was
  out of stock (pre-order with a deposit).]
#kv[Capacity][32 threads and 128 GB give space for approximately 25 to 30 VMs of 1 vCPU and 1 GB at the same time.
  That is approximately 7 VM tests of magrathea, more than the 6 jobs of the laptop. Thus one machine runs one full
  check at a time. This is an estimate: measure it.]
#kv[Network][The machine is in an office or at home. It connects to dc1 through an overlay network (for example
  Nebula with magrathea, or WireGuard). Only the gate on dc1 can reach it. The upload speed of the site limits the
  first copy of a large closure. The cache (niks3) and `builders-use-substitutes` reduce this.]
#kv[Break-even (estimate)][At €50 each month for nixbuild.net, the machine pays for itself after 6 to 7 years. At
  €300 each month (more users and more agents), after approximately one year. Electricity is not included.]
#kv[Risks][One machine: no elasticity and no redundancy. A failure stops all VM tests until the gate uses another
  option. Somebody must maintain the hardware.]

#callout(kind: "note", title: "A good combination")[
  The own machine takes the base load. The gate sends the peaks to nixbuild.net or to option B. The gate selects
  the machine, thus this combination needs no change in the projects.
]

== D: A KVM node in the k3s cluster

A k3s node on an instance with nested virtualization, a device plugin for `/dev/kvm`, and builder pods with `runc`
(gVisor cannot give `/dev/kvm`). This option is possible, but not recommended:

- The builder pod runs code that is not trusted, with KVM, on a node of the cluster.
- A report of July 2026 describes a flaw in KVM (16 years old) that lets a guest escape. The mitigation was to disable
  nested virtualization.
- A separate machine (options B and C) keeps this risk out of the cluster.

== Options that do not fit

- Hetzner Cloud and Fly.io: no nested virtualization.
- Hetzner dedicated servers: native KVM, but not ephemeral. Possible as option C in a data centre.
- CI runner services with KVM (GitHub, Blacksmith, WarpBuild, Depot, Namespace): they run CI jobs, not Nix builds on
  request. Some reports show that `/dev/kvm` is not always available.
- Hercules CI, Cachix: CI or cache only, no hosted builder with KVM.

= How many machines

Nix gives no queue length. The gate counts the builds that wait (or nix-grpc-store gives the metric). Proposed rules
for the scaler:

+ One slot is enough for an average VM test: approximately 4 vCPU and 4 GB. A machine with 16 vCPU has
  `maxJobs = 4`.
+ Number of machines = the waiting `kvm` builds divided by the slots of one machine, rounded up. Set a maximum.
+ Start machines at once. Stop a machine after 5 to 10 minutes without a build.
+ A full check cannot be faster than its longest test. More machines than (total work ÷ longest test) do not help.
+ Keep a separate pool for `kvm`. Make `kvm` a mandatory feature there. Thus normal builds do not use its slots.
+ Use Spot instances with on-demand as the fallback. Nix starts an interrupted build again.

The parallel settings of magrathea do not have to change. `--max-jobs 6` limits only the local builds. The
`maxJobs` of the machines and the maximum of the scaler limit the remote builds.

#callout(kind: "trap", title: "A false kvm feature")[
  If a machine declares `kvm` but has no `/dev/kvm`, the VM tests do not fail. QEMU uses emulation (TCG) and the
  tests become very slow. The image must check `/dev/kvm` before it declares the feature.
]

= The cache

niks3 (Mic92) is a binary cache on S3 with garbage collection (IDEA-0009). It gives presigned URLs for the upload
and keeps the references in PostgreSQL. A `post-build-hook` with a queue sends each result. Pods can push with the
token of their ServiceAccount. Users are clan, Numtide and TUM-DSE.

With build machines outside gVisor, the question "who writes" of IDEA-0009 becomes more important:

- The build machines build derivations of the users. A result is only as good as the derivation of the user.
- All users can share one cache and one key. Then a user can put a bad store path into the cache. The sessions of
  all users trust this path.
- Options: one cache key for each user, or no cache between users (each user has a cache and a namespace).

= Security and isolation

These two points are conflicts between isolation and ease of use (ADR-0013). The user must decide them.

#kv[The credential][The Nix builder of the user builds with `sandbox = false`. A build can read all files of the
  pod. Thus a key for nixbuild.net or for the build machines must not be in the builder pod. Proposal: the gate in
  `happiest-proxy` holds the credential. This is the pattern of dc1: the gateway is the only way out.]
#kv[KVM for code that is not trusted][The build machines run the code of the users with KVM. Proposal: separate
  machines outside dc1, one user for each machine at a time, no secrets, egress only to the cache, the gate and
  cache.nixos.org.]

A good side effect: a build machine with a normal Linux kernel can use the sandbox of Nix. If all builds go to
the build machines, a build of workspace A cannot read workspace B (question 39, option C).

= What changes where

#table(
  columns: (auto, 1fr),
  [Part], [Change],
  [The project (magrathea)], [Nothing. `check-remote` is not necessary in happiest.],
  [The Nix builder of the user], [`builders` has one entry: the gate, with the features `kvm` and `nixos-test`.
    Later `max-jobs = 0` for all builds.],
  [`happiest-proxy`], [A new route: the build gate with the credentials, the limits and the metrics.],
  [The manifest builder], [The backends of the gate (nixbuild.net, EC2 pool, own machine) as a Nix option.],
  [`~/nixos-config`], [Option B: the AMI, the IAM role of the scaler. Option C: the overlay network. niks3 and S3
    as addons (IDEA-0009).],
  [kagent fit (02)], [The gate is in the proxy, not in the runtime. ADR-0009 does not change.],
)

= Open questions for the user

+ Can the source code of a project go to nixbuild.net? Recommendation: yes for magrathea, as a trial with a cost
  limit. Decide for each project later.
+ Where is the credential of the build machines? Recommendation: only in `happiest-proxy` (the gate).
+ Do builds with KVM run in the cluster (option D) or on separate machines (B, C)? Recommendation: separate machines.
+ Does the cache have one key for all users or one key for each user? Recommendation: one for each user, or only
  trusted writers (IDEA-0009, option A).
+ Do all builds leave gVisor, or only the builds with `kvm`? Recommendation: first `kvm` only, then all.
+ Long term: option B, option C, or both? Recommendation: decide after one month of measurements with option A.

= Measurements to do next

+ One full check of magrathea on nixbuild.net (`check-remote`): the duration and the CPU hours.
+ One full check on a c8i.4xlarge with nested virtualization: the duration compared with the laptop.
+ The start time of a NixOS AMI on c8i: from a new instance, and from a stopped instance.
+ If option C is a candidate: one full check on a Ryzen AI Max+ 395 (or a similar machine with 16 cores).

= Sources

All sources were read on 2026-12-03.

- Nix 2.34 manual, `nix.conf` (`builders`, `max-jobs`, `system-features`, `builders-use-substitutes`).
- AWS: #link("https://aws.amazon.com/about-aws/whats-new/2026/02/amazon-ec2-nested-virtualization-on-virtual")[nested
  virtualization on virtual instances] (2026-02-16),
  #link("https://dev.classmethod.jp/en/articles/ec2-nested-virtualization-support-non-bare-metal/")[Classmethod test],
  #link("https://docs.aws.amazon.com/ec2/latest/instancetypes/ec2-nitro-instances.html")[start time of metal
  instances], #link("https://instances.vantage.sh/aws/ec2/c8i.2xlarge?region=eu-central-1")[c8i.2xlarge prices].
- gVisor: #link("https://gvisor.dev/docs/architecture_guide/platforms/")[platform guide].
- nixbuild.net: #link("https://docs.nixbuild.net/pricing/")[pricing],
  #link("https://docs.nixbuild.net/kvm-builds/")[KVM builds],
  #link("https://docs.nixbuild.net/access-control/")[access control],
  #link("https://docs.nixbuild.net/remote-builds/")[remote builds].
- #link("https://garnix.io/blog/shutting-down/")[garnix closes] (2026-07-15).
- #link("https://github.com/Mic92/niks3")[niks3], #link("https://github.com/Mic92/nix-grpc-store")[nix-grpc-store]
  and #link("https://github.com/Mic92/nix-grpc-store/pull/212")[its KVM document],
  #link("https://github.com/Dreaming-Codes/nix-build-heaven")[nix-build-heaven],
  #link("https://discourse.nixos.org/t/yensid-better-remote-building/71439")[yensid],
  #link("https://github.com/NixOS/nix/issues/523")[Nix issue 523],
  #link("https://github.com/NixOS/nix/pull/14145")[external builders].
- #link("https://github.com/cgwalters/kvm-device-plugin")[KVM device plugin],
  #link("https://thehackernews.com/2026/07/16-year-old-linux-kvm-flaw-lets-guest.html")[KVM flaw, July 2026].
- Framework Desktop: #link("https://frame.work/de/en/products/desktop-diy-amd-aimax300/configuration/new")[configurator],
  #link("https://frame.work/products/desktop-diy-amd-aimax300/comparison")[comparison of the configurations],
  #link("https://voltgridnews.com/story/framework-desktop-review-128gb-ryzen-ai-max-395-at-45-tok-s-3-449")[review
  with the price of October 2026].
