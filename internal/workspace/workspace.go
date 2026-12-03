// Package workspace makes and finds the workspaces of a user (plan 02, "Workspaces"; ADR-0015). A workspace is
// one PVC, happiest-ws-<user>-<name>. The daemon pod mounts each workspace at /workspaces/<name> (Happier reads the
// files there); a session pod mounts only the workspace of its directory, at the same path.
//
// A new workspace (question 29): the command happiest-workspace in the terminal of the daemon pod makes the PVC and
// adds it to the Deployments of the daemon and of the Nix builder. Kubernetes then replaces the daemon pod; the
// sessions continue with resume.
//
// The directories of the PVC happiest-workspaces-<user> (before ADR-0015) stay: a session pod mounts only the
// directory /workspaces/<name> of that PVC (subPath).
package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"regexp"
	"strings"

	"github.com/scm2342/happiest/internal/kube"
)

// Labels of a workspace PVC.
const (
	LabelWorkspace = "happiest.dev/workspace"
	LabelUser      = "happiest.dev/user"
	LabelComponent = "app.kubernetes.io/component"
	Component      = "workspace"
)

// ClaimName is the PVC of the workspace name of user.
func ClaimName(user, name string) string { return "happiest-ws-" + user + "-" + name }

// VolumeName is the name of the volume of the workspace in a pod.
func VolumeName(name string) string { return "ws-" + name }

var nameRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)

// ValidName checks a workspace name: lower case letters, digits and "-", at most 32 characters.
func ValidName(name string) error {
	if !nameRE.MatchString(name) {
		return fmt.Errorf("workspace name %q: use 1 to 32 lower case letters, digits and \"-\" (not at the start or end)", name)
	}
	return nil
}

// Name gives the workspace of a directory: the first path element below root. Empty when dir is not below root.
func Name(root, dir string) string {
	if dir == "" {
		return ""
	}
	rel, ok := strings.CutPrefix(path.Clean(dir), path.Clean(root)+"/")
	if !ok {
		return ""
	}
	name, _, _ := strings.Cut(rel, "/")
	return name
}

// Mount is the workspace volume of a session pod.
type Mount struct {
	Name    string // the workspace; the pod mounts it at <root>/<name>
	Claim   string
	SubPath string // set for a directory of the old PVC happiest-workspaces-<user>
}

// API is the part of the kube client that this package uses.
type API interface {
	GetPVC(ctx context.Context, ns, name string) (*kube.PVC, error)
	CreatePVC(ctx context.Context, ns string, pvc any) error
	ListPVCs(ctx context.Context, ns, selector string) ([]kube.PVC, error)
	PatchDeployment(ctx context.Context, ns, name string, patch any) error
}

// Resolve gives the workspace volume for a session in dir. A workspace PVC wins; else a directory of the old PVC
// (legacyClaim, can be empty). ok is false when dir is not in a workspace: the session gets no workspace.
func Resolve(ctx context.Context, api API, ns, user, root, legacyClaim, dir string) (m Mount, ok bool, err error) {
	name := Name(root, dir)
	if name == "" || name == "." || name == ".." {
		return Mount{}, false, nil
	}
	if ValidName(name) == nil {
		_, err := api.GetPVC(ctx, ns, ClaimName(user, name))
		switch {
		case err == nil:
			return Mount{Name: name, Claim: ClaimName(user, name)}, true, nil
		case !kube.IsNotFound(err):
			return Mount{}, false, err
		}
	}
	if legacyClaim == "" {
		return Mount{}, false, nil
	}
	return Mount{Name: name, Claim: legacyClaim, SubPath: name}, true, nil
}

// Manager makes and lists the workspaces of one user.
type Manager struct {
	API              API
	Namespace        string
	User             string
	StorageClass     string
	Root             string // /workspaces
	DaemonDeployment string // happier-daemon-<user>, container "daemon"
	NixDeployment    string // happiest-nix-<user>, container "nix"; empty: none
	// SyncContainer is true when the daemon pod has the container "sync" (Syncthing); it mounts the workspace too.
	SyncContainer bool
	// Exists tells whether a path exists (os.Stat; tests replace it).
	Exists func(p string) bool
}

// Workspace is one workspace in List.
type Workspace struct {
	Name, Size, Phase string
}

func (m *Manager) selector() string {
	return LabelComponent + "=" + Component + "," + LabelUser + "=" + m.User
}

// List gives the workspaces of the user.
func (m *Manager) List(ctx context.Context) ([]Workspace, error) {
	pvcs, err := m.API.ListPVCs(ctx, m.Namespace, m.selector())
	if err != nil {
		return nil, err
	}
	var out []Workspace
	for _, p := range pvcs {
		out = append(out, Workspace{Name: p.Metadata.Labels[LabelWorkspace],
			Size: p.Spec.Resources.Requests["storage"], Phase: p.Status.Phase})
	}
	return out, nil
}

// ErrExists is the error of New for a name that is in use.
var ErrExists = errors.New("the workspace exists")

// New makes the workspace name with size (for example "20Gi"): the PVC, then the volume in the Deployments of the
// daemon and of the Nix builder. The change of the daemon Deployment replaces the daemon pod.
func (m *Manager) New(ctx context.Context, name, size string) error {
	if err := ValidName(name); err != nil {
		return err
	}
	exists := m.Exists
	if exists == nil {
		exists = func(p string) bool { _, err := os.Stat(p); return err == nil }
	}
	dir := path.Join(m.Root, name)
	claim := ClaimName(m.User, name)
	_, err := m.API.GetPVC(ctx, m.Namespace, claim)
	switch {
	case err == nil:
		// The PVC exists: perhaps an earlier New stopped before the patches. Do the patches again.
	case !kube.IsNotFound(err):
		return err
	case exists(dir):
		return fmt.Errorf("%w: the directory %s exists (in the volume from before the workspaces); use it, or choose "+
			"another name", ErrExists, dir)
	default:
		pvc := map[string]any{
			"apiVersion": "v1",
			"kind":       "PersistentVolumeClaim",
			"metadata": map[string]any{
				"name": claim,
				"labels": map[string]any{
					"app.kubernetes.io/name": "happiest",
					LabelComponent:           Component,
					LabelUser:                m.User,
					LabelWorkspace:           name,
				},
			},
			"spec": map[string]any{
				"accessModes":      []any{"ReadWriteOnce"},
				"storageClassName": m.StorageClass,
				"resources":        map[string]any{"requests": map[string]any{"storage": size}},
			},
		}
		if err := m.API.CreatePVC(ctx, m.Namespace, pvc); err != nil {
			return fmt.Errorf("create the PVC %s: %w", claim, err)
		}
	}
	if m.NixDeployment != "" {
		// First the builder: the daemon pod (with this command) goes away after its patch.
		err := m.API.PatchDeployment(ctx, m.Namespace, m.NixDeployment, Patch([]string{"nix"}, name, claim, dir, true))
		if err != nil && !kube.IsNotFound(err) {
			return fmt.Errorf("add the workspace to %s: %w", m.NixDeployment, err)
		}
	}
	containers := []string{"daemon"}
	if m.SyncContainer {
		containers = append(containers, "sync")
	}
	if err := m.API.PatchDeployment(ctx, m.Namespace, m.DaemonDeployment, Patch(containers, name, claim, dir, false)); err != nil {
		return fmt.Errorf("add the workspace to %s: %w", m.DaemonDeployment, err)
	}
	return nil
}

// Patch is the strategic merge patch that adds the workspace volume to a Deployment and mounts it in the containers.
func Patch(containers []string, name, claim, dir string, readOnly bool) map[string]any {
	mount := map[string]any{"name": VolumeName(name), "mountPath": dir}
	if readOnly {
		mount["readOnly"] = true
	}
	cs := make([]any, 0, len(containers))
	for _, c := range containers {
		cs = append(cs, map[string]any{"name": c, "volumeMounts": []any{mount}})
	}
	return map[string]any{"spec": map[string]any{"template": map[string]any{"spec": map[string]any{
		"volumes": []any{map[string]any{"name": VolumeName(name),
			"persistentVolumeClaim": map[string]any{"claimName": claim}}},
		"containers": cs,
	}}}}
}
