# The k3s manifest of happiest (plan 02, "Delivery"), as agentbot nix/k8s.nix:
#
#   lib.mkK3sManifest { pkgs; users ? [ "sven" ]; … } -> YAML file with the attribute `images`
#   packages.k3s-manifest = the defaults
#
# All documents are JSON (valid YAML). The manifest never contains a Secret: it lives in the world-readable store.
# Each user has a namespace `<namespacePrefix>-<user>` (ADR-0014): a daemon Deployment (containers `daemon`: Happier,
# and `proxy`: happiest-proxy), its service account and RBAC, the session service account, three PVCs,
# NetworkPolicies, a ResourceQuota. For all users: the StorageClass with Retain and the admission policy for the
# pods that a daemon makes. Session pods are not in here: happiest-launch makes them.
{ self, lib, ... }:
let
  mkK3sManifest =
    {
      pkgs,
      users ? [ "sven" ],
      # The namespace of a user is "<namespacePrefix>-<user>" (ADR-0014).
      namespacePrefix ? "happiest",
      # "gvisor" needs the RuntimeClass (addon gvisor on dc1).
      runtimeClass ? "gvisor",
      # The StorageClass of the manifest: local-path with the reclaim policy Retain. Then the deletion of a PVC (for
      # example by k3s, when the user goes away from `users`) does not delete the data; `happiest remove` does.
      storageClass ? "happiest-retain",
      storageProvisioner ? "rancher.io/local-path",
      # For each namespace. Requests only: each pod must give requests (the daemon and the session pods do).
      quota ? {
        pods = "20";
        "requests.cpu" = "4";
        "requests.memory" = "12Gi";
        persistentvolumeclaims = "10";
        "requests.storage" = "100Gi";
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
      workspacesSize ? "50Gi",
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
      # Extra environment for each session pod.
      sessionEnv ? { },
      # Images: the daemon (Happier, happiest) and the session (Claude Code, claude-agent-acp).
      system ? pkgs.stdenv.hostPlatform.system,
      daemonImage ? self.packages.${system}.image-daemon,
      sessionImage ? self.packages.${system}.image-session,
      # More arguments of happiest-proxy, for example [ "--model-allow-path" "/v1/…" ] (or a test upstream).
      proxyArgs ? [ ],
      # Proxy timing (the VM test makes the reaper fast).
      reapInterval ? "30s",
      reapGrace ? "60s",
      # Tests only: a command instead of the Happier daemon (the VM test has no network for Happier).
      daemonCommand ? null,
    }:
    let
      ref = img: "docker.io/library/${img.imageName}:${img.imageTag}";
      appLabels = component: {
        "app.kubernetes.io/name" = "happiest";
        "app.kubernetes.io/component" = component;
      };
      nsOf = user: "${namespacePrefix}-${user}";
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
        in
        [
          {
            apiVersion = "v1";
            kind = "Namespace";
            metadata = {
              name = namespace;
              labels =
                appLabels "namespace"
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
                          (env "HAPPIEST_SESSION_ENV" (builtins.toJSON sessionEnv))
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
                        ];
                      })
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
                        ++ proxyArgs;
                        env = common;
                        ports = [
                          {
                            name = "proxy";
                            containerPort = 7001;
                          }
                        ];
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
                    {
                      name = "claude-token";
                      secret = {
                        secretName = "claude-oauth-${user}";
                        optional = true;
                        # 0440: the files belong to root and to the group fsGroup (1000), the user of the proxy.
                        defaultMode = 288;
                      };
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
              ];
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
        metadata = clusterMeta "happiest-session-pods" "policy";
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
              expression = "variables.volumes.all(v, has(v.emptyDir) || (has(v.persistentVolumeClaim) && v.persistentVolumeClaim.claimName in ['happiest-workspaces-' + variables.user, 'happiest-claude-' + variables.user]))";
              message = "a session pod has only emptyDir volumes and the PVCs of its user";
            }
          ]
          ++ lib.optional (runtimeClass != "") {
            expression = "object.spec.?runtimeClassName.orValue('') == '${runtimeClass}'";
            message = "a session pod runs with the RuntimeClass ${runtimeClass}";
          };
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
          metadata = clusterMeta "happiest-session-pods" "policy";
          spec = {
            policyName = "happiest-session-pods";
            validationActions = [ "Deny" ];
            matchResources.namespaceSelector.matchLabels = appLabels "namespace";
          };
        }
      ]
      ++ lib.concatMap perUser users;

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
    };
in
{
  flake.lib = { inherit mkK3sManifest; };
  perSystem =
    { pkgs, ... }:
    {
      packages.k3s-manifest = mkK3sManifest { inherit pkgs; };
    };
}
