// Package provision is happiest-provision (ADR-0019; plan 02, "Provisioning at the first login"): it makes the
// parts of a user of an instance (the namespace, the daemon, the volumes, …) at the first login of the user in the
// portal. The parts come from a template that lib.mkK3sManifest renders for a placeholder user, thus the manifest
// stays the one definition of them. It never deletes (question 77): the admin removes a user (`happiest remove`).
package provision

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/scm2342/happiest/internal/kube"
	"github.com/scm2342/happiest/internal/portal"
)

// FieldManager is the field manager of the server-side apply.
const FieldManager = "happiest-provision"

// Annotation marks a namespace that the provisioner made: "started" while it applies the objects, "complete" after
// the last one. A namespace without it (for example of a user in the Nix list of the addon) stays as it is.
const Annotation = "happiest.dev/provisioned"

// The states of an answer.
const (
	StateExists  = "exists"
	StateCreated = "created"
)

// Kube is the part of the Kubernetes API that the provisioner uses.
type Kube interface {
	GetNamespace(ctx context.Context, name string) (*kube.NamespaceInfo, error)
	ListNamespaces(ctx context.Context, labelSelector string) ([]kube.NamespaceInfo, error)
	Apply(ctx context.Context, fieldManager string, obj map[string]any) error
}

// Provisioner makes the parts of the user of a valid access token.
type Provisioner struct {
	Verifier *portal.Verifier
	Kube     Kube
	// Template is the JSON list of the objects of one user, for the user Placeholder (from mkK3sManifest).
	Template    []byte
	Placeholder string
	// Prefix: the namespace of a user is "<Prefix>-<user>".
	Prefix string
	// Group: only members get parts (question 79: happiest-users).
	Group string
	Log   *slog.Logger

	mu sync.Mutex
}

// Error is a refusal with an HTTP status.
type Error struct {
	Status int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

func refuse(status int, format string, a ...any) error {
	return &Error{Status: status, Msg: fmt.Sprintf(format, a...)}
}

// Render gives the objects of a user: the template with the user in place of the placeholder. The placeholder and
// a user name contain only letters, digits and "-", thus a plain replacement of the text is exact (the same as
// builtins.replaceStrings in the check provision-template).
func (p *Provisioner) Render(user string) ([]map[string]any, error) {
	if !portal.ValidUserName(user) {
		return nil, fmt.Errorf("not a valid user name: %q", user)
	}
	if p.Placeholder == "" || !strings.Contains(string(p.Template), p.Placeholder) {
		return nil, errors.New("the template has no placeholder")
	}
	var objs []map[string]any
	if err := json.Unmarshal([]byte(strings.ReplaceAll(string(p.Template), p.Placeholder, user)), &objs); err != nil {
		return nil, fmt.Errorf("template: %w", err)
	}
	ns := p.Prefix + "-" + user
	if len(objs) == 0 || objs[0]["kind"] != "Namespace" || name(objs[0]) != ns {
		return nil, fmt.Errorf("template: the first object is not the namespace %s", ns)
	}
	for _, o := range objs[1:] {
		if m, _ := o["metadata"].(map[string]any); m == nil || m["namespace"] != ns {
			return nil, fmt.Errorf("template: %v %s is not in the namespace %s", o["kind"], name(o), ns)
		}
	}
	return objs, nil
}

func name(o map[string]any) string {
	m, _ := o["metadata"].(map[string]any)
	s, _ := m["name"].(string)
	return s
}

// Provision checks the token and makes the parts of its user. It gives the user and StateExists (nothing to do) or
// StateCreated.
func (p *Provisioner) Provision(ctx context.Context, token string) (string, string, error) {
	if token == "" {
		return "", "", refuse(http.StatusUnauthorized, "no token")
	}
	c, err := p.Verifier.Verify(token)
	if err != nil {
		return "", "", refuse(http.StatusUnauthorized, "token: %v", err)
	}
	if !slices.Contains(c.Groups, p.Group) {
		return c.Username, "", refuse(http.StatusForbidden, "not in the group %s", p.Group)
	}
	if !portal.ValidUserName(c.Username) {
		return c.Username, "", refuse(http.StatusForbidden, "not a valid user name: %q", c.Username)
	}
	user := c.Username
	objs, err := p.Render(user)
	if err != nil {
		return user, "", err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	ns := p.Prefix + "-" + user
	info, err := p.Kube.GetNamespace(ctx, ns)
	switch {
	case err == nil && info.Metadata.Annotations[Annotation] == "complete":
		return user, StateExists, nil
	case err == nil && info.Metadata.Annotations[Annotation] == "":
		// Not made by the provisioner: the namespace of a user in the Nix list. Never fight the auto-deploy of k3s.
		return user, StateExists, nil
	case err != nil && !kube.IsNotFound(err):
		return user, "", fmt.Errorf("namespace %s: %w", ns, err)
	}
	// A new namespace, or one that a failed earlier run started: apply all objects (idempotent).
	if err := p.applyAll(ctx, objs, "started"); err != nil {
		return user, "", err
	}
	p.Log.Info("provisioned", "user", user, "namespace", ns, "objects", len(objs))
	return user, StateCreated, nil
}

// applyAll applies the objects of a user: the namespace first with the mark (started, or complete for an update),
// then the other objects, then the namespace with the mark complete. A server-side apply of the same field manager:
// it changes only what the template changed, and never deletes an object.
func (p *Provisioner) applyAll(ctx context.Context, objs []map[string]any, mark string) error {
	ns := name(objs[0])
	if err := p.Kube.Apply(ctx, FieldManager, annotated(objs[0], mark)); err != nil {
		return fmt.Errorf("apply namespace %s: %w", ns, err)
	}
	for _, o := range objs[1:] {
		if err := p.Kube.Apply(ctx, FieldManager, o); err != nil {
			return fmt.Errorf("apply %v %s: %w", o["kind"], name(o), err)
		}
	}
	if mark != "complete" {
		if err := p.Kube.Apply(ctx, FieldManager, annotated(objs[0], "complete")); err != nil {
			return fmt.Errorf("apply namespace %s: %w", ns, err)
		}
	}
	return nil
}

// Reapply applies the current template to each namespace that the provisioner made (the annotation Annotation),
// at the start of the provisioner (plan 02, "Provisioning at the first login"): thus a deploy with a new template
// updates the provisioned users, as it updates the users of a Nix list. A namespace without the annotation (a user
// of a Nix list) stays as it is. It does not ask Keycloak: a user that left the group is updated too (the admin
// removes users). It gives the number of updated users; an error of one user does not stop the others.
func (p *Provisioner) Reapply(ctx context.Context) (int, error) {
	list, err := p.Kube.ListNamespaces(ctx, "app.kubernetes.io/component=namespace")
	if err != nil {
		return 0, fmt.Errorf("list namespaces: %w", err)
	}
	slices.SortFunc(list, func(a, b kube.NamespaceInfo) int { return strings.Compare(a.Metadata.Name, b.Metadata.Name) })
	n := 0
	var errs []error
	for _, info := range list {
		mark := info.Metadata.Annotations[Annotation]
		user, ok := strings.CutPrefix(info.Metadata.Name, p.Prefix+"-")
		if !ok || mark == "" || !portal.ValidUserName(user) {
			continue
		}
		objs, err := p.Render(user)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", user, err))
			continue
		}
		p.mu.Lock()
		err = p.applyAll(ctx, objs, mark)
		p.mu.Unlock()
		if err != nil {
			p.Log.Warn("update", "user", user, "err", err)
			errs = append(errs, fmt.Errorf("%s: %w", user, err))
			continue
		}
		p.Log.Info("updated", "user", user, "namespace", info.Metadata.Name, "objects", len(objs))
		n++
	}
	return n, errors.Join(errs...)
}

// annotated gives a copy of the namespace object with the annotation of the provisioner.
func annotated(nsObj map[string]any, state string) map[string]any {
	out := map[string]any{}
	for k, v := range nsObj {
		out[k] = v
	}
	meta := map[string]any{}
	if m, ok := nsObj["metadata"].(map[string]any); ok {
		for k, v := range m {
			meta[k] = v
		}
	}
	ann := map[string]any{}
	if a, ok := meta["annotations"].(map[string]any); ok {
		for k, v := range a {
			ann[k] = v
		}
	}
	ann[Annotation] = state
	meta["annotations"] = ann
	out["metadata"] = meta
	return out
}

// ServeHTTP: POST /provision with the access token of the user (Authorization: Bearer), and GET /healthz.
func (p *Provisioner) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/healthz":
		_, _ = w.Write([]byte("ok\n"))
		return
	case r.URL.Path != "/provision" || r.Method != http.MethodPost:
		http.NotFound(w, r)
		return
	}
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	user, state, err := p.Provision(r.Context(), tok)
	if err != nil {
		status := http.StatusInternalServerError
		var e *Error
		if errors.As(err, &e) {
			status = e.Status
		}
		p.Log.Warn("refused", "user", user, "status", status, "err", err)
		http.Error(w, err.Error(), status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"user": user, "state": state})
}
