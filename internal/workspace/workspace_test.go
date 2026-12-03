package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/scm2342/happiest/internal/kube"
)

type fakeAPI struct {
	pvcs    map[string]bool
	created []map[string]any
	patches map[string]string
	noNix   bool
}

func (f *fakeAPI) GetPVC(_ context.Context, _, name string) (*kube.PVC, error) {
	if f.pvcs[name] {
		return &kube.PVC{}, nil
	}
	return nil, &kube.StatusError{Code: 404}
}

func (f *fakeAPI) CreatePVC(_ context.Context, _ string, pvc any) error {
	f.created = append(f.created, pvc.(map[string]any))
	return nil
}

func (f *fakeAPI) ListPVCs(context.Context, string, string) ([]kube.PVC, error) { return nil, nil }

func (f *fakeAPI) PatchDeployment(_ context.Context, _, name string, patch any) error {
	if f.noNix && strings.HasPrefix(name, "happiest-nix-") {
		return &kube.StatusError{Code: 404}
	}
	b, _ := json.Marshal(patch)
	if f.patches == nil {
		f.patches = map[string]string{}
	}
	f.patches[name] = string(b)
	return nil
}

func TestName(t *testing.T) {
	for dir, want := range map[string]string{
		"/workspaces/a":       "a",
		"/workspaces/a/b/c":   "a",
		"/workspaces/a/":      "a",
		"/workspaces":         "",
		"/workspacesx/a":      "",
		"/tmp":                "",
		"":                    "",
		"/workspaces/../etc":  "",
		"/workspaces/./a/../": "",
	} {
		if got := Name("/workspaces", dir); got != want {
			t.Errorf("Name(%q) = %q, want %q", dir, got, want)
		}
	}
}

func TestValidName(t *testing.T) {
	for _, n := range []string{"a", "my-project", "x1", strings.Repeat("a", 32)} {
		if ValidName(n) != nil {
			t.Errorf("%q refused", n)
		}
	}
	for _, n := range []string{"", "-a", "a-", "A", "a_b", "a.b", strings.Repeat("a", 33), "a/b"} {
		if ValidName(n) == nil {
			t.Errorf("%q accepted", n)
		}
	}
}

// A workspace PVC wins; else the directory of the old PVC (subPath); outside /workspaces: no workspace.
func TestResolve(t *testing.T) {
	api := &fakeAPI{pvcs: map[string]bool{"happiest-ws-u-new": true}}
	ctx := context.Background()
	m, ok, err := Resolve(ctx, api, "ns", "u", "/workspaces", "happiest-workspaces-u", "/workspaces/new/src")
	if err != nil || !ok || m != (Mount{Name: "new", Claim: "happiest-ws-u-new"}) {
		t.Fatalf("workspace PVC: %+v %v %v", m, ok, err)
	}
	m, ok, err = Resolve(ctx, api, "ns", "u", "/workspaces", "happiest-workspaces-u", "/workspaces/Old_Project")
	if err != nil || !ok || m != (Mount{Name: "Old_Project", Claim: "happiest-workspaces-u", SubPath: "Old_Project"}) {
		t.Fatalf("old PVC: %+v %v %v", m, ok, err)
	}
	if _, ok, _ := Resolve(ctx, api, "ns", "u", "/workspaces", "", "/workspaces/other"); ok {
		t.Fatal("no old PVC: a directory without its PVC got a workspace")
	}
	for _, dir := range []string{"/workspaces", "/tmp", ""} {
		if _, ok, _ := Resolve(ctx, api, "ns", "u", "/workspaces", "happiest-workspaces-u", dir); ok {
			t.Fatalf("%q got a workspace", dir)
		}
	}
}

func TestNew(t *testing.T) {
	api := &fakeAPI{pvcs: map[string]bool{}}
	m := &Manager{API: api, Namespace: "ns", User: "u", StorageClass: "happiest-retain", Root: "/workspaces",
		DaemonDeployment: "happier-daemon-u", NixDeployment: "happiest-nix-u", SyncContainer: true,
		Exists: func(p string) bool { return p == "/workspaces/old" }}
	if err := m.New(context.Background(), "proj", "20Gi"); err != nil {
		t.Fatal(err)
	}
	if len(api.created) != 1 {
		t.Fatalf("created %d PVCs", len(api.created))
	}
	b, _ := json.Marshal(api.created[0])
	for _, want := range []string{`"name":"happiest-ws-u-proj"`, `"storageClassName":"happiest-retain"`,
		`"storage":"20Gi"`, `"happiest.dev/workspace":"proj"`, `"app.kubernetes.io/component":"workspace"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("PVC without %s: %s", want, b)
		}
	}
	d := api.patches["happier-daemon-u"]
	if !strings.Contains(d, `"name":"daemon"`) || !strings.Contains(d, `"mountPath":"/workspaces/proj"`) ||
		!strings.Contains(d, `"claimName":"happiest-ws-u-proj"`) || strings.Contains(d, "readOnly") ||
		!strings.Contains(d, `"name":"sync"`) {
		t.Errorf("daemon patch: %s", d)
	}
	if n := api.patches["happiest-nix-u"]; !strings.Contains(n, `"name":"nix"`) || !strings.Contains(n, `"readOnly":true`) {
		t.Errorf("builder patch: %s", n)
	}

	// A directory of the old PVC with the same name: refused, nothing made.
	api2 := &fakeAPI{pvcs: map[string]bool{}}
	m.API = api2
	if err := m.New(context.Background(), "old", "1Gi"); !errors.Is(err, ErrExists) || len(api2.created) != 0 {
		t.Fatalf("old directory: %v, created %d", err, len(api2.created))
	}
	if err := m.New(context.Background(), "Bad", "1Gi"); err == nil {
		t.Fatal("bad name accepted")
	}
	// The PVC exists (an earlier run stopped): only the patches; no builder: no error.
	api3 := &fakeAPI{pvcs: map[string]bool{"happiest-ws-u-again": true}, noNix: true}
	m.API = api3
	if err := m.New(context.Background(), "again", "1Gi"); err != nil || len(api3.created) != 0 ||
		api3.patches["happier-daemon-u"] == "" {
		t.Fatalf("again: %v, created %d, patches %v", err, len(api3.created), api3.patches)
	}
}
