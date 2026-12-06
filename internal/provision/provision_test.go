package provision

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/scm2342/happiest/internal/jwttest"
	"github.com/scm2342/happiest/internal/kube"
	"github.com/scm2342/happiest/internal/portal"
)

const iss = "https://kc.example/realms/happiest"

// fakeKube keeps the applied objects by their API path.
type fakeKube struct {
	objs    map[string]map[string]any
	applies int
	failAt  int // the applyth call fails (1-based); 0: never
}

func (f *fakeKube) GetNamespace(_ context.Context, name string) (*kube.NamespaceInfo, error) {
	o, ok := f.objs["/api/v1/namespaces/"+name]
	if !ok {
		return nil, &kube.StatusError{Code: http.StatusNotFound, Message: "not found"}
	}
	var info kube.NamespaceInfo
	b, _ := json.Marshal(o)
	_ = json.Unmarshal(b, &info)
	return &info, nil
}

// ListNamespaces gives the namespaces (the selector is not checked: the provisioner filters by name and annotation).
func (f *fakeKube) ListNamespaces(_ context.Context, _ string) ([]kube.NamespaceInfo, error) {
	var out []kube.NamespaceInfo
	for p, o := range f.objs {
		if !strings.HasPrefix(p, "/api/v1/namespaces/") || strings.Count(p, "/") != 4 {
			continue
		}
		var info kube.NamespaceInfo
		b, _ := json.Marshal(o)
		_ = json.Unmarshal(b, &info)
		out = append(out, info)
	}
	return out, nil
}

func (f *fakeKube) Apply(_ context.Context, manager string, obj map[string]any) error {
	f.applies++
	if f.failAt != 0 && f.applies == f.failAt {
		return &kube.StatusError{Code: http.StatusInternalServerError, Message: "boom"}
	}
	if manager != FieldManager {
		panic("field manager " + manager)
	}
	p, err := kube.ObjectPath(obj)
	if err != nil {
		return err
	}
	f.objs[p] = obj
	return nil
}

// A template as mkK3sManifest renders it for the placeholder (shortened).
const tmpl = `[
 {"apiVersion":"v1","kind":"Namespace","metadata":{"name":"happiest-next-zzuserzz","labels":{"happiest.dev/user":"zzuserzz"}}},
 {"apiVersion":"v1","kind":"ServiceAccount","metadata":{"name":"happier-daemon-zzuserzz","namespace":"happiest-next-zzuserzz"}},
 {"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"happier-daemon-zzuserzz","namespace":"happiest-next-zzuserzz"},"spec":{"replicas":1}}
]`

type env struct {
	p    *Provisioner
	k    *fakeKube
	good jwttest.Key
}

func setup(t *testing.T) env {
	t.Helper()
	good, err := jwttest.NewKey("k1")
	if err != nil {
		t.Fatal(err)
	}
	set, _ := jwttest.JWKS(good)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(set) }))
	t.Cleanup(srv.Close)
	k := &fakeKube{objs: map[string]map[string]any{}}
	return env{
		p: &Provisioner{
			Verifier:    &portal.Verifier{Issuer: iss, ClientID: "happiest-next-portal", JWKSURL: srv.URL},
			Kube:        k,
			Template:    []byte(tmpl),
			Placeholder: "zzuserzz",
			Prefix:      "happiest-next",
			Group:       portal.GroupUsers,
			Log:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		},
		k:    k,
		good: good,
	}
}

func claims(user string, groups ...string) map[string]any {
	return map[string]any{"iss": iss, "exp": time.Now().Add(time.Hour).Unix(), "azp": "happiest-next-portal",
		"preferred_username": user, "groups": groups}
}

func sign(t *testing.T, k jwttest.Key, c map[string]any) string {
	t.Helper()
	s, err := k.Sign(c)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestRefusals(t *testing.T) {
	e := setup(t)
	forger, _ := jwttest.NewKey("k1") // the same kid, another key
	expired := claims("carol", portal.GroupUsers)
	expired["exp"] = time.Now().Add(-time.Minute).Unix()
	otherIssuer := claims("carol", portal.GroupUsers)
	otherIssuer["iss"] = "https://evil.example/realms/happiest"
	otherClient := claims("carol", portal.GroupUsers)
	otherClient["azp"] = "another-client"
	cases := map[string]struct {
		token  string
		status int
	}{
		"no token":         {"", http.StatusUnauthorized},
		"forged":           {sign(t, forger, claims("carol", portal.GroupUsers)), http.StatusUnauthorized},
		"expired":          {sign(t, e.good, expired), http.StatusUnauthorized},
		"other issuer":     {sign(t, e.good, otherIssuer), http.StatusUnauthorized},
		"other client":     {sign(t, e.good, otherClient), http.StatusUnauthorized},
		"no group":         {sign(t, e.good, claims("carol")), http.StatusForbidden},
		"only admins":      {sign(t, e.good, claims("carol", portal.GroupAdmins)), http.StatusForbidden},
		"name with dot":    {sign(t, e.good, claims("carol.x", portal.GroupUsers)), http.StatusForbidden},
		"name upper case":  {sign(t, e.good, claims("Carol", portal.GroupUsers)), http.StatusForbidden},
		"name too long":    {sign(t, e.good, claims(strings.Repeat("a", 33), portal.GroupUsers)), http.StatusForbidden},
		"name ends with -": {sign(t, e.good, claims("carol-", portal.GroupUsers)), http.StatusForbidden},
	}
	for n, c := range cases {
		_, _, err := e.p.Provision(context.Background(), c.token)
		var pe *Error
		if err == nil || !asError(err, &pe) || pe.Status != c.status {
			t.Errorf("%s: %v, want HTTP %d", n, err, c.status)
		}
	}
	if e.k.applies != 0 {
		t.Fatalf("a refused token applied %d objects", e.k.applies)
	}
}

func asError(err error, target **Error) bool {
	e, ok := err.(*Error)
	if ok {
		*target = e
	}
	return ok
}

func TestProvisionAndIdempotence(t *testing.T) {
	e := setup(t)
	tok := sign(t, e.good, claims("carol", portal.GroupUsers))
	user, state, err := e.p.Provision(context.Background(), tok)
	if err != nil || user != "carol" || state != StateCreated {
		t.Fatalf("%q %q %v", user, state, err)
	}
	want := []string{
		"/api/v1/namespaces/happiest-next-carol",
		"/api/v1/namespaces/happiest-next-carol/serviceaccounts/happier-daemon-carol",
		"/apis/apps/v1/namespaces/happiest-next-carol/deployments/happier-daemon-carol",
	}
	if len(e.k.objs) != len(want) {
		t.Fatalf("objects: %v", keys(e.k.objs))
	}
	for _, p := range want {
		if _, ok := e.k.objs[p]; !ok {
			t.Fatalf("missing %s in %v", p, keys(e.k.objs))
		}
	}
	for p, o := range e.k.objs {
		if b, _ := json.Marshal(o); strings.Contains(string(b), "zzuserzz") {
			t.Fatalf("%s still has the placeholder", p)
		}
	}
	ns := e.k.objs[want[0]]["metadata"].(map[string]any)
	if ns["annotations"].(map[string]any)[Annotation] != "complete" {
		t.Fatalf("namespace annotations: %v", ns["annotations"])
	}
	before := e.k.applies
	_, state, err = e.p.Provision(context.Background(), tok)
	if err != nil || state != StateExists || e.k.applies != before {
		t.Fatalf("second login: %q %v, %d new applies", state, err, e.k.applies-before)
	}
}

// A namespace that the provisioner did not make (a user in the Nix list): nothing changes.
func TestExistingNamespaceStays(t *testing.T) {
	e := setup(t)
	e.k.objs["/api/v1/namespaces/happiest-next-sven"] = map[string]any{"metadata": map[string]any{"name": "happiest-next-sven"}}
	_, state, err := e.p.Provision(context.Background(), sign(t, e.good, claims("sven", portal.GroupUsers)))
	if err != nil || state != StateExists || e.k.applies != 0 {
		t.Fatalf("%q %v, %d applies", state, err, e.k.applies)
	}
}

// A run that failed in the middle: the next login applies all objects again and completes them.
func TestFailedRunCompletesAtTheNextLogin(t *testing.T) {
	e := setup(t)
	e.k.failAt = 3 // the Deployment
	tok := sign(t, e.good, claims("carol", portal.GroupUsers))
	if _, _, err := e.p.Provision(context.Background(), tok); err == nil {
		t.Fatal("no error")
	}
	ns := e.k.objs["/api/v1/namespaces/happiest-next-carol"]["metadata"].(map[string]any)
	if ns["annotations"].(map[string]any)[Annotation] != "started" {
		t.Fatalf("annotations after the failure: %v", ns["annotations"])
	}
	e.k.failAt = 0
	if _, state, err := e.p.Provision(context.Background(), tok); err != nil || state != StateCreated {
		t.Fatalf("%q %v", state, err)
	}
	if len(e.k.objs) != 3 {
		t.Fatalf("objects: %v", keys(e.k.objs))
	}
}

func TestRender(t *testing.T) {
	e := setup(t)
	objs, err := e.p.Render("alice")
	if err != nil || len(objs) != 3 || name(objs[0]) != "happiest-next-alice" {
		t.Fatalf("%v %v", objs, err)
	}
	// The template is changed only by the plain replacement of the text.
	b, _ := json.Marshal(objs)
	var want []map[string]any
	_ = json.Unmarshal([]byte(strings.ReplaceAll(tmpl, "zzuserzz", "alice")), &want)
	w, _ := json.Marshal(want)
	if string(b) != string(w) {
		t.Fatalf("render:\n%s\nwant:\n%s", b, w)
	}
	for _, bad := range []string{"", "a.b", "../x", "A"} {
		if _, err := e.p.Render(bad); err == nil {
			t.Errorf("Render(%q) accepted", bad)
		}
	}
	e.p.Template = []byte(`[{"apiVersion":"v1","kind":"Namespace","metadata":{"name":"happiest-next-zzuserzz"}},` +
		`{"apiVersion":"v1","kind":"ServiceAccount","metadata":{"name":"x","namespace":"kube-system"}}]`)
	if _, err := e.p.Render("alice"); err == nil {
		t.Fatal("an object outside the namespace of the user was accepted")
	}
}

func TestHTTP(t *testing.T) {
	e := setup(t)
	srv := httptest.NewServer(e.p)
	defer srv.Close()
	post := func(tok string) (int, string) {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/provision", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if code, body := post("x"); code != http.StatusUnauthorized {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := post(sign(t, e.good, claims("carol", portal.GroupUsers))); code != 200 || !strings.Contains(body, `"created"`) {
		t.Fatalf("%d %s", code, body)
	}
	resp, err := http.Get(srv.URL + "/provision")
	if err != nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET: %v %v", resp, err)
	}
	resp.Body.Close()
}

func keys(m map[string]map[string]any) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// nsObj is a namespace object with an annotation of the provisioner ("" for none).
func nsObj(name, mark string) map[string]any {
	m := map[string]any{"name": name}
	if mark != "" {
		m["annotations"] = map[string]any{Annotation: mark}
	}
	return map[string]any{"apiVersion": "v1", "kind": "Namespace", "metadata": m}
}

func replicas(t *testing.T, k *fakeKube, user string) any {
	t.Helper()
	d, ok := k.objs["/apis/apps/v1/namespaces/happiest-next-"+user+"/deployments/happier-daemon-"+user]
	if !ok {
		return nil
	}
	return d["spec"].(map[string]any)["replicas"]
}

// The update of provisioned users (plan 02, "Provisioning at the first login"): at its start the provisioner applies
// the current template to each namespace that it made. A namespace without its annotation (the Nix list) and a
// namespace of another prefix stay as they are; a started namespace is completed; nothing is deleted.
func TestReapply(t *testing.T) {
	e := setup(t)
	// Two users made with an old template, one started run, a user of the Nix list, another instance.
	for _, u := range []string{"alice", "bob"} {
		e.k.objs["/api/v1/namespaces/happiest-next-"+u] = nsObj("happiest-next-"+u, "complete")
	}
	e.k.objs["/api/v1/namespaces/happiest-next-carol"] = nsObj("happiest-next-carol", "started")
	e.k.objs["/api/v1/namespaces/happiest-next-sven"] = nsObj("happiest-next-sven", "")
	e.k.objs["/api/v1/namespaces/happiest-alice"] = nsObj("happiest-alice", "complete")
	e.k.objs["/api/v1/namespaces/happiest-next-alice/configmaps/kept"] = map[string]any{"kind": "ConfigMap"}
	// The new template: two replicas.
	e.p.Template = []byte(strings.Replace(tmpl, `"spec":{"replicas":1}`, `"spec":{"replicas":2}`, 1))
	n, err := e.p.Reapply(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("reapplied %d users, want 3", n)
	}
	for _, u := range []string{"alice", "bob", "carol"} {
		if got := replicas(t, e.k, u); got != float64(2) && got != 2 {
			t.Fatalf("%s: replicas %v", u, got)
		}
		ns := e.k.objs["/api/v1/namespaces/happiest-next-"+u]["metadata"].(map[string]any)
		if ns["annotations"].(map[string]any)[Annotation] != "complete" {
			t.Fatalf("%s: annotation %v", u, ns["annotations"])
		}
	}
	if replicas(t, e.k, "sven") != nil {
		t.Fatal("the namespace of the Nix list got objects")
	}
	if _, ok := e.k.objs["/apis/apps/v1/namespaces/happiest-alice/deployments/happier-daemon-alice"]; ok {
		t.Fatal("a namespace of another prefix got objects")
	}
	if _, ok := e.k.objs["/api/v1/namespaces/happiest-next-alice/configmaps/kept"]; !ok {
		t.Fatal("an object was deleted")
	}
}

// A namespace whose name is not a valid user name after the prefix is left alone.
func TestReapplySkipsAnInvalidName(t *testing.T) {
	e := setup(t)
	e.k.objs["/api/v1/namespaces/happiest-next-Bad.Name"] = nsObj("happiest-next-Bad.Name", "complete")
	n, err := e.p.Reapply(context.Background())
	if err != nil || n != 0 {
		t.Fatalf("n %d err %v", n, err)
	}
}
