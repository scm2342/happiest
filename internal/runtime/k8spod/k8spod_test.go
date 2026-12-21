package k8spod

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/scm2342/happiest/internal/kube"
	"github.com/scm2342/happiest/internal/runtime"
	"github.com/scm2342/happiest/internal/session"
	"github.com/scm2342/happiest/internal/workspace"
)

// fakeAPI keeps pods in memory. A created pod becomes ready after readyAfter reads, unless problem is set.
type fakeAPI struct {
	mu         sync.Mutex
	pods       map[string]*kube.Pod
	specs      map[string]map[string]any
	reads      map[string]int
	readyAfter int
	problem    string
	deleted    []string
}

func newFake() *fakeAPI {
	return &fakeAPI{pods: map[string]*kube.Pod{}, specs: map[string]map[string]any{}, reads: map[string]int{}, readyAfter: 2}
}

func (f *fakeAPI) CreatePod(_ context.Context, _ string, pod any) (*kube.Pod, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	spec := pod.(map[string]any)
	name := spec["metadata"].(map[string]any)["name"].(string)
	if _, ok := f.pods[name]; ok {
		return nil, &kube.StatusError{Code: http.StatusConflict, Message: "already exists"}
	}
	p := &kube.Pod{}
	p.Metadata.Name = name
	f.pods[name] = p
	f.specs[name] = spec
	return p, nil
}

func (f *fakeAPI) GetPod(_ context.Context, _, name string) (*kube.Pod, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.pods[name]
	if !ok {
		return nil, &kube.StatusError{Code: http.StatusNotFound}
	}
	f.reads[name]++
	if f.problem != "" {
		p.Status.Phase = "Failed"
		p.Status.Reason = f.problem
	} else if f.reads[name] >= f.readyAfter {
		p.Status.Phase = "Running"
		p.Status.PodIP = "127.0.0.1"
		p.Status.Conditions = append(p.Status.Conditions[:0], struct {
			Type   string `json:"type"`
			Status string `json:"status"`
		}{"Ready", "True"})
	}
	return p, nil
}

func (f *fakeAPI) DeletePod(_ context.Context, _, name string, _ int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.pods, name)
	f.deleted = append(f.deleted, name)
	return nil
}

func listener(t *testing.T) (net.Listener, int) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l, l.Addr().(*net.TCPAddr).Port
}

func cfg(port int) Config {
	return Config{Namespace: "happiest", Image: "session:1", RuntimeClass: "gvisor", DaemonUID: "uid-1",
		Workspace: &workspace.Mount{Name: "p1", Claim: "happiest-ws-sven-p1"}, ConfigClaim: "claude", ACPPort: port, ReadyTimeout: 5 * time.Second}
}

func TestStartConnectsAndStopDeletes(t *testing.T) {
	l, port := listener(t)
	go func() { // an echo bridge
		c, err := l.Accept()
		if err != nil {
			return
		}
		_, _ = io.Copy(c, c)
		c.Close()
	}()
	api := newFake()
	r := &Runtime{Config: cfg(port), API: api, Poll: time.Millisecond}
	req := runtime.Request{Session: session.Session{ID: "S1", User: "sven"}, Cwd: "/workspaces/p1/sub",
		Env: map[string]string{"HAPPIEST_SESSION_TOKEN": "tok"}}
	sb, err := r.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	s := sb.Stream()
	if _, err := s.Write([]byte("ping\n")); err != nil {
		t.Fatal(err)
	}
	if err := s.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(s)
	if string(got) != "ping\n" {
		t.Fatalf("echo = %q", got)
	}
	name := req.Session.PodName()
	if err := sb.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := api.pods[name]; ok || len(api.deleted) != 1 {
		t.Fatalf("pod not deleted: %v", api.deleted)
	}
}

func TestConfigDirectoryIsMade(t *testing.T) {
	l, port := listener(t)
	go func() {
		if c, err := l.Accept(); err == nil {
			c.Close()
		}
	}()
	root := t.TempDir()
	c := cfg(port)
	c.ConfigRootLocal = root
	r := &Runtime{Config: c, API: newFake(), Poll: time.Millisecond}
	s := session.Session{ID: "S9", User: "u"}
	sb, err := r.Start(context.Background(), runtime.Request{Session: s})
	if err != nil {
		t.Fatal(err)
	}
	_ = sb.Stop(context.Background())
	if fi, err := os.Stat(filepath.Join(root, s.ConfigSubPath())); err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Fatalf("configuration directory: %v %v", fi, err)
	}
}

func TestOldPodIsReplaced(t *testing.T) {
	l, port := listener(t)
	go func() {
		if c, err := l.Accept(); err == nil {
			c.Close()
		}
	}()
	api := newFake()
	req := runtime.Request{Session: session.Session{ID: "S1", User: "sven"}}
	api.pods[req.Session.PodName()] = &kube.Pod{} // left from an earlier start
	r := &Runtime{Config: cfg(port), API: api, Poll: time.Millisecond}
	sb, err := r.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	_ = sb.Stop(context.Background())
	if len(api.deleted) < 1 || api.deleted[0] != req.Session.PodName() {
		t.Fatalf("old pod not deleted first: %v", api.deleted)
	}
}

func TestProblemDeletesPod(t *testing.T) {
	_, port := listener(t)
	api := newFake()
	api.problem = "ErrImageNeverPull"
	r := &Runtime{Config: cfg(port), API: api, Poll: time.Millisecond}
	_, err := r.Start(context.Background(), runtime.Request{Session: session.Session{ID: "S2", User: "u"}})
	if err == nil || !strings.Contains(err.Error(), "ErrImageNeverPull") {
		t.Fatalf("err = %v", err)
	}
	if len(api.pods) != 0 {
		t.Fatal("pod left after a failed start")
	}
}

func TestReadyTimeout(t *testing.T) {
	_, port := listener(t)
	api := newFake()
	api.readyAfter = 1 << 30
	c := cfg(port)
	c.ReadyTimeout = 50 * time.Millisecond
	r := &Runtime{Config: c, API: api, Poll: time.Millisecond}
	_, err := r.Start(context.Background(), runtime.Request{Session: session.Session{ID: "S3", User: "u"}})
	if err == nil || !strings.Contains(err.Error(), "not ready") {
		t.Fatalf("err = %v", err)
	}
	if len(api.pods) != 0 {
		t.Fatal("pod left after a timeout")
	}
}

func TestPodSpec(t *testing.T) {
	req := runtime.Request{Session: session.Session{ID: "Sess_1", User: "sven"}, Cwd: "/workspaces/p1",
		Env: map[string]string{"HAPPIEST_SESSION_TOKEN": "tok"}}
	b, _ := json.Marshal(PodSpec(cfg(7000), req))
	var p struct {
		Metadata struct {
			Labels      map[string]string `json:"labels"`
			Annotations map[string]string `json:"annotations"`
		} `json:"metadata"`
		Spec struct {
			RuntimeClassName   string `json:"runtimeClassName"`
			AutomountSAToken   bool   `json:"automountServiceAccountToken"`
			RestartPolicy      string `json:"restartPolicy"`
			PodSecurityContext struct {
				RunAsNonRoot bool `json:"runAsNonRoot"`
			} `json:"securityContext"`
			Containers []struct {
				WorkingDir      string `json:"workingDir"`
				ImagePullPolicy string `json:"imagePullPolicy"`
				Env             []struct{ Name, Value string }
				VolumeMounts    []struct {
					Name, MountPath, SubPath string
				} `json:"volumeMounts"`
				SecurityContext struct {
					AllowPrivilegeEscalation bool `json:"allowPrivilegeEscalation"`
					ReadOnlyRootFilesystem   bool `json:"readOnlyRootFilesystem"`
					Capabilities             struct{ Drop []string }
				} `json:"securityContext"`
			} `json:"containers"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	c := p.Spec.Containers[0]
	switch {
	case p.Spec.RuntimeClassName != "gvisor":
		t.Error("runtimeClassName")
	case p.Spec.AutomountSAToken:
		t.Error("service account token mounted")
	case p.Spec.RestartPolicy != "Never":
		t.Error("restartPolicy")
	case !p.Spec.PodSecurityContext.RunAsNonRoot || c.SecurityContext.AllowPrivilegeEscalation ||
		!c.SecurityContext.ReadOnlyRootFilesystem || len(c.SecurityContext.Capabilities.Drop) != 1:
		t.Error("security context")
	case c.WorkingDir != "/workspaces/p1":
		t.Errorf("workingDir %q", c.WorkingDir)
	case c.ImagePullPolicy != "Never":
		t.Error("imagePullPolicy")
	case p.Metadata.Annotations[session.AnnotationSessionID] != "Sess_1":
		t.Error("annotation")
	case p.Metadata.Labels[session.LabelDaemonUID] != "uid-1" || p.Metadata.Labels[session.LabelUser] != "sven":
		t.Error("labels")
	}
	env := map[string]string{}
	for _, e := range c.Env {
		env[e.Name] = e.Value
	}
	if env["HAPPIER_SESSION_ID"] != "Sess_1" || env["CLAUDE_CONFIG_DIR"] != "/claude" || env["HAPPIEST_SESSION_TOKEN"] != "tok" {
		t.Errorf("env %v", env)
	}
	sub := ""
	for _, m := range c.VolumeMounts {
		if m.Name == "claude" {
			sub = m.SubPath
		}
	}
	if sub != req.Session.Key() {
		t.Errorf("claude subPath %q", sub)
	}
}

func TestProbeSpec(t *testing.T) {
	req := runtime.Request{Session: session.Session{Probe: true, ID: "123", User: "u"}, Cwd: "/home/happier"}
	spec := PodSpec(cfg(7000), req)
	b, _ := json.Marshal(spec)
	s := string(b)
	if strings.Contains(s, "HAPPIER_SESSION_ID") || strings.Contains(s, `"subPath"`) || !strings.Contains(s, `"workingDir":"/tmp"`) {
		t.Fatalf("probe spec: %s", s)
	}
}

func TestNixStoreIsReadOnly(t *testing.T) {
	c := cfg(7000)
	req := runtime.Request{Session: session.Session{ID: "S5", User: "u"}, Cwd: "/workspaces/p1"}
	if strings.Contains(mustJSON(t, PodSpec(c, req)), `"/nix"`) {
		t.Fatal("a /nix mount without NixClaim")
	}
	c.NixClaim = "happiest-nix-u"
	s := mustJSON(t, PodSpec(c, req))
	for _, want := range []string{
		`{"mountPath":"/nix","name":"nix","readOnly":true,"subPath":"nix"}`,
		`{"name":"nix","persistentVolumeClaim":{"claimName":"happiest-nix-u","readOnly":true}}`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %s in %s", want, s)
		}
	}
}

// A session pod mounts only its workspace, at /workspaces/<name>; a directory of the old PVC with subPath. A working
// directory outside the workspace becomes /tmp.
func TestOnlyItsWorkspace(t *testing.T) {
	c := cfg(7000)
	req := runtime.Request{Session: session.Session{ID: "S6", User: "u"}, Cwd: "/workspaces/p1/src"}
	s := mustJSON(t, PodSpec(c, req))
	for _, want := range []string{
		`{"mountPath":"/workspaces/p1","name":"workspace"}`,
		`{"name":"workspace","persistentVolumeClaim":{"claimName":"happiest-ws-sven-p1"}}`,
		`"workingDir":"/workspaces/p1/src"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %s in %s", want, s)
		}
	}
	if strings.Contains(s, `"mountPath":"/workspaces"`) {
		t.Error("the pod mounts all of /workspaces")
	}
	c.Workspace = &workspace.Mount{Name: "old", Claim: "happiest-workspaces-u", SubPath: "old"}
	req.Cwd = "/workspaces/old"
	s = mustJSON(t, PodSpec(c, req))
	if !strings.Contains(s, `{"mountPath":"/workspaces/old","name":"workspace","subPath":"old"}`) {
		t.Errorf("old PVC: %s", s)
	}
	req.Cwd = "/workspaces/p1"
	if s = mustJSON(t, PodSpec(c, req)); !strings.Contains(s, `"workingDir":"/tmp"`) {
		t.Errorf("a directory outside the workspace: %s", s)
	}
	c.Workspace = nil
	if s = mustJSON(t, PodSpec(c, req)); strings.Contains(s, "workspace") || !strings.Contains(s, `"workingDir":"/tmp"`) {
		t.Errorf("no workspace: %s", s)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The home directory of a session is a directory that the user of the pod can own, not the mount point /tmp (Nix
// refuses a home directory of another owner).
func TestPodSpecHome(t *testing.T) {
	s := mustJSON(t, PodSpec(Config{}, runtime.Request{}))
	if !strings.Contains(s, `{"name":"HOME","value":"/tmp/home"}`) {
		t.Fatalf("HOME is not /tmp/home: %s", s)
	}
}
