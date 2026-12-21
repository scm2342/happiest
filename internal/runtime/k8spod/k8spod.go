// Package k8spod is the runtime "k8s-pod" (plan 02, "Session pod"): one pod for each session, normally with
// runtimeClassName gvisor, with acp-bridge on the ACP port.
package k8spod

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/scm2342/happiest/internal/claudeconfig"
	"github.com/scm2342/happiest/internal/kube"
	"github.com/scm2342/happiest/internal/runtime"
	"github.com/scm2342/happiest/internal/session"
	"github.com/scm2342/happiest/internal/workspace"
)

// Config of the runtime. The launcher reads it from its environment (cmd/happiest-launch).
type Config struct {
	Namespace      string
	Image          string
	PullPolicy     string // "Never" on dc1: images are preloaded
	RuntimeClass   string // "gvisor"; empty: the default runtime of the cluster
	ServiceAccount string
	DaemonUID      string // UID of the daemon pod, for the reaper

	// Workspace is the one workspace that the session pod mounts, at WorkspacesPath/<name> (ADR-0015). nil: none.
	Workspace      *workspace.Mount
	WorkspacesPath string // the same path as in the daemon pod (R2)
	ConfigClaim    string // Claude configuration, one subPath for each session
	ConfigPath     string
	// ConfigRootLocal is where the launcher sees the ConfigClaim volume (in the daemon pod). The launcher makes
	// the directory of the session there before the pod starts: else the kubelet makes the subPath as root, and
	// the session (not root) cannot write to it.
	ConfigRootLocal string
	// NixClaim is the /nix store of the user (plan 02, "Environments"): the Nix builder of the user writes it; the
	// session pod mounts it read-only at /nix. Empty: no store (the session image only).
	NixClaim string

	RunAsUser    int64
	ACPPort      int
	ReadyPort    int
	ReadyTimeout time.Duration
	Resources    map[string]any // the "resources" of the container
	Env          map[string]string
}

// NixSubPath is the directory of the /nix store on its PVC (the builder mounts the PVC at another path to fill it).
const NixSubPath = "nix"

// Defaults fills empty fields.
func (c *Config) Defaults() {
	if c.PullPolicy == "" {
		c.PullPolicy = "Never"
	}
	if c.ServiceAccount == "" {
		c.ServiceAccount = "happier-session"
	}
	if c.WorkspacesPath == "" {
		c.WorkspacesPath = "/workspaces"
	}
	if c.ConfigPath == "" {
		c.ConfigPath = "/claude"
	}
	if c.RunAsUser == 0 {
		c.RunAsUser = 1000
	}
	if c.ACPPort == 0 {
		c.ACPPort = 7000
	}
	if c.ReadyPort == 0 {
		c.ReadyPort = 7002
	}
	if c.ReadyTimeout == 0 {
		c.ReadyTimeout = 120 * time.Second
	}
}

// API is the part of the kube client that the runtime uses (a fake in tests).
type API interface {
	CreatePod(ctx context.Context, ns string, pod any) (*kube.Pod, error)
	GetPod(ctx context.Context, ns, name string) (*kube.Pod, error)
	DeletePod(ctx context.Context, ns, name string, graceSeconds int) error
}

// Runtime implements runtime.Runtime.
type Runtime struct {
	Config Config
	API    API
	// Dial connects to the ACP port of the pod (net.Dialer.DialContext; tests replace it).
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// Poll is the interval of the status reads (default 250 ms).
	Poll time.Duration
}

var _ runtime.Runtime = (*Runtime)(nil)

// Start makes the pod, waits until it is ready, and connects to acp-bridge.
func (r *Runtime) Start(ctx context.Context, req runtime.Request) (runtime.Sandbox, error) {
	cfg := r.Config
	cfg.Defaults()
	name := req.Session.PodName()
	pod := PodSpec(cfg, req)
	if sub := req.Session.ConfigSubPath(); sub != "" && cfg.ConfigRootLocal != "" {
		if err := os.MkdirAll(filepath.Join(cfg.ConfigRootLocal, sub), 0o700); err != nil {
			return nil, fmt.Errorf("k8spod: configuration directory: %w", err)
		}
	}

	if err := r.create(ctx, cfg.Namespace, name, pod); err != nil {
		return nil, err
	}
	sb := &sandbox{api: r.API, ns: cfg.Namespace, name: name, workDir: WorkDir(cfg, req)}
	fail := func(err error) (runtime.Sandbox, error) {
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = sb.Stop(stopCtx)
		return nil, err
	}

	ip, err := r.waitReady(ctx, cfg, name)
	if err != nil {
		return fail(err)
	}
	dial := r.Dial
	if dial == nil {
		dial = (&net.Dialer{Timeout: 10 * time.Second}).DialContext
	}
	addr := net.JoinHostPort(ip, strconv.Itoa(cfg.ACPPort))
	var conn net.Conn
	for attempt := 0; attempt < 5; attempt++ {
		if conn, err = dial(ctx, "tcp", addr); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			return fail(ctx.Err())
		case <-time.After(time.Duration(attempt+1) * 200 * time.Millisecond):
		}
	}
	if err != nil {
		return fail(fmt.Errorf("k8spod: connect to %s: %w", addr, err))
	}
	tcp, ok := conn.(interface{ CloseWrite() error })
	if !ok {
		conn.Close()
		return fail(errors.New("k8spod: the connection cannot half-close"))
	}
	sb.stream = &stream{Conn: conn, closeWrite: tcp.CloseWrite}
	return sb, nil
}

// create creates the pod. An old pod with the same name (a session that comes back) is deleted first.
func (r *Runtime) create(ctx context.Context, ns, name string, pod map[string]any) error {
	deadline := time.Now().Add(60 * time.Second)
	for {
		_, err := r.API.CreatePod(ctx, ns, pod)
		var st *kube.StatusError
		if err == nil {
			return nil
		}
		if !errors.As(err, &st) || st.Code != http.StatusConflict || time.Now().After(deadline) {
			return fmt.Errorf("k8spod: create pod %s: %w", name, err)
		}
		if err := r.API.DeletePod(ctx, ns, name, 0); err != nil {
			return fmt.Errorf("k8spod: delete old pod %s: %w", name, err)
		}
		if err := r.sleep(ctx); err != nil {
			return err
		}
	}
}

func (r *Runtime) waitReady(ctx context.Context, cfg Config, name string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, cfg.ReadyTimeout)
	defer cancel()
	for {
		p, err := r.API.GetPod(ctx, cfg.Namespace, name)
		switch {
		case err == nil && p.Ready():
			return p.Status.PodIP, nil
		case err == nil && p.Problem() != "":
			return "", errors.New("k8spod: " + p.Problem())
		case err != nil && !kube.IsNotFound(err) && ctx.Err() == nil:
			return "", fmt.Errorf("k8spod: read pod %s: %w", name, err)
		}
		if err := r.sleep(ctx); err != nil {
			return "", fmt.Errorf("k8spod: pod %s not ready after %s", name, cfg.ReadyTimeout)
		}
	}
}

func (r *Runtime) sleep(ctx context.Context) error {
	d := r.Poll
	if d == 0 {
		d = 250 * time.Millisecond
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

type sandbox struct {
	api     API
	ns      string
	name    string
	stream  *stream
	workDir string
}

func (s *sandbox) Stream() runtime.Stream { return s.stream }

// WorkDir is the working directory of the session pod: the session directory, or /tmp outside a workspace.
func (s *sandbox) WorkDir() string { return s.workDir }

// HomeDir is the home directory of a session pod. It is not /tmp itself: the kubelet makes the volume at /tmp with
// the owner root, and Nix (seen with 2.35) refuses a home directory of another owner and takes the one of the
// passwd file, which is not there in the read-only root. The first process of the pod makes the directory
// (happiest-session-entry, nix/images.nix), thus the user of the pod owns it.
const HomeDir = "/tmp/home"

// WorkDir gives the working directory of a session pod. It must be in the workspace of the pod; else /tmp.
func WorkDir(cfg Config, req runtime.Request) string {
	if cfg.Workspace != nil {
		wsDir := path.Join(cfg.WorkspacesPath, cfg.Workspace.Name)
		if c := path.Clean(req.Cwd); req.Cwd != "" && (c == wsDir || strings.HasPrefix(c, wsDir+"/")) {
			return c
		}
	}
	return "/tmp"
}

func (s *sandbox) Stop(ctx context.Context) error {
	if s.stream != nil {
		s.stream.Close()
	}
	return s.api.DeletePod(ctx, s.ns, s.name, 0)
}

type stream struct {
	net.Conn
	closeWrite func() error
}

func (s *stream) CloseWrite() error { return s.closeWrite() }

// PodSpec is the session pod of plan 02 ("Session pod"). Exported for tests and for the manifest check.
func PodSpec(cfg Config, req runtime.Request) map[string]any {
	cfg.Defaults()
	s := req.Session
	labels := map[string]any{
		session.LabelApp:       session.AppName,
		session.LabelComponent: session.ComponentPod,
		session.LabelSession:   s.Key(),
		session.LabelUser:      s.User,
	}
	if cfg.DaemonUID != "" {
		labels[session.LabelDaemonUID] = cfg.DaemonUID
	}

	env := map[string]string{
		"HOME":              HomeDir,
		"CLAUDE_CONFIG_DIR": cfg.ConfigPath,
	}
	if !s.Probe {
		env["HAPPIER_SESSION_ID"] = s.ID
	}
	for k, v := range cfg.Env {
		env[k] = v
	}
	for k, v := range req.Env {
		env[k] = v
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	envList := make([]any, 0, len(keys))
	for _, k := range keys {
		envList = append(envList, map[string]any{"name": k, "value": env[k]})
	}

	workDir := WorkDir(cfg, req)
	var wsDir string
	if cfg.Workspace != nil {
		wsDir = path.Join(cfg.WorkspacesPath, cfg.Workspace.Name)
	}

	mounts := []any{
		map[string]any{"name": "tmp", "mountPath": "/tmp"},
		map[string]any{"name": "claude", "mountPath": cfg.ConfigPath},
	}
	volumes := []any{map[string]any{"name": "tmp", "emptyDir": map[string]any{}}}
	if sub := s.ConfigSubPath(); sub != "" && cfg.ConfigClaim != "" {
		mounts[1].(map[string]any)["subPath"] = sub
		volumes = append(volumes, map[string]any{"name": "claude",
			"persistentVolumeClaim": map[string]any{"claimName": cfg.ConfigClaim}})
	} else {
		volumes = append(volumes, map[string]any{"name": "claude", "emptyDir": map[string]any{}})
	}
	// The Claude configuration of the user (ConfigMap, optional; acp-bridge copies it into CLAUDE_CONFIG_DIR).
	mounts = append(mounts, map[string]any{"name": "claude-config", "mountPath": claudeconfig.MountPath, "readOnly": true})
	volumes = append(volumes, map[string]any{"name": "claude-config",
		"configMap": map[string]any{"name": claudeconfig.ConfigMapName, "optional": true}})
	if cfg.NixClaim != "" {
		// The store of the user also has the closure of the session image (the builder puts it there), thus it can
		// hide the /nix of the image.
		mounts = append(mounts, map[string]any{"name": "nix", "mountPath": "/nix", "subPath": NixSubPath, "readOnly": true})
		volumes = append(volumes, map[string]any{"name": "nix",
			"persistentVolumeClaim": map[string]any{"claimName": cfg.NixClaim, "readOnly": true}})
	}
	if ws := cfg.Workspace; ws != nil {
		m := map[string]any{"name": "workspace", "mountPath": wsDir}
		if ws.SubPath != "" {
			m["subPath"] = ws.SubPath
		}
		mounts = append(mounts, m)
		volumes = append(volumes, map[string]any{"name": "workspace",
			"persistentVolumeClaim": map[string]any{"claimName": ws.Claim}})
	}

	container := map[string]any{
		"name":            "agent",
		"image":           cfg.Image,
		"imagePullPolicy": cfg.PullPolicy,
		"workingDir":      workDir,
		"env":             envList,
		"ports":           []any{map[string]any{"name": "acp", "containerPort": cfg.ACPPort}},
		"readinessProbe": map[string]any{
			"httpGet":       map[string]any{"path": "/ready", "port": cfg.ReadyPort},
			"periodSeconds": 1, "failureThreshold": 3,
		},
		"volumeMounts": mounts,
		"securityContext": map[string]any{
			"allowPrivilegeEscalation": false,
			"readOnlyRootFilesystem":   true,
			"runAsNonRoot":             true,
			"capabilities":             map[string]any{"drop": []any{"ALL"}},
		},
	}
	if cfg.Resources != nil {
		container["resources"] = cfg.Resources
	}

	spec := map[string]any{
		"restartPolicy":                 "Never",
		"serviceAccountName":            cfg.ServiceAccount,
		"automountServiceAccountToken":  false,
		"enableServiceLinks":            false,
		"terminationGracePeriodSeconds": 2,
		"securityContext": map[string]any{
			"runAsNonRoot":   true,
			"runAsUser":      cfg.RunAsUser,
			"runAsGroup":     cfg.RunAsUser,
			"seccompProfile": map[string]any{"type": "RuntimeDefault"},
		},
		"containers": []any{container},
		"volumes":    volumes,
	}
	if cfg.RuntimeClass != "" {
		spec["runtimeClassName"] = cfg.RuntimeClass
	}
	return map[string]any{
		"apiVersion": "v1",
		"kind":       "Pod",
		"metadata": map[string]any{
			"name":        s.PodName(),
			"namespace":   cfg.Namespace,
			"labels":      labels,
			"annotations": map[string]any{session.AnnotationSessionID: s.ID},
		},
		"spec": spec,
	}
}
