package kube

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestObjectPath(t *testing.T) {
	ok := map[string]map[string]any{
		"/api/v1/namespaces/n": {"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": "n"}},
		"/api/v1/namespaces/n/serviceaccounts/sa": {"apiVersion": "v1", "kind": "ServiceAccount",
			"metadata": map[string]any{"name": "sa", "namespace": "n"}},
		"/apis/rbac.authorization.k8s.io/v1/namespaces/n/roles/r": {"apiVersion": "rbac.authorization.k8s.io/v1",
			"kind": "Role", "metadata": map[string]any{"name": "r", "namespace": "n"}},
		"/apis/apps/v1/namespaces/n/deployments/d": {"apiVersion": "apps/v1", "kind": "Deployment",
			"metadata": map[string]any{"name": "d", "namespace": "n"}},
	}
	for want, o := range ok {
		if got, err := ObjectPath(o); err != nil || got != want {
			t.Errorf("%s: %q %v", want, got, err)
		}
	}
	bad := map[string]map[string]any{
		"a ClusterRole": {"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "ClusterRole", "metadata": map[string]any{"name": "x"}},
		"a Secret":      {"apiVersion": "v1", "kind": "Secret", "metadata": map[string]any{"name": "x", "namespace": "n"}},
		"no name":       {"apiVersion": "v1", "kind": "ServiceAccount", "metadata": map[string]any{"namespace": "n"}},
		"no namespace":  {"apiVersion": "v1", "kind": "ServiceAccount", "metadata": map[string]any{"name": "x"}},
		"a namespaced Namespace": {"apiVersion": "v1", "kind": "Namespace",
			"metadata": map[string]any{"name": "x", "namespace": "n"}},
	}
	for n, o := range bad {
		if _, err := ObjectPath(o); err == nil {
			t.Errorf("%s: accepted", n)
		}
	}
}

func TestListNamespaces(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Method + " " + r.URL.Path + "?" + r.URL.RawQuery
		_, _ = w.Write([]byte(`{"items":[{"metadata":{"name":"happiest-next-alice","annotations":{"happiest.dev/provisioned":"complete"}}}]}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Token: func() (string, error) { return "t", nil }, HTTP: srv.Client()}
	list, err := c.ListNamespaces(context.Background(), "app.kubernetes.io/component=namespace")
	if err != nil {
		t.Fatal(err)
	}
	if got != "GET /api/v1/namespaces?labelSelector=app.kubernetes.io%2Fcomponent%3Dnamespace" {
		t.Fatalf("request %q", got)
	}
	if len(list) != 1 || list[0].Metadata.Name != "happiest-next-alice" ||
		list[0].Metadata.Annotations["happiest.dev/provisioned"] != "complete" {
		t.Fatalf("list %+v", list)
	}
}
