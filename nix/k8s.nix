# The k3s manifest of happiest (plan 02, "Delivery"), as agentbot nix/k8s.nix:
#
#   lib.mkK3sManifest { pkgs; users ? [ "sven" ]; … } -> YAML file with the attribute `images`
#   packages.k3s-manifest = the defaults
#
# All documents are JSON (valid YAML). The manifest never contains a Secret: it lives in the world-readable store.
# Each user has a namespace `<namespacePrefix>-<user>` (ADR-0014): a daemon Deployment (containers `daemon`: Happier,
# and `proxy`: happiest-proxy), its service account and RBAC, the session service account, three PVCs,
# NetworkPolicies, a ResourceQuota; with the work funnel (plan 06) the containers `funnel` and `dispatcher` and a PVC. For all users:
# the StorageClass with Retain and the admission policies for the pods that a daemon makes. Each name that the
# cluster shares has the prefix `instance` (plan 02, "Delivery"). Session pods are not in here: happiest-launch makes
# them.
{ self, lib, ... }:
let
  mkK3sManifest =
    {
      pkgs,
      users ? [ "sven" ],
      # The instance (plan 02, "Delivery"): the prefix of each name that the cluster shares. A second instance on the
      # same cluster (dc1: "happiest-next" beside "happiest") gets its own namespaces, StorageClass, admission
      # policies and portal; its policies apply only to its own namespaces (the label happiest.dev/instance).
      instance ? "happiest",
      # The namespace of a user is "<namespacePrefix>-<user>" (ADR-0014).
      namespacePrefix ? instance,
      # "gvisor" needs the RuntimeClass (addon gvisor on dc1).
      runtimeClass ? "gvisor",
      # The StorageClass of the manifest: local-path with the reclaim policy Retain. Then the deletion of a PVC (for
      # example by k3s, when the user goes away from `users`) does not delete the data; `happiest remove` does.
      storageClass ? "${instance}-retain",
      storageProvisioner ? "rancher.io/local-path",
      # For each namespace. Requests only: each pod must give requests (the daemon and the session pods do).
      quota ? {
        pods = "20";
        "requests.cpu" = "4";
        "requests.memory" = "12Gi";
        persistentvolumeclaims = "20";
        "requests.storage" = "300Gi";
      },
      daemonResources ? {
        requests = {
          cpu = "100m";
          memory = "512Mi";
        };
      },
      proxyResources ? {
        requests = {
          cpu = "50m";
          memory = "64Mi";
        };
      },
      # The PVC from before the workspaces (ADR-0015). A session pod mounts only one directory of it (subPath).
      workspacesSize ? "50Gi",
      # A new workspace (`happiest-workspace new NAME [--size …]` in the terminal of the daemon pod): one PVC. The
      # admission policy refuses a size above workspaceMaxSize.
      workspaceSize ? "10Gi",
      workspaceMaxSize ? "100Gi",
      claudeSize ? "5Gi",
      homeSize ? "1Gi",
      # Question 13: "open" now; "restricted" = DNS and the proxy of the user only.
      sessionEgress ? "open",
      sessionResources ? {
        requests = {
          cpu = "250m";
          memory = "512Mi";
        };
        limits = {
          cpu = "2";
          memory = "4Gi";
        };
      },
      # Sync of workspaces with a laptop (plan 02, "Workspaces"; ADR-0015): Syncthing in the container "sync" of the
      # daemon pod. The user pairs and shares with happiest-sync in the terminal of the daemon pod.
      sync ? { },
      # The Claude configuration of the users (plan 02, "Claude configuration"): user -> a directory like ~/.claude
      # (skills, agents, commands, output-styles, CLAUDE.md; not settings.json). "*" is for all other users. Nix makes
      # the ConfigMap happiest-claude-config; acp-bridge copies it into the configuration directory of each session.
      # Without an entry, `happiest mirror-claude-config` can make the ConfigMap from ~/.claude of a laptop.
      claudeConfig ? { },
      # Extra environment for each session pod.
      sessionEnv ? { },
      # The environments (plan 02, "Environments"): a Nix builder for each user owns the /nix store of the user (a
      # PVC); the session pods mount it read-only and load the .envrc of the workspace.
      nix ? { },
      # The build gate (plan 02, "Build gate"; IDEA-0010; questions 43 to 45, 48, 49): builds that need kvm go from
      # the Nix builder of a user to build machines outside the cluster, through happiest-proxy (port 7006), which
      # holds the credential. Off while buildMachines is empty (the default), thus the instances on dc1 do not change.
      # buildMachines: [ { host; hostKey ("ssh-ed25519 AAAA…"); port ? 22; user ? "root" (the key of the admin);
      # tokenUser ? "authtoken" (the token of the user); maxJobs ? 4; features ? [ "kvm" "nixos-test" ];
      # allBuilds ? false (plan 09, question 92: each build of a workspace on the list goes to this machine, and the
      # Nix builder of the user builds nothing; for a machine of the admin that builds with the sandbox of Nix) } ].
      # Credentials: the Happier saved secret HAPPIEST_NIXBUILD_TOKEN of the user first, else the SSH key of the admin
      # in the Secret happiest-build-<user> (key ssh-key, out of band).
      buildMachines ? [ ],
      # A text of the operator about this instance. Each session gets it at its start, after the text that the proxy
      # makes from this configuration (the git hosts, the push rule, where a build runs). Put here what only the
      # operator knows, for example what the build machine is and which command of a project it replaces.
      sessionNotes ? "",
      # user -> the workspaces whose builds go to the machines (question 44); the user "*": all other users (also the
      # users of the provisioner); the workspace "*": all workspaces of the user (question 112). Empty by default: no source code leaves the cluster.
      buildWorkspaces ? { },
      # The limits of the gate for each user (07, gap 4: the sessions of a user share them): maxParallel,
      # maxConnections, queueTimeout.
      buildLimits ? { },
      # Images: the daemon (Happier, happiest) and the session (Claude Code, claude-agent-acp).
      system ? pkgs.stdenv.hostPlatform.system,
      daemonImage ? self.packages.${system}.image-daemon,
      sessionImage ? self.packages.${system}.image-session,
      # The git hosts of the route /git/<name>/ of happiest-proxy (plan 02, "Git"; question 36). A user binds a saved
      # secret to HAPPIEST_GIT_TOKEN_<NAME> (a token, or "user:token"); a host without a token is not available to
      # this user. `url` is the upstream (default https://<host>); `username` the HTTP Basic user for a token;
      # `sshUser` the user of the SSH URLs of the host when it is not git (Gitea: often "gitea").
      gitHosts ? [
        {
          name = "github";
          host = "github.com";
          username = "x-access-token";
        }
        {
          name = "gitlab";
          host = "gitlab.com";
          username = "oauth2";
        }
      ],
      # Metrics of happiest-proxy (plan 02, "Monitoring"): GET /metrics on port 7005 of the Service happier-daemon in
      # the namespace of each user, only for the pods of this namespace (the VictoriaMetrics of dc1). null: off.
      metricsNamespace ? "monitoring",
      # The MCP tools of Happier that a session without a role can call (plan 02, "MCP"; questions 38 and 69). null:
      # all tools of the table of happiest-proxy (the default). Each tool keeps the check of its class: a target with
      # a role of the work funnel is refused; a spawn only of a backend of mcpSpawnBackends, without the environment
      # of the caller, and not into a project of the work funnel (question 80). A tool outside the table is always
      # refused. A list: only these tools of the table.
      mcpAllowTools ? null,
      # The MCP tools of Happier that a session with a role of the work funnel can call (plan 06; question 38).
      mcpRoleTools ? [ "change_title" ],
      # The backends of Happier that a tool which starts a session or an agent can start (question 69): the backend
      # entry of happiest (question 81). Not a built-in agent of Happier: it would run in the daemon pod.
      mcpSpawnBackends ? [ "happiest" ],
      # The work funnel (plan 06, ADR-0016): the container funnel (happiest-funnel serve) in the daemon pod, and its
      # state on the PVC happiest-funnel-<user>. No session pod can mount this PVC (the admission policy).
      # funnel.enable: off by default, thus an instance without the funnel (the instance that people test on dc1) does
      # not change. funnel.dispatcher: the container dispatcher (happiest-funnel dispatch; step F3), on with the funnel.
      funnel ? { },
      # Question 37: the only refs that a session may push to.
      gitPushPrefix ? "refs/heads/happiest/",
      # Limits of the model requests (plan 02, "Limits"): POST /v1/messages for each session (since the start of the
      # proxy) and for each user and UTC day. 0: no limit.
      modelLimits ? { },
      # More arguments of happiest-proxy, for example [ "--model-allow-path" "/v1/…" ] (or a test upstream).
      proxyArgs ? [ ],
      # Proxy timing (the VM test makes the reaper fast).
      reapInterval ? "30s",
      reapGrace ? "60s",
      # The portal of ADR-0014 (plan 02, "Portal"; questions 30 to 32). `routes` adds the HTTPRoute and the OIDC
      # SecurityPolicy of Envoy Gateway, `realm` the KeycloakRealmImport (both need their CRDs; off in the VM test).
      portal ? { },
      # Provisioning at the first portal login (ADR-0019; plan 02, "Provisioning at the first login"): a member of
      # the Keycloak group gets the parts of happiest (the objects of perUser) without a deploy. Off by default; the
      # instance happiest-next sets it. It needs the portal.
      provision ? { },
      # Tests only: a command instead of the Happier daemon (the VM test has no network for Happier).
      daemonCommand ? null,
    }:
    let
      ref = img: "docker.io/library/${img.imageName}:${img.imageTag}";
      appLabels = component: {
        "app.kubernetes.io/name" = "happiest";
        "app.kubernetes.io/component" = component;
      };
      instanceLabel = {
        "happiest.dev/instance" = instance;
      };
      # The labels of the namespace of a user. app.kubernetes.io/name is the instance (for the default instance
      # "happiest", as before): the policy bindings of an older revision select app.kubernetes.io/name=happiest and
      # must not match the namespaces of a second instance (plan 02, "Delivery").
      namespaceLabels = appLabels "namespace" // { "app.kubernetes.io/name" = instance; } // instanceLabel;
      nsOf = user: "${namespacePrefix}-${user}";
      portalCfg = {
        enable = true;
        namespace = "${instance}-portal";
        host = "dc1.example.org";
        path = "/${instance}";
        # The realm "happiest" is the same for all instances: a second instance sets realm = false, and the admin
        # adds its client in Keycloak.
        issuer = "https://dc1.example.org/kc/realms/happiest";
        clientId = "${instance}-portal";
        # The client secret of Keycloak, out of band (question 31): kubectl -n <instance>-portal create secret generic
        # <instance>-portal-oidc --from-literal=client-secret=…
        clientSecret = "${instance}-portal-oidc";
        gateway = {
          name = "eg";
          namespace = "envoy";
          sectionName = "https";
        };
        # The namespace of the Envoy proxies (the only ingress of the portal).
        envoyNamespace = "envoy";
        routes = true;
        realm = true;
        # The JWKS of the realm; null: <issuer>/protocol/openid-connect/certs (the default of the portal).
        jwksUrl = null;
        keycloak = {
          namespace = "keycloak-operator";
          name = "keycloak";
        };
      }
      // portal;
      portalPort = 7003;
      provisionCfg = {
        enable = false;
        # The Keycloak group whose members get the parts (question 79: one group for both instances).
        group = "happiest-users";
        # The user name in the template. Its letters u and e are not in the base32 of Nix: it cannot be a part of a
        # store path in the template.
        placeholder = "zzuserzz";
        resources.requests = {
          cpu = "10m";
          memory = "32Mi";
        };
      }
      // provision;
      provisionOn = provisionCfg.enable && portalCfg.enable;
      provisionURL = "http://happiest-provision.${portalCfg.namespace}.svc.cluster.local/provision";
      funnelCfg = {
        enable = false;
        size = "1Gi";
        resources.requests = {
          cpu = "20m";
          memory = "64Mi";
        };
      }
      // removeAttrs funnel [ "dispatcher" ];
      dispatcherCfg = {
        enable = funnelCfg.enable;
        resources.requests = {
          cpu = "20m";
          memory = "64Mi";
        };
      }
      // (funnel.dispatcher or { });
      syncCfg = {
        enable = true;
        resources.requests = {
          cpu = "20m";
          memory = "128Mi";
        };
      }
      // sync;
      limitsCfg = {
        perSession = 0;
        perDay = 0;
      }
      // modelLimits;
      nixCfg = {
        enable = true;
        size = "50Gi";
        resources = {
          requests = {
            cpu = "100m";
            memory = "256Mi";
          };
          limits.memory = "4Gi";
        };
      }
      // nix;
      nixPort = 7004;
      gatePort = 7006;
      gateOn = buildMachines != [ ] && nixCfg.enable;
      buildLimitsCfg = {
        # Parallel builds of the user on one machine (the maxJobs of the entries; Nix counts them for all sessions).
        maxParallel = 2;
        # Open connections of the user at the gate (one build uses more than one); 0: 4 × maxParallel.
        maxConnections = 0;
        queueTimeout = "30m";
      }
      // buildLimits;
      metricsPort = 7005;
      metricsOn = metricsNamespace != null;
      nixSelector = user: {
        "app.kubernetes.io/name" = "happiest";
        "app.kubernetes.io/component" = "nix";
        "happiest.dev/user" = user;
      };
      # Cluster objects (no namespace).
      clusterMeta = name: component: {
        inherit name;
        labels = appLabels component;
      };
      restricted = {
        allowPrivilegeEscalation = false;
        readOnlyRootFilesystem = true;
        runAsNonRoot = true;
        capabilities.drop = [ "ALL" ];
      };
      env = name: value: { inherit name value; };
      fieldEnv = name: path: {
        inherit name;
        valueFrom.fieldRef.fieldPath = path;
      };
      # The label of the user: `happiest remove` finds the objects of a user by it.
      pvc = meta: user: name: size: {
        apiVersion = "v1";
        kind = "PersistentVolumeClaim";
        metadata = meta name "storage" { "happiest.dev/user" = user; };
        spec = {
          accessModes = [ "ReadWriteOnce" ];
          storageClassName = storageClass;
          resources.requests.storage = size;
        };
      };
      sessionSelector = user: {
        "app.kubernetes.io/name" = "happiest";
        "app.kubernetes.io/component" = "session";
        "happiest.dev/user" = user;
      };
      daemonSelector = user: {
        "app.kubernetes.io/name" = "happiest";
        "app.kubernetes.io/component" = "daemon";
        "happiest.dev/user" = user;
      };
      dns = {
        to = [
          {
            namespaceSelector.matchLabels."kubernetes.io/metadata.name" = "kube-system";
            podSelector.matchLabels."k8s-app" = "kube-dns";
          }
        ];
        ports = [
          {
            protocol = "UDP";
            port = 53;
          }
          {
            protocol = "TCP";
            port = 53;
          }
        ];
      };

      # The same encoding as internal/claudeconfig: keys f0, f1, … and index.json (key -> path).
      claudeConfigMap =
        user: namespace: dir:
        let
          root = toString dir;
          tops = [
            "skills"
            "agents"
            "commands"
            "output-styles"
            "CLAUDE.md"
          ];
          rel = f: lib.removePrefix (root + "/") (toString f);
          visible = r: !(lib.any (part: lib.hasPrefix "." part) (lib.splitString "/" r));
          paths = lib.sort (a: b: a < b) (
            lib.filter (r: visible r && lib.elem (lib.head (lib.splitString "/" r)) tops) (
              map rel (lib.filesystem.listFilesRecursive dir)
            )
          );
          keyed = lib.imap0 (i: p: {
            key = "f${toString i}";
            path = p;
          }) paths;
        in
        {
          apiVersion = "v1";
          kind = "ConfigMap";
          metadata = {
            name = "happiest-claude-config";
            inherit namespace;
            labels = appLabels "claude-config" // {
              "happiest.dev/user" = user;
            };
          };
          data =
            lib.listToAttrs (map (k: lib.nameValuePair k.key (builtins.readFile "${root}/${k.path}")) keyed)
            // {
              "index.json" = builtins.toJSON (lib.listToAttrs (map (k: lib.nameValuePair k.key k.path) keyed));
            };
        };

      perUser =
        user:
        let
          namespace = nsOf user;
          meta =
            name: component: extra:
            {
              inherit name namespace;
              labels = appLabels component // extra;
            };
          userLabel = {
            "happiest.dev/user" = user;
          };
          daemonSA = "happier-daemon-${user}";
          ws = "happiest-workspaces-${user}";
          claude = "happiest-claude-${user}";
          home = "happier-home-${user}";
          nixClaim = "happiest-nix-${user}";
          funnelClaim = "happiest-funnel-${user}";
          userBuildWorkspaces = buildWorkspaces.${user} or buildWorkspaces."*" or [ ];
          gateAddr = "happier-daemon.${namespace}.svc.cluster.local:${toString gatePort}";
          allSessionEnv =
            lib.optionalAttrs nixCfg.enable {
              HAPPIEST_NIX_ADDR = "happiest-nix.${namespace}.svc.cluster.local:${toString nixPort}";
            }
            // sessionEnv;
          nixDocs = [
            (pvc meta user nixClaim nixCfg.size)
            {
              apiVersion = "v1";
              kind = "Service";
              metadata = meta "happiest-nix" "nix" userLabel;
              spec = {
                selector = nixSelector user;
                ports = [
                  {
                    name = "nix";
                    port = nixPort;
                    targetPort = nixPort;
                  }
                ];
              };
            }
            # The only writer of the store (gVisor keeps file locks inside one sandbox). The code of the builds is the
            # code of the agent: gVisor and no credential, as a session pod.
            {
              apiVersion = "apps/v1";
              kind = "Deployment";
              metadata = meta "happiest-nix-${user}" "nix" userLabel;
              spec = {
                replicas = 1;
                strategy.type = "Recreate";
                selector.matchLabels = nixSelector user;
                template = {
                  metadata.labels = nixSelector user;
                  spec = {
                    serviceAccountName = "happier-session";
                    automountServiceAccountToken = false;
                    enableServiceLinks = false;
                    securityContext = {
                      runAsNonRoot = true;
                      runAsUser = 1000;
                      runAsGroup = 1000;
                      fsGroup = 1000;
                      seccompProfile.type = "RuntimeDefault";
                    };
                    initContainers = [
                      {
                        name = "seed";
                        image = ref sessionImage;
                        imagePullPolicy = "Never";
                        command = [
                          "/bin/happiest-nix-seed"
                          "/pvc"
                        ];
                        inherit (nixCfg) resources;
                        securityContext = restricted;
                        volumeMounts = [
                          {
                            name = "nix";
                            mountPath = "/pvc";
                          }
                          {
                            name = "tmp";
                            mountPath = "/tmp";
                          }
                        ];
                      }
                    ];
                    containers = [
                      {
                        name = "nix";
                        image = ref sessionImage;
                        imagePullPolicy = "Never";
                        command = [
                          "/bin/happiest-nix"
                          "serve"
                          "--listen"
                          ":${toString nixPort}"
                        ]
                        # The build gate gives the option builders for a session in a workspace on the list.
                        ++ lib.optionals gateOn [
                          "--gate"
                          gateAddr
                        ]
                        # A machine that takes all builds refuses a result that the builder made itself (plan 09).
                        ++ lib.optional (
                          gateOn && userBuildWorkspaces != [ ] && lib.any (m: m.allBuilds or false) buildMachines
                        ) "--drop-unsigned"
                        ++ [
                          "--"
                          "/bin/nix-daemon"
                          "--stdio"
                          "--force-untrusted"
                        ];
                        env = [
                          (env "TMPDIR" "/tmp")
                        ]
                        # `ssh` of Nix is `happiest-nix ssh` (no key here: the gate holds the credential). Only in the
                        # PATH of the builder, not of the session pods.
                        ++ lib.optionals gateOn [
                          (env "PATH" "/lib/happiest-gate/bin:/bin")
                          (env "HAPPIEST_GATE_ADDR" gateAddr)
                        ];
                        ports = [
                          {
                            name = "nix";
                            containerPort = nixPort;
                          }
                        ];
                        readinessProbe = {
                          tcpSocket.port = nixPort;
                          periodSeconds = 5;
                        };
                        inherit (nixCfg) resources;
                        securityContext = restricted;
                        volumeMounts = [
                          {
                            name = "nix";
                            mountPath = "/nix";
                            subPath = "nix";
                          }
                          # The GC roots of nix-direnv point into the workspaces: the builder must see them.
                          {
                            name = "workspaces";
                            mountPath = "/workspaces";
                            readOnly = true;
                          }
                          {
                            name = "tmp";
                            mountPath = "/tmp";
                          }
                        ];
                      }
                    ];
                    volumes = [
                      {
                        name = "nix";
                        persistentVolumeClaim.claimName = nixClaim;
                      }
                      {
                        name = "workspaces";
                        persistentVolumeClaim.claimName = ws;
                      }
                      {
                        name = "tmp";
                        emptyDir = { };
                      }
                    ];
                  }
                  // lib.optionalAttrs (runtimeClass != "") { runtimeClassName = runtimeClass; };
                };
              };
            }
            {
              apiVersion = "networking.k8s.io/v1";
              kind = "NetworkPolicy";
              metadata = meta "nix-${user}" "nix" userLabel;
              spec = {
                podSelector.matchLabels = nixSelector user;
                policyTypes = [ "Ingress" ];
                ingress = [
                  {
                    from = [ { podSelector.matchLabels = sessionSelector user; } ];
                    ports = [
                      {
                        protocol = "TCP";
                        port = nixPort;
                      }
                    ];
                  }
                ];
              };
            }
          ];
          userClaudeConfig = claudeConfig.${user} or claudeConfig."*" or null;
        in
        [
          {
            apiVersion = "v1";
            kind = "Namespace";
            metadata = {
              name = namespace;
              labels =
                namespaceLabels
                // userLabel
                // {
                  "pod-security.kubernetes.io/enforce" = "restricted";
                  "pod-security.kubernetes.io/enforce-version" = "latest";
                };
            };
          }
          {
            apiVersion = "v1";
            kind = "ServiceAccount";
            metadata = meta "happier-session" "session" userLabel;
            # Session pods get no token for the k8s API.
            automountServiceAccountToken = false;
          }
          # Only in this namespace (ADR-0014). The admission policy limits the pods that the daemon makes.
          {
            apiVersion = "rbac.authorization.k8s.io/v1";
            kind = "Role";
            metadata = meta "happier-daemon" "daemon" userLabel;
            rules = [
              {
                apiGroups = [ "" ];
                resources = [ "pods" ];
                verbs = [
                  "create"
                  "get"
                  "list"
                  "delete"
                ];
              }
              # Workspaces (ADR-0015): the PVC of a new workspace, and its volume in the two Deployments. The
              # policy happiest-daemon-changes limits both.
              {
                apiGroups = [ "" ];
                resources = [ "persistentvolumeclaims" ];
                verbs = [
                  "create"
                  "get"
                  "list"
                ];
              }
              {
                apiGroups = [ "apps" ];
                resources = [ "deployments" ];
                resourceNames = [
                  "happier-daemon-${user}"
                  "happiest-nix-${user}"
                ];
                verbs = [
                  "get"
                  "patch"
                ];
              }
            ];
          }
          {
            apiVersion = "v1";
            kind = "ResourceQuota";
            metadata = meta "happiest" "namespace" userLabel;
            spec.hard = quota;
          }
          {
            apiVersion = "v1";
            kind = "ServiceAccount";
            metadata = meta daemonSA "daemon" { "happiest.dev/user" = user; };
          }
          {
            apiVersion = "rbac.authorization.k8s.io/v1";
            kind = "RoleBinding";
            metadata = meta daemonSA "daemon" { "happiest.dev/user" = user; };
            roleRef = {
              apiGroup = "rbac.authorization.k8s.io";
              kind = "Role";
              name = "happier-daemon";
            };
            subjects = [
              {
                kind = "ServiceAccount";
                name = daemonSA;
                inherit namespace;
              }
            ];
          }
          (pvc meta user ws workspacesSize)
          (pvc meta user claude claudeSize)
          (pvc meta user home homeSize)
        ]
        ++ lib.optional funnelCfg.enable (pvc meta user funnelClaim funnelCfg.size)
        ++ [
          {
            apiVersion = "apps/v1";
            kind = "Deployment";
            metadata = meta "happier-daemon-${user}" "daemon" { "happiest.dev/user" = user; };
            spec = {
              replicas = 1;
              # Two daemons with the same machine identity must not run at the same time.
              strategy.type = "Recreate";
              selector.matchLabels = daemonSelector user;
              template = {
                metadata.labels = daemonSelector user;
                spec = {
                  serviceAccountName = daemonSA;
                  enableServiceLinks = false;
                }
                # The machine name in Happier is the host name. A second instance gets its own (plan 02, "Delivery"),
                # thus the two machines of a user differ in the app. The default instance keeps the name of the pod.
                // lib.optionalAttrs (instance != "happiest") { hostname = "${instance}-${user}"; }
                // {
                  securityContext = {
                    runAsNonRoot = true;
                    runAsUser = 1000;
                    runAsGroup = 1000;
                    fsGroup = 1000;
                    seccompProfile.type = "RuntimeDefault";
                  };
                  containers =
                    let
                      common = [
                        (env "HAPPIEST_USER" user)
                        (fieldEnv "HAPPIEST_POD_UID" "metadata.uid")
                        (fieldEnv "HAPPIEST_POD_IP" "status.podIP")
                        (fieldEnv "HAPPIEST_NAMESPACE" "metadata.namespace")
                      ];
                      run = {
                        name = "run";
                        mountPath = "/run/happiest";
                      };
                    in
                    [
                      ({
                        name = "daemon";
                        image = ref daemonImage;
                        imagePullPolicy = "Never";
                      }
                      // lib.optionalAttrs (daemonCommand != null) { command = daemonCommand; }
                      // {
                        env = common ++ [
                          (env "HAPPIEST_SESSION_IMAGE" (ref sessionImage))
                          (env "HAPPIEST_RUNTIME_CLASS" runtimeClass)
                          (env "HAPPIEST_WORKSPACES_CLAIM" ws)
                          (env "HAPPIEST_CLAUDE_CLAIM" claude)
                          (env "HAPPIEST_CLAUDE_ROOT" "/claude-sessions")
                          (env "HAPPIEST_SESSION_RESOURCES" (builtins.toJSON sessionResources))
                          (env "HAPPIEST_SESSION_ENV" (builtins.toJSON allSessionEnv))
                          (env "HAPPIEST_GIT_HOSTS" (builtins.toJSON gitHosts))
                          (env "HAPPIEST_WORKSPACE_STORAGE_CLASS" storageClass)
                          (env "HAPPIEST_WORKSPACE_SIZE" workspaceSize)
                        ]
                        ++ lib.optional syncCfg.enable (env "HAPPIEST_SYNC" "1")
                        # The daemon makes the backend entry `happiest` (question 81): only in an instance with the
                        # work funnel; the start script does nothing without this variable.
                        ++ lib.optional funnelCfg.enable (env "HAPPIEST_ENSURE_BACKEND" "1")
                        ++ lib.optionals nixCfg.enable [
                          (env "HAPPIEST_NIX_DEPLOYMENT" "happiest-nix-${user}")
                          (env "HAPPIEST_NIX_CLAIM" nixClaim)
                          (env "HAPPIEST_NIX_SEED_MARKER" "/nix-user/nix/var/happiest/seeded/${sessionImage.nixSeedId}")
                        ];
                        resources = daemonResources;
                        securityContext = restricted;
                        volumeMounts = [
                          {
                            name = "workspaces";
                            mountPath = "/workspaces";
                          }
                          {
                            name = "claude";
                            mountPath = "/claude-sessions";
                          }
                          {
                            name = "home";
                            mountPath = "/home/happier";
                          }
                          {
                            name = "tmp";
                            mountPath = "/tmp";
                          }
                          run
                        ]
                        # Only to see the marker of the builder (HAPPIEST_NIX_SEED_MARKER).
                        ++ lib.optional nixCfg.enable {
                          name = "nix";
                          mountPath = "/nix-user";
                          readOnly = true;
                        };
                      })
                    ]
                    # Syncthing (happiest-sync run): the workspaces, its state on the home PVC, its API key and device ID
                    # in /run/happiest/sync (the daemon and the proxy read them). Its REST API only on 127.0.0.1.
                    ++ lib.optional syncCfg.enable {
                      name = "sync";
                      image = ref daemonImage;
                      imagePullPolicy = "Never";
                      command = [
                        "/bin/happiest-sync"
                        "run"
                      ];
                      env = [
                        (env "HOME" "/home/happier")
                        (env "TMPDIR" "/tmp")
                      ];
                      ports = [
                        {
                          name = "syncthing";
                          containerPort = 22000;
                        }
                      ];
                      inherit (syncCfg) resources;
                      securityContext = restricted;
                      volumeMounts = [
                        {
                          name = "workspaces";
                          mountPath = "/workspaces";
                        }
                        {
                          name = "home";
                          mountPath = "/home/happier";
                        }
                        {
                          name = "tmp";
                          mountPath = "/tmp";
                        }
                        run
                      ];
                    }
                    # The work funnel (plan 06): the only writer of the coordination state. No workspace: the sessions do
                    # the git work. Its two sockets are in /run/happiest (the proxy, the terminal of the daemon).
                    ++ lib.optional funnelCfg.enable {
                      name = "funnel";
                      image = ref daemonImage;
                      imagePullPolicy = "Never";
                      command = [
                        "/bin/happiest-funnel"
                        "--state"
                        "/var/lib/happiest-funnel"
                        "serve"
                        "--session-socket"
                        "/run/happiest/funnel.sock"
                        "--local-socket"
                        "/run/happiest/funnel-local.sock"
                      ];
                      env = [
                        (env "HAPPIEST_USER" user)
                        (env "HOME" "/tmp")
                      ];
                      inherit (funnelCfg) resources;
                      securityContext = restricted;
                      volumeMounts = [
                        run
                        {
                          name = "funnel";
                          mountPath = "/var/lib/happiest-funnel";
                        }
                        {
                          name = "tmp";
                          mountPath = "/tmp";
                        }
                      ];
                    }
                    # The dispatcher of the work funnel (plan 06, "The dispatcher"): a trusted local client of the funnel.
                    # It starts and wakes sessions with the Happier CLI: the home volume of Happier (its credential), the
                    # daemon on the loopback of the pod. No workspace.
                    ++ lib.optional dispatcherCfg.enable {
                      name = "dispatcher";
                      image = ref daemonImage;
                      imagePullPolicy = "Never";
                      command = [
                        "/bin/happiest-funnel"
                        "--socket"
                        "/run/happiest/funnel-local.sock"
                        "dispatch"
                        "--workspaces"
                        "/workspaces"
                      ];
                      env = [
                        (env "HAPPIEST_USER" user)
                        (env "HOME" "/home/happier")
                        (env "TMPDIR" "/tmp")
                      ];
                      inherit (dispatcherCfg) resources;
                      securityContext = restricted;
                      volumeMounts = [
                        run
                        {
                          name = "home";
                          mountPath = "/home/happier";
                        }
                        {
                          name = "tmp";
                          mountPath = "/tmp";
                        }
                      ];
                    }
                    ++ [
                      {
                        name = "proxy";
                        image = ref daemonImage;
                        imagePullPolicy = "Never";
                        command = [
                          "/bin/happiest-proxy"
                          "--reap-interval"
                          reapInterval
                          "--reap-grace"
                          reapGrace
                          "--claude-token-file"
                          "/var/run/happiest/claude/token"
                        ]
                        ++ lib.optionals (gitHosts != [ ]) [
                          "--git-hosts"
                          (builtins.toJSON gitHosts)
                          "--git-push-prefix"
                          gitPushPrefix
                        ]
                        ++ (
                          if mcpAllowTools == null then
                            [ "--mcp-all-tools" ]
                          else
                            lib.concatMap (t: [
                              "--mcp-allow-tool"
                              t
                            ]) mcpAllowTools
                        )
                        ++ lib.concatMap (t: [
                          "--mcp-role-tool"
                          t
                        ]) mcpRoleTools
                        ++ lib.concatMap (b: [
                          "--mcp-spawn-backend"
                          b
                        ]) mcpSpawnBackends
                        ++ lib.optionals (sessionNotes != "") [
                          "--session-notes"
                          sessionNotes
                        ]
                        ++ lib.optionals funnelCfg.enable [
                          "--funnel-socket"
                          "/run/happiest/funnel.sock"
                        ]
                        ++ [
                          "--model-max-session-requests"
                          (toString limitsCfg.perSession)
                          "--model-max-day-requests"
                          (toString limitsCfg.perDay)
                        ]
                        ++ lib.optionals metricsOn [
                          "--metrics-listen"
                          ":${toString metricsPort}"
                        ]
                        ++ lib.optionals portalCfg.enable [
                          "--portal-listen"
                          ":${toString portalPort}"
                        ]
                        ++ lib.optionals gateOn [
                          "--build-listen"
                          ":${toString gatePort}"
                          "--build-machines"
                          (builtins.toJSON buildMachines)
                          "--build-workspaces"
                          (builtins.toJSON userBuildWorkspaces)
                          "--build-max-parallel"
                          (toString buildLimitsCfg.maxParallel)
                          "--build-max-connections"
                          (toString buildLimitsCfg.maxConnections)
                          "--build-queue-timeout"
                          buildLimitsCfg.queueTimeout
                        ]
                        ++ proxyArgs;
                        env = common;
                        ports = [
                          {
                            name = "proxy";
                            containerPort = 7001;
                          }
                        ]
                        ++ lib.optional portalCfg.enable {
                          name = "pairing";
                          containerPort = portalPort;
                        }
                        ++ lib.optional metricsOn {
                          name = "metrics";
                          containerPort = metricsPort;
                        }
                        ++ lib.optional gateOn {
                          name = "gate";
                          containerPort = gatePort;
                        };
                        resources = proxyResources;
                        securityContext = restricted;
                        volumeMounts = [
                          run
                          # The setup token (ADR-0011): only this container has it. `happiest login claude` writes the
                          # Secret; the kubelet updates the file, and the proxy reads it again.
                          {
                            name = "claude-token";
                            mountPath = "/var/run/happiest/claude";
                            readOnly = true;
                          }
                        ]
                        # The build gate: the key of the admin (only this container), and a private directory for ssh.
                        ++ lib.optionals gateOn [
                          {
                            name = "build-key";
                            mountPath = "/var/run/happiest/build";
                            readOnly = true;
                          }
                          {
                            name = "gate";
                            mountPath = "/var/lib/happiest-gate";
                          }
                        ];
                      }
                    ];
                  volumes = [
                    {
                      name = "workspaces";
                      persistentVolumeClaim.claimName = ws;
                    }
                    {
                      name = "claude";
                      persistentVolumeClaim.claimName = claude;
                    }
                    {
                      name = "home";
                      persistentVolumeClaim.claimName = home;
                    }
                    {
                      name = "tmp";
                      emptyDir = { };
                    }
                    {
                      name = "run";
                      emptyDir = { };
                    }
                  ]
                  ++ lib.optional nixCfg.enable {
                    name = "nix";
                    persistentVolumeClaim = {
                      claimName = nixClaim;
                      readOnly = true;
                    };
                  }
                  ++ lib.optional funnelCfg.enable {
                    name = "funnel";
                    persistentVolumeClaim.claimName = funnelClaim;
                  }
                  ++ [
                    {
                      name = "claude-token";
                      secret = {
                        secretName = "claude-oauth-${user}";
                        optional = true;
                        # 0440: the files belong to root and to the group fsGroup (1000), the user of the proxy.
                        defaultMode = 288;
                      };
                    }
                  ]
                  ++ lib.optionals gateOn [
                    {
                      name = "build-key";
                      secret = {
                        secretName = "happiest-build-${user}";
                        optional = true;
                        defaultMode = 288;
                      };
                    }
                    {
                      name = "gate";
                      emptyDir.medium = "Memory";
                    }
                  ];
                };
              };
            };
          }
          # Session pods: ACP only from the daemon of their user.
          {
            apiVersion = "networking.k8s.io/v1";
            kind = "NetworkPolicy";
            metadata = meta "sessions-${user}" "session" { "happiest.dev/user" = user; };
            spec = {
              podSelector.matchLabels = sessionSelector user;
              policyTypes = [ "Ingress" ] ++ lib.optional (sessionEgress == "restricted") "Egress";
              ingress = [
                {
                  from = [ { podSelector.matchLabels = daemonSelector user; } ];
                  ports = [
                    {
                      protocol = "TCP";
                      port = 7000;
                    }
                  ];
                }
              ];
            }
            // lib.optionalAttrs (sessionEgress == "restricted") {
              egress = [
                dns
                {
                  to = [ { podSelector.matchLabels = daemonSelector user; } ];
                  ports = [
                    {
                      protocol = "TCP";
                      port = 7001;
                    }
                  ];
                }
              ]
              ++ lib.optional nixCfg.enable {
                to = [ { podSelector.matchLabels = nixSelector user; } ];
                ports = [
                  {
                    protocol = "TCP";
                    port = nixPort;
                  }
                ];
              };
            };
          }
          # The daemon pod: the proxy only for the session pods of its user. Egress stays open: Happier needs its
          # relay, the proxy needs the model API and the git hosts, the launcher the k8s API.
          {
            apiVersion = "networking.k8s.io/v1";
            kind = "NetworkPolicy";
            metadata = meta "daemon-${user}" "daemon" { "happiest.dev/user" = user; };
            spec = {
              podSelector.matchLabels = daemonSelector user;
              policyTypes = [ "Ingress" ];
              ingress = [
                {
                  from = [ { podSelector.matchLabels = sessionSelector user; } ];
                  ports = [
                    {
                      protocol = "TCP";
                      port = 7001;
                    }
                  ];
                }
              ]
              # The metrics port: only the namespace of the scraper.
              ++ lib.optional metricsOn {
                from = [ { namespaceSelector.matchLabels."kubernetes.io/metadata.name" = metricsNamespace; } ];
                ports = [
                  {
                    protocol = "TCP";
                    port = metricsPort;
                  }
                ];
              }
              # The build gate: only the Nix builder of the user (plan 02, "Build gate").
              ++ lib.optional gateOn {
                from = [ { podSelector.matchLabels = nixSelector user; } ];
                ports = [
                  {
                    protocol = "TCP";
                    port = gatePort;
                  }
                ];
              }
              # The pairing port: only the portal (plan 02, "Portal").
              ++ lib.optional portalCfg.enable {
                from = [
                  {
                    namespaceSelector.matchLabels."kubernetes.io/metadata.name" = portalCfg.namespace;
                    podSelector.matchLabels = appLabels "portal";
                  }
                ];
                ports = [
                  {
                    protocol = "TCP";
                    port = portalPort;
                  }
                ];
              };
            };
          }
        ]
        ++ lib.optionals nixCfg.enable nixDocs
        ++ lib.optional (userClaudeConfig != null) (claudeConfigMap user namespace userClaudeConfig)
        ++ lib.optional (portalCfg.enable || metricsOn || gateOn) {
          apiVersion = "v1";
          kind = "Service";
          metadata = meta "happier-daemon" "daemon" userLabel;
          spec = {
            selector = daemonSelector user;
            ports =
              lib.optional portalCfg.enable {
                name = "pairing";
                port = portalPort;
                targetPort = portalPort;
              }
              ++ lib.optional metricsOn {
                name = "metrics";
                port = metricsPort;
                targetPort = metricsPort;
              }
              ++ lib.optional gateOn {
                name = "gate";
                port = gatePort;
                targetPort = gatePort;
              };
          };
        };

      portalDocs =
        let
          inherit (portalCfg) namespace;
          meta = name: {
            inherit name namespace;
            labels = appLabels "portal";
          };
          redirect = "https://${portalCfg.host}${portalCfg.path}/oauth2/callback";
        in
        [
          {
            apiVersion = "v1";
            kind = "Namespace";
            metadata = {
              name = namespace;
              labels = appLabels "portal" // instanceLabel // {
                "pod-security.kubernetes.io/enforce" = "restricted";
                "pod-security.kubernetes.io/enforce-version" = "latest";
              };
            };
          }
          {
            apiVersion = "v1";
            kind = "ServiceAccount";
            metadata = meta "happiest-portal";
            # The portal needs no rights in Kubernetes.
            automountServiceAccountToken = false;
          }
          {
            apiVersion = "apps/v1";
            kind = "Deployment";
            metadata = meta "happiest-portal";
            spec = {
              replicas = 1;
              selector.matchLabels = appLabels "portal";
              template = {
                metadata.labels = appLabels "portal";
                spec = {
                  serviceAccountName = "happiest-portal";
                  automountServiceAccountToken = false;
                  enableServiceLinks = false;
                  securityContext = {
                    runAsNonRoot = true;
                    runAsUser = 1000;
                    runAsGroup = 1000;
                    seccompProfile.type = "RuntimeDefault";
                  };
                  containers = [
                    {
                      name = "portal";
                      image = ref daemonImage;
                      imagePullPolicy = "Never";
                      command = [
                        "/bin/happiest-portal"
                        "--listen"
                        ":8080"
                        "--issuer"
                        portalCfg.issuer
                        "--client-id"
                        portalCfg.clientId
                        "--users"
                        (lib.concatStringsSep "," users)
                        "--namespace-prefix"
                        namespacePrefix
                        "--daemon-port"
                        (toString portalPort)
                        "--base-path"
                        portalCfg.path
                      ]
                      ++ lib.optionals (portalCfg.jwksUrl != null) [
                        "--jwks-url"
                        portalCfg.jwksUrl
                      ]
                      ++ lib.optionals provisionOn [
                        "--provision-url"
                        provisionURL
                      ];
                      ports = [
                        {
                          name = "http";
                          containerPort = 8080;
                        }
                      ];
                      readinessProbe.httpGet = {
                        path = "${portalCfg.path}/healthz";
                        port = 8080;
                      };
                      resources.requests = {
                        cpu = "10m";
                        memory = "32Mi";
                      };
                      securityContext = restricted;
                    }
                  ];
                };
              };
            };
          }
          {
            apiVersion = "v1";
            kind = "Service";
            metadata = meta "happiest-portal";
            spec = {
              selector = appLabels "portal";
              ports = [
                {
                  name = "http";
                  port = 80;
                  targetPort = 8080;
                }
              ];
            };
          }
          # Only the Envoy proxies reach the portal (they did the OIDC login).
          {
            apiVersion = "networking.k8s.io/v1";
            kind = "NetworkPolicy";
            metadata = meta "happiest-portal";
            spec = {
              podSelector.matchLabels = appLabels "portal";
              policyTypes = [ "Ingress" ];
              ingress = [
                {
                  from = [
                    { namespaceSelector.matchLabels."kubernetes.io/metadata.name" = portalCfg.envoyNamespace; }
                  ];
                  ports = [
                    {
                      protocol = "TCP";
                      port = 8080;
                    }
                  ];
                }
              ];
            };
          }
        ]
        ++ lib.optionals portalCfg.routes [
          {
            apiVersion = "gateway.networking.k8s.io/v1";
            kind = "HTTPRoute";
            metadata = meta "happiest-portal";
            spec = {
              parentRefs = [ portalCfg.gateway ];
              hostnames = [ portalCfg.host ];
              rules = [
                {
                  matches = [
                    {
                      path = {
                        type = "PathPrefix";
                        value = portalCfg.path;
                      };
                    }
                  ];
                  backendRefs = [
                    {
                      kind = "Service";
                      name = "happiest-portal";
                      port = 80;
                    }
                  ];
                }
              ];
            };
          }
          {
            apiVersion = "gateway.envoyproxy.io/v1alpha1";
            kind = "SecurityPolicy";
            metadata = meta "happiest-portal";
            spec = {
              targetRefs = [
                {
                  group = "gateway.networking.k8s.io";
                  kind = "HTTPRoute";
                  name = "happiest-portal";
                }
              ];
              oidc = {
                provider.issuer = portalCfg.issuer;
                clientID = portalCfg.clientId;
                clientSecret = {
                  group = "";
                  kind = "Secret";
                  name = portalCfg.clientSecret;
                };
                redirectURL = redirect;
                logoutPath = "${portalCfg.path}/logout";
                forwardAccessToken = true;
                scopes = [
                  "openid"
                  "profile"
                ];
              };
            };
          }
        ]
        ++ lib.optional portalCfg.realm {
          apiVersion = "k8s.keycloak.org/v2alpha1";
          kind = "KeycloakRealmImport";
          metadata = {
            name = "happiest";
            inherit (portalCfg.keycloak) namespace;
            labels = appLabels "portal";
          };
          spec = {
            keycloakCRName = portalCfg.keycloak.name;
            # Keycloak imports the realm once, when it does not exist (question 31). The client secret is not here:
            # Keycloak makes it; the admin copies it into the Secret of the portal.
            realm = {
              realm = "happiest";
              enabled = true;
              registrationAllowed = false;
              loginWithEmailAllowed = false;
              groups = [
                { name = "happiest-users"; }
                { name = "happiest-admins"; }
              ];
              clients = [
                {
                  clientId = portalCfg.clientId;
                  name = "happiest portal";
                  protocol = "openid-connect";
                  publicClient = false;
                  standardFlowEnabled = true;
                  directAccessGrantsEnabled = false;
                  redirectUris = [ redirect ];
                  webOrigins = [ "https://${portalCfg.host}" ];
                  protocolMappers = [
                    {
                      name = "groups";
                      protocol = "openid-connect";
                      protocolMapper = "oidc-group-membership-mapper";
                      config = {
                        "claim.name" = "groups";
                        "full.path" = "false";
                        "access.token.claim" = "true";
                        "id.token.claim" = "true";
                        "userinfo.token.claim" = "true";
                      };
                    }
                  ];
                }
              ];
            };
          };
        };

      # Provisioning (ADR-0019): the objects of a user for the placeholder user, and a CEL value from a Nix value in
      # which each placeholder becomes `variables.user` (for the exact checks of the admission policy).
      ph = provisionCfg.placeholder;
      template = perUser ph;
      celQuote = str: "'" + lib.replaceStrings [ "\\" "'" ] [ "\\\\" "\\'" ] str + "'";
      cel =
        v:
        if builtins.isString v then
          lib.concatMapStringsSep " + variables.user + " celQuote (lib.splitString ph v)
        else if builtins.isList v then
          "[" + lib.concatMapStringsSep ", " cel v + "]"
        else if builtins.isAttrs v then
          "{" + lib.concatStringsSep ", " (lib.mapAttrsToList (k: x: "${celQuote k}: ${cel x}") v) + "}"
        else if builtins.isBool v then
          (if v then "true" else "false")
        else if v == null then
          "null"
        else
          toString v;
      templateOf = kind: lib.findFirst (d: d.kind == kind) (throw "provision: no ${kind} in the template") template;
      provisionSA = "happiest-provision";
      provisionPolicy = "${instance}-provisioner";
      provisionImages = map ref [
        daemonImage
        sessionImage
      ];
      provisionDocs =
        let
          namespace = portalCfg.namespace;
          meta = name: {
            inherit name namespace;
            labels = appLabels "provision";
          };
          verbs = [
            "get"
            "create"
            "patch"
          ];
          role = templateOf "Role";
          binding = templateOf "RoleBinding";
          pod = "object.spec.template.spec";
        in
        [
          {
            apiVersion = "v1";
            kind = "ConfigMap";
            metadata = meta "happiest-provision-template";
            # mkK3sManifest stays the one definition of the parts of a user: the check provision-template shows that
            # the template with a user name is the same as the objects of this user.
            data."template.json" = builtins.toJSON template;
          }
          {
            apiVersion = "v1";
            kind = "ServiceAccount";
            metadata = meta provisionSA;
          }
          # The only ServiceAccount of the instance that makes namespaces and role bindings. The admission policy
          # below limits it to the objects of a user of the shape of the template.
          {
            apiVersion = "rbac.authorization.k8s.io/v1";
            kind = "ClusterRole";
            metadata = clusterMeta provisionPolicy "provision";
            rules = [
              {
                apiGroups = [ "" ];
                resources = [
                  "namespaces"
                  "serviceaccounts"
                  "configmaps"
                  "services"
                  "persistentvolumeclaims"
                  "resourcequotas"
                ];
                inherit verbs;
              }
              {
                apiGroups = [ "apps" ];
                resources = [ "deployments" ];
                inherit verbs;
              }
              {
                apiGroups = [ "networking.k8s.io" ];
                resources = [ "networkpolicies" ];
                inherit verbs;
              }
              {
                apiGroups = [ "rbac.authorization.k8s.io" ];
                resources = [
                  "roles"
                  "rolebindings"
                ];
                inherit verbs;
              }
              # The Role of the daemon has rights that the provisioner does not have (pods): escalate and bind only
              # for this Role (a server-side apply names it in the path).
              # The update of the provisioned users at the start: the list of the namespaces of happiest.
              {
                apiGroups = [ "" ];
                resources = [ "namespaces" ];
                verbs = [ "list" ];
              }
              {
                apiGroups = [ "rbac.authorization.k8s.io" ];
                resources = [ "roles" ];
                resourceNames = [ role.metadata.name ];
                verbs = [
                  "escalate"
                  "bind"
                ];
              }
            ];
          }
          {
            apiVersion = "rbac.authorization.k8s.io/v1";
            kind = "ClusterRoleBinding";
            metadata = clusterMeta provisionPolicy "provision";
            roleRef = {
              apiGroup = "rbac.authorization.k8s.io";
              kind = "ClusterRole";
              name = provisionPolicy;
            };
            subjects = [
              {
                kind = "ServiceAccount";
                name = provisionSA;
                inherit namespace;
              }
            ];
          }
          {
            apiVersion = "admissionregistration.k8s.io/v1";
            kind = "ValidatingAdmissionPolicy";
            metadata = clusterMeta provisionPolicy "policy";
            spec = {
              failurePolicy = "Fail";
              matchConstraints.resourceRules = [
                {
                  apiGroups = [ "" ];
                  apiVersions = [ "v1" ];
                  operations = [
                    "CREATE"
                    "UPDATE"
                  ];
                  resources = [
                    "namespaces"
                    "serviceaccounts"
                    "configmaps"
                    "services"
                    "persistentvolumeclaims"
                    "resourcequotas"
                  ];
                }
                {
                  apiGroups = [ "apps" ];
                  apiVersions = [ "v1" ];
                  operations = [
                    "CREATE"
                    "UPDATE"
                  ];
                  resources = [ "deployments" ];
                }
                {
                  apiGroups = [ "networking.k8s.io" ];
                  apiVersions = [ "v1" ];
                  operations = [
                    "CREATE"
                    "UPDATE"
                  ];
                  resources = [ "networkpolicies" ];
                }
                {
                  apiGroups = [ "rbac.authorization.k8s.io" ];
                  apiVersions = [ "v1" ];
                  operations = [
                    "CREATE"
                    "UPDATE"
                  ];
                  resources = [
                    "roles"
                    "rolebindings"
                  ];
                }
              ];
              matchConditions = [
                {
                  name = "provisioner";
                  expression = "request.userInfo.username == 'system:serviceaccount:${namespace}:${provisionSA}'";
                }
              ];
              variables = [
                {
                  name = "isNs";
                  expression = "request.kind.kind == 'Namespace'";
                }
                {
                  name = "labels";
                  expression = "has(object.metadata.labels) ? object.metadata.labels : {}";
                }
                {
                  name = "user";
                  expression = "variables.labels[?'happiest.dev/user'].orValue('')";
                }
                {
                  name = "ns";
                  expression = "'${namespacePrefix}-' + variables.user";
                }
              ];
              validations = [
                {
                  expression = "variables.user.matches('^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$')";
                  message = "an object of the provisioner has the label happiest.dev/user with a valid user name";
                }
                {
                  expression = "!variables.isNs || (object.metadata.name == variables.ns && variables.labels[?'happiest.dev/instance'].orValue('') == '${instance}' && variables.labels[?'app.kubernetes.io/name'].orValue('') == '${instance}')";
                  message = "the provisioner makes only the namespace ${namespacePrefix}-<user> with the labels of the instance ${instance}";
                }
                {
                  expression = "variables.isNs || (request.namespace == variables.ns && namespaceObject.metadata.labels[?'happiest.dev/instance'].orValue('') == '${instance}' && namespaceObject.metadata.labels[?'happiest.dev/user'].orValue('') == variables.user)";
                  message = "an object of the provisioner is in the namespace of its user, of the instance ${instance}";
                }
                {
                  expression = "request.kind.kind != 'Role' || (object.metadata.name == ${cel role.metadata.name} && object.rules == ${cel role.rules})";
                  message = "the only Role is the Role of the daemon, with exactly its rules";
                }
                {
                  expression = "request.kind.kind != 'RoleBinding' || (object.roleRef == ${cel binding.roleRef} && object.subjects == ${cel binding.subjects})";
                  message = "the only RoleBinding binds the Role of the daemon to the ServiceAccount of the daemon";
                }
                {
                  expression = "request.kind.kind != 'Deployment' || (${pod}.containers.all(c, c.image in ${cel provisionImages}) && ${pod}.?initContainers.orValue([]).all(c, c.image in ${cel provisionImages}) && size(${pod}.?ephemeralContainers.orValue([])) == 0 && !${pod}.?hostNetwork.orValue(false) && !${pod}.?hostPID.orValue(false) && !${pod}.?hostIPC.orValue(false) && ${pod}.?volumes.orValue([]).all(v, !has(v.hostPath)) && ${pod}.containers.all(c, !c.?securityContext.?privileged.orValue(false)) && ${pod}.?serviceAccountName.orValue('') in ['happier-daemon-' + variables.user, 'happier-session'])";
                  message = "a Deployment of the provisioner runs only the images of the instance, without host access, with the ServiceAccounts of its user";
                }
                {
                  expression = "request.kind.kind != 'Service' || object.spec.?type.orValue('ClusterIP') == 'ClusterIP'";
                  message = "a Service of the provisioner is of the type ClusterIP";
                }
                {
                  # An update keeps the volume that the binder set (volumeName): the provisioner cannot select a volume.
                  expression = "request.kind.kind != 'PersistentVolumeClaim' || (object.spec.?storageClassName.orValue('') == '${storageClass}' && !has(object.spec.dataSource) && !has(object.spec.dataSourceRef) && (!has(object.spec.volumeName) || (request.operation == 'UPDATE' && oldObject.spec.?volumeName.orValue('') == object.spec.volumeName)))";
                  message = "a PVC of the provisioner has the StorageClass ${storageClass}, no data source, and no other volume";
                }
                {
                  expression = "request.kind.kind != 'ServiceAccount' || object.metadata.name in ['happier-daemon-' + variables.user, 'happier-session']";
                  message = "the ServiceAccounts of the provisioner are the ServiceAccounts of the daemon and of the sessions";
                }
                {
                  expression = "request.kind.kind != 'ConfigMap' || object.metadata.name == 'happiest-claude-config'";
                  message = "the only ConfigMap of the provisioner is happiest-claude-config";
                }
              ];
            };
          }
          {
            apiVersion = "admissionregistration.k8s.io/v1";
            kind = "ValidatingAdmissionPolicyBinding";
            metadata = clusterMeta provisionPolicy "policy";
            spec = {
              policyName = provisionPolicy;
              validationActions = [ "Deny" ];
            };
          }
          {
            apiVersion = "apps/v1";
            kind = "Deployment";
            metadata = meta "happiest-provision";
            spec = {
              replicas = 1;
              selector.matchLabels = appLabels "provision";
              template = {
                metadata.labels = appLabels "provision";
                # A new template changes this hash, thus the deploy restarts the provisioner, and it updates the
                # provisioned users (plan 02, "Provisioning at the first login").
                metadata.annotations."happiest.dev/template" = builtins.hashString "sha256" (builtins.toJSON template);
                spec = {
                  serviceAccountName = provisionSA;
                  enableServiceLinks = false;
                  securityContext = {
                    runAsNonRoot = true;
                    runAsUser = 1000;
                    runAsGroup = 1000;
                    seccompProfile.type = "RuntimeDefault";
                  };
                  containers = [
                    {
                      name = "provision";
                      image = ref daemonImage;
                      imagePullPolicy = "Never";
                      command = [
                        "/bin/happiest-provision"
                        "--listen"
                        ":8080"
                        "--issuer"
                        portalCfg.issuer
                        "--client-id"
                        portalCfg.clientId
                        "--group"
                        provisionCfg.group
                        "--namespace-prefix"
                        namespacePrefix
                        "--template"
                        "/etc/happiest-provision/template.json"
                        "--placeholder"
                        ph
                      ]
                      ++ lib.optionals (portalCfg.jwksUrl != null) [
                        "--jwks-url"
                        portalCfg.jwksUrl
                      ];
                      ports = [
                        {
                          name = "http";
                          containerPort = 8080;
                        }
                      ];
                      readinessProbe.httpGet = {
                        path = "/healthz";
                        port = 8080;
                      };
                      inherit (provisionCfg) resources;
                      securityContext = restricted;
                      volumeMounts = [
                        {
                          name = "template";
                          mountPath = "/etc/happiest-provision";
                          readOnly = true;
                        }
                      ];
                    }
                  ];
                  volumes = [
                    {
                      name = "template";
                      configMap.name = "happiest-provision-template";
                    }
                  ];
                };
              };
            };
          }
          {
            apiVersion = "v1";
            kind = "Service";
            metadata = meta "happiest-provision";
            spec = {
              selector = appLabels "provision";
              ports = [
                {
                  name = "http";
                  port = 80;
                  targetPort = 8080;
                }
              ];
            };
          }
          # Only the portal of the instance reaches the provisioner.
          {
            apiVersion = "networking.k8s.io/v1";
            kind = "NetworkPolicy";
            metadata = meta "happiest-provision";
            spec = {
              podSelector.matchLabels = appLabels "provision";
              policyTypes = [ "Ingress" ];
              ingress = [
                {
                  from = [ { podSelector.matchLabels = appLabels "portal"; } ];
                  ports = [
                    {
                      protocol = "TCP";
                      port = 8080;
                    }
                  ];
                }
              ];
            };
          }
        ];

      # The pods that a daemon makes (ADR-0014): the daemon pod belongs to its user (the Happier terminal), thus the
      # policy, not the daemon, decides what a session pod can be. It applies to requests of the service accounts
      # happier-daemon-* in the namespaces of happiest.
      sessionPodPolicy = {
        apiVersion = "admissionregistration.k8s.io/v1";
        kind = "ValidatingAdmissionPolicy";
        metadata = clusterMeta "${instance}-session-pods" "policy";
        spec = {
          failurePolicy = "Fail";
          matchConstraints.resourceRules = [
            {
              apiGroups = [ "" ];
              apiVersions = [ "v1" ];
              operations = [
                "CREATE"
                "UPDATE"
              ];
              resources = [ "pods" ];
            }
          ];
          matchConditions = [
            {
              name = "daemon";
              expression = "request.userInfo.username.startsWith('system:serviceaccount:' + request.namespace + ':happier-daemon-')";
            }
          ];
          variables = [
            {
              name = "user";
              expression = "namespaceObject.metadata.labels[?'happiest.dev/user'].orValue('')";
            }
            {
              name = "volumes";
              expression = "has(object.spec.volumes) ? object.spec.volumes : []";
            }
            {
              name = "legacy";
              expression = "'happiest-workspaces-' + variables.user";
            }
            {
              name = "wsVolumes";
              expression = "variables.volumes.filter(v, has(v.persistentVolumeClaim) && (v.persistentVolumeClaim.claimName == variables.legacy || v.persistentVolumeClaim.claimName.startsWith('happiest-ws-' + variables.user + '-')))";
            }
            {
              name = "legacyVolumes";
              expression = "variables.volumes.filter(v, has(v.persistentVolumeClaim) && v.persistentVolumeClaim.claimName == variables.legacy).map(v, v.name)";
            }
          ];
          validations = [
            {
              expression = "variables.user != ''";
              message = "the namespace has no label happiest.dev/user";
            }
            {
              expression = "object.metadata.labels[?'happiest.dev/user'].orValue('') == variables.user && object.metadata.labels[?'app.kubernetes.io/component'].orValue('') == 'session'";
              message = "a session pod needs the labels of its user and component=session";
            }
            {
              expression = "object.spec.?serviceAccountName.orValue('') == 'happier-session' && object.spec.?automountServiceAccountToken.orValue(true) == false";
              message = "a session pod uses the service account happier-session, without token";
            }
            {
              expression = "size(object.spec.containers) == 1 && object.spec.containers.all(c, c.image == '${ref sessionImage}') && size(object.spec.?initContainers.orValue([])) == 0 && size(object.spec.?ephemeralContainers.orValue([])) == 0";
              message = "a session pod has one container with the session image";
            }
            {
              expression = "variables.volumes.all(v, has(v.emptyDir) || (has(v.configMap) && v.configMap.name == 'happiest-claude-config') || (has(v.persistentVolumeClaim) && (v.persistentVolumeClaim.claimName in [variables.legacy, 'happiest-claude-' + variables.user] || v.persistentVolumeClaim.claimName.startsWith('happiest-ws-' + variables.user + '-') || (v.persistentVolumeClaim.claimName == 'happiest-nix-' + variables.user && v.persistentVolumeClaim.?readOnly.orValue(false) == true))))";
              message = "a session pod has only emptyDir volumes, the ConfigMap happiest-claude-config and the PVCs of its user (the Nix store read-only)";
            }
            # ADR-0015: one workspace; a directory of the old PVC only with subPath.
            {
              expression = "size(variables.wsVolumes) <= 1";
              message = "a session pod mounts at most one workspace";
            }
            {
              expression = "object.spec.containers.all(c, c.?volumeMounts.orValue([]).all(m, !(m.name in variables.legacyVolumes) || m.?subPath.orValue('') != ''))";
              message = "a session pod mounts only one directory (subPath) of the PVC happiest-workspaces";
            }
          ]
          ++ lib.optional (runtimeClass != "") {
            expression = "object.spec.?runtimeClassName.orValue('') == '${runtimeClass}'";
            message = "a session pod runs with the RuntimeClass ${runtimeClass}";
          };
        };
      };

      # The workspaces (ADR-0015): the daemon makes the PVC of a workspace and adds its volume to its own Deployment
      # and to the Deployment of the Nix builder. The Role permits only these two Deployments; this policy permits
      # only the new volume. The rest of the pod templates (runtime class, service account, images, other volumes)
      # stays as the manifest made it.
      daemonChangesPolicy = {
        apiVersion = "admissionregistration.k8s.io/v1";
        kind = "ValidatingAdmissionPolicy";
        metadata = clusterMeta "${instance}-daemon-changes" "policy";
        spec = {
          failurePolicy = "Fail";
          matchConstraints.resourceRules = [
            {
              apiGroups = [ "" ];
              apiVersions = [ "v1" ];
              operations = [
                "CREATE"
                "UPDATE"
              ];
              resources = [ "persistentvolumeclaims" ];
            }
            {
              apiGroups = [ "apps" ];
              apiVersions = [ "v1" ];
              operations = [ "UPDATE" ];
              resources = [ "deployments" ];
            }
          ];
          matchConditions = [
            {
              name = "daemon";
              expression = "request.userInfo.username.startsWith('system:serviceaccount:' + request.namespace + ':happier-daemon-')";
            }
          ];
          variables = [
            {
              name = "user";
              expression = "namespaceObject.metadata.labels[?'happiest.dev/user'].orValue('')";
            }
            {
              name = "pvc";
              expression = "request.kind.kind == 'PersistentVolumeClaim'";
            }
            {
              name = "prefix";
              expression = "'happiest-ws-' + variables.user + '-'";
            }
          ];
          validations = [
            {
              expression = "variables.user != ''";
              message = "the namespace has no label happiest.dev/user";
            }
            {
              expression = "!variables.pvc || (request.operation == 'CREATE' && object.metadata.name.startsWith(variables.prefix) && object.metadata.labels[?'happiest.dev/user'].orValue('') == variables.user && object.metadata.labels[?'app.kubernetes.io/component'].orValue('') == 'workspace' && object.metadata.name == variables.prefix + object.metadata.labels[?'happiest.dev/workspace'].orValue(''))";
              message = "the daemon makes only workspace PVCs: happiest-ws-<user>-<name>, with the labels of the workspace";
            }
            {
              expression = "!variables.pvc || (object.spec.?storageClassName.orValue('') == '${storageClass}' && !has(object.spec.dataSource) && !has(object.spec.dataSourceRef) && !has(object.spec.volumeName) && quantity(object.spec.resources.requests[?'storage'].orValue('0')).compareTo(quantity('${workspaceMaxSize}')) <= 0)";
              message = "a workspace PVC has the StorageClass ${storageClass}, no data source, and at most ${workspaceMaxSize}";
            }
            {
              expression = "variables.pvc || object.metadata.name in ['happier-daemon-' + variables.user, 'happiest-nix-' + variables.user]";
              message = "the daemon changes only its own Deployment and the Deployment of its Nix builder";
            }
            {
              expression = "variables.pvc || (object.spec.template.spec.?runtimeClassName.orValue('') == oldObject.spec.template.spec.?runtimeClassName.orValue('') && object.spec.template.spec.?serviceAccountName.orValue('') == oldObject.spec.template.spec.?serviceAccountName.orValue('') && object.spec.template.spec.?automountServiceAccountToken == oldObject.spec.template.spec.?automountServiceAccountToken && object.spec.template.spec.?securityContext == oldObject.spec.template.spec.?securityContext && object.spec.template.spec.?hostNetwork == oldObject.spec.template.spec.?hostNetwork && object.spec.template.spec.?hostPID == oldObject.spec.template.spec.?hostPID && object.spec.template.spec.?hostIPC == oldObject.spec.template.spec.?hostIPC && object.spec.template.metadata == oldObject.spec.template.metadata && object.spec.replicas == oldObject.spec.replicas)";
              message = "the daemon cannot change the runtime class, service account, security context, labels or replicas";
            }
            {
              expression = "variables.pvc || (object.spec.template.spec.containers.map(c, [c.name, c.image]) == oldObject.spec.template.spec.containers.map(c, [c.name, c.image]) && object.spec.template.spec.?initContainers.orValue([]) == oldObject.spec.template.spec.?initContainers.orValue([]) && object.spec.template.spec.containers.all(c, oldObject.spec.template.spec.containers.exists(o, o.name == c.name && o.?command == c.?command && o.?args == c.?args && o.?env == c.?env && o.?envFrom == c.?envFrom && o.?securityContext == c.?securityContext && o.?resources == c.?resources && o.?ports == c.?ports && o.?workingDir == c.?workingDir && o.?lifecycle == c.?lifecycle && o.?livenessProbe == c.?livenessProbe && o.?readinessProbe == c.?readinessProbe && o.?startupProbe == c.?startupProbe && o.?volumeDevices == c.?volumeDevices)))";
              message = "the daemon can only add volume mounts to the containers";
            }
            {
              expression = "variables.pvc || object.spec.template.spec.?volumes.orValue([]).all(v, v in oldObject.spec.template.spec.?volumes.orValue([]) || (v.name.startsWith('ws-') && has(v.persistentVolumeClaim) && v.persistentVolumeClaim.claimName == variables.prefix + v.name.substring(3)))";
              message = "the daemon can only add the volume ws-<name> of the PVC happiest-ws-<user>-<name>";
            }
            {
              expression = "variables.pvc || object.spec.template.spec.containers.all(c, c.?volumeMounts.orValue([]).all(m, !m.name.startsWith('ws-') || (m.mountPath == '/workspaces/' + m.name.substring(3) && m.?subPath.orValue('') == '' && m.?subPathExpr.orValue('') == '')) && c.?volumeMounts.orValue([]).all(m, m.name.startsWith('ws-') || oldObject.spec.template.spec.containers.exists(o, o.name == c.name && m in o.?volumeMounts.orValue([]))))";
              message = "a workspace volume ws-<name> mounts at /workspaces/<name>; other mounts do not change";
            }
          ];
        };
      };

      docs = [
        {
          apiVersion = "storage.k8s.io/v1";
          kind = "StorageClass";
          metadata = clusterMeta storageClass "storage";
          provisioner = storageProvisioner;
          reclaimPolicy = "Retain";
          volumeBindingMode = "WaitForFirstConsumer";
        }
        sessionPodPolicy
        {
          apiVersion = "admissionregistration.k8s.io/v1";
          kind = "ValidatingAdmissionPolicyBinding";
          metadata = clusterMeta "${instance}-session-pods" "policy";
          spec = {
            policyName = "${instance}-session-pods";
            validationActions = [ "Deny" ];
            # Only the namespaces of this instance: a second instance has its own session image.
            matchResources.namespaceSelector.matchLabels = namespaceLabels;
          };
        }
        daemonChangesPolicy
        {
          apiVersion = "admissionregistration.k8s.io/v1";
          kind = "ValidatingAdmissionPolicyBinding";
          metadata = clusterMeta "${instance}-daemon-changes" "policy";
          spec = {
            policyName = "${instance}-daemon-changes";
            validationActions = [ "Deny" ];
            matchResources.namespaceSelector.matchLabels = namespaceLabels;
          };
        }
      ]
      ++ lib.concatMap perUser users
      ++ lib.optionals portalCfg.enable portalDocs
      ++ lib.optionals provisionOn provisionDocs;

      file = pkgs.writeText "happiest-k3s.yaml" (lib.concatMapStringsSep "\n---\n" builtins.toJSON docs + "\n");
    in
    lib.throwIf (!lib.elem sessionEgress [
      "open"
      "restricted"
    ]) "mkK3sManifest: sessionEgress must be \"open\" or \"restricted\"" file
    // {
      images = [
        daemonImage
        sessionImage
      ];
      # The check provision-template (ADR-0019): the objects of a user, and the template with its placeholder.
      userObjects = perUser;
      provisionTemplate = builtins.toJSON template;
      provisionPlaceholder = ph;
            # For the scrape configuration of the monitoring addon on dc1 (static targets).
      metricsTargets = lib.optionals metricsOn (
        map (u: "happier-daemon.${nsOf u}.svc:${toString metricsPort}") users
      );
    };
in
{
  flake.lib = { inherit mkK3sManifest; };
  # A host with k3s (plan 09): gVisor, the manifest and the images.
  flake.nixosModules.default = import ./module.nix { inherit mkK3sManifest; };
  perSystem =
    { pkgs, ... }:
    {
      packages.k3s-manifest = mkK3sManifest { inherit pkgs; };
    };
}
