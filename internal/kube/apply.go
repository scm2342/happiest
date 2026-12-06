package kube

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// The kinds that Apply knows: the objects of a user in the manifest (plan 02, "Provisioning at the first login").
// The value is the plural name of the resource and whether the kind is in a namespace.
var applyKinds = map[string]struct {
	plural     string
	namespaced bool
}{
	"v1/Namespace":                             {"namespaces", false},
	"v1/ServiceAccount":                        {"serviceaccounts", true},
	"v1/ConfigMap":                             {"configmaps", true},
	"v1/Service":                               {"services", true},
	"v1/PersistentVolumeClaim":                 {"persistentvolumeclaims", true},
	"v1/ResourceQuota":                         {"resourcequotas", true},
	"rbac.authorization.k8s.io/v1/Role":        {"roles", true},
	"rbac.authorization.k8s.io/v1/RoleBinding": {"rolebindings", true},
	"apps/v1/Deployment":                       {"deployments", true},
	"networking.k8s.io/v1/NetworkPolicy":       {"networkpolicies", true},
}

// ObjectPath gives the API path of an object (apiVersion, kind, metadata.name, metadata.namespace). It refuses a
// kind that Apply does not know.
func ObjectPath(obj map[string]any) (string, error) {
	apiVersion, _ := obj["apiVersion"].(string)
	kind, _ := obj["kind"].(string)
	meta, _ := obj["metadata"].(map[string]any)
	name, _ := meta["name"].(string)
	ns, _ := meta["namespace"].(string)
	k, ok := applyKinds[apiVersion+"/"+kind]
	if !ok {
		return "", fmt.Errorf("kube: kind %s %s is not permitted", apiVersion, kind)
	}
	if name == "" {
		return "", fmt.Errorf("kube: %s without a name", kind)
	}
	if k.namespaced != (ns != "") {
		return "", fmt.Errorf("kube: %s %s: the namespace %q does not fit the kind", kind, name, ns)
	}
	base := "/apis/" + apiVersion
	if !strings.Contains(apiVersion, "/") {
		base = "/api/" + apiVersion
	}
	if k.namespaced {
		base += "/namespaces/" + url.PathEscape(ns)
	}
	return base + "/" + k.plural + "/" + url.PathEscape(name), nil
}

// Apply writes an object with a server-side apply of the field manager. It does not take over fields of another
// manager (no force): a conflict is an error.
func (c *Client) Apply(ctx context.Context, fieldManager string, obj map[string]any) error {
	p, err := ObjectPath(obj)
	if err != nil {
		return err
	}
	q := url.Values{"fieldManager": {fieldManager}}
	return c.doType(ctx, http.MethodPatch, p+"?"+q.Encode(), "application/apply-patch+yaml", obj, nil)
}

// NamespaceInfo is the part of a namespace that happiest reads.
type NamespaceInfo struct {
	Metadata struct {
		Name        string            `json:"name"`
		Labels      map[string]string `json:"labels"`
		Annotations map[string]string `json:"annotations"`
	} `json:"metadata"`
}

// ListNamespaces lists the namespaces with the labels of the selector (for example "app.kubernetes.io/component=x").
func (c *Client) ListNamespaces(ctx context.Context, labelSelector string) ([]NamespaceInfo, error) {
	var out struct {
		Items []NamespaceInfo `json:"items"`
	}
	q := url.Values{}
	if labelSelector != "" {
		q.Set("labelSelector", labelSelector)
	}
	if err := c.do(ctx, http.MethodGet, "/api/v1/namespaces?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

// GetNamespace reads a namespace. A missing namespace gives an error for which IsNotFound is true.
func (c *Client) GetNamespace(ctx context.Context, name string) (*NamespaceInfo, error) {
	var out NamespaceInfo
	return &out, c.do(ctx, http.MethodGet, "/api/v1/namespaces/"+url.PathEscape(name), nil, &out)
}
