// Package kube is a minimal client for the Kubernetes API: pods, PVCs and Deployment patches, JSON over HTTPS, no dependencies.
// The model of the calls is packages/agent-runtime/src/k8s.ts in agentbot.
package kube

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const saDir = "/var/run/secrets/kubernetes.io/serviceaccount"

// Client talks to one API server.
type Client struct {
	BaseURL string
	// Token gives the bearer token for each request. In a pod it reads the projected token file each time,
	// because the kubelet rotates it.
	Token func() (string, error)
	HTTP  *http.Client
}

// InCluster makes a client from the service account of the pod.
func InCluster() (*Client, error) {
	host, port := os.Getenv("KUBERNETES_SERVICE_HOST"), os.Getenv("KUBERNETES_SERVICE_PORT")
	if host == "" || port == "" {
		return nil, errors.New("kube: not in a cluster (KUBERNETES_SERVICE_HOST is not set)")
	}
	ca, err := os.ReadFile(saDir + "/ca.crt")
	if err != nil {
		return nil, fmt.Errorf("kube: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		return nil, errors.New("kube: no certificate in ca.crt")
	}
	return &Client{
		BaseURL: "https://" + net.JoinHostPort(host, port),
		Token: func() (string, error) {
			b, err := os.ReadFile(saDir + "/token")
			return strings.TrimSpace(string(b)), err
		},
		HTTP: &http.Client{
			Timeout:   30 * time.Second,
			Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}},
		},
	}, nil
}

// Namespace of the pod, from the service account files.
func Namespace() (string, error) {
	b, err := os.ReadFile(saDir + "/namespace")
	return strings.TrimSpace(string(b)), err
}

// Pod is the part of a pod that happiest reads.
type Pod struct {
	Metadata struct {
		Name              string            `json:"name"`
		UID               string            `json:"uid"`
		Labels            map[string]string `json:"labels"`
		Annotations       map[string]string `json:"annotations"`
		CreationTimestamp time.Time         `json:"creationTimestamp"`
		DeletionTimestamp *time.Time        `json:"deletionTimestamp"`
	} `json:"metadata"`
	Status struct {
		Phase      string `json:"phase"`
		PodIP      string `json:"podIP"`
		Reason     string `json:"reason"`
		Message    string `json:"message"`
		Conditions []struct {
			Type   string `json:"type"`
			Status string `json:"status"`
		} `json:"conditions"`
		ContainerStatuses []struct {
			Name  string `json:"name"`
			State struct {
				Waiting *struct {
					Reason  string `json:"reason"`
					Message string `json:"message"`
				} `json:"waiting"`
				Terminated *struct {
					ExitCode int    `json:"exitCode"`
					Reason   string `json:"reason"`
					Message  string `json:"message"`
				} `json:"terminated"`
			} `json:"state"`
		} `json:"containerStatuses"`
	} `json:"status"`
}

// Ready is true when the pod has an IP and the condition Ready.
func (p *Pod) Ready() bool {
	if p.Status.PodIP == "" {
		return false
	}
	for _, c := range p.Status.Conditions {
		if c.Type == "Ready" {
			return c.Status == "True"
		}
	}
	return false
}

// Problem describes why a pod cannot become ready, or "" if it can still become ready.
func (p *Pod) Problem() string {
	switch p.Status.Phase {
	case "Failed", "Succeeded":
		return fmt.Sprintf("pod %s ended: %s %s %s", p.Metadata.Name, p.Status.Phase, p.Status.Reason, p.Status.Message)
	}
	for _, c := range p.Status.ContainerStatuses {
		if w := c.State.Waiting; w != nil {
			switch w.Reason {
			case "ErrImageNeverPull", "ImagePullBackOff", "ErrImagePull", "CreateContainerConfigError",
				"CreateContainerError", "InvalidImageName", "CrashLoopBackOff":
				return fmt.Sprintf("container %s: %s: %s", c.Name, w.Reason, w.Message)
			}
		}
		if t := c.State.Terminated; t != nil {
			return fmt.Sprintf("container %s ended: exit %d %s %s", c.Name, t.ExitCode, t.Reason, t.Message)
		}
	}
	return ""
}

// StatusError is a response of the API server that is not 2xx.
type StatusError struct {
	Code    int
	Message string
}

func (e *StatusError) Error() string { return fmt.Sprintf("kube: HTTP %d: %s", e.Code, e.Message) }

// IsNotFound is true for a 404 of the API server.
func IsNotFound(err error) bool {
	var s *StatusError
	return errors.As(err, &s) && s.Code == http.StatusNotFound
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	return c.doType(ctx, method, path, "application/json", body, out)
}

func (c *Client) doType(ctx context.Context, method, path, contentType string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	if c.Token != nil {
		tok, err := c.Token()
		if err != nil {
			return fmt.Errorf("kube: token: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		var st struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(data, &st)
		if st.Message == "" {
			st.Message = strings.TrimSpace(string(data))
		}
		return &StatusError{Code: resp.StatusCode, Message: st.Message}
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

func podsPath(ns string) string { return "/api/v1/namespaces/" + url.PathEscape(ns) + "/pods" }

// CreatePod creates the pod (any JSON-encodable value with apiVersion, kind, metadata, spec).
func (c *Client) CreatePod(ctx context.Context, ns string, pod any) (*Pod, error) {
	var out Pod
	return &out, c.do(ctx, http.MethodPost, podsPath(ns), pod, &out)
}

// GetPod reads one pod.
func (c *Client) GetPod(ctx context.Context, ns, name string) (*Pod, error) {
	var out Pod
	return &out, c.do(ctx, http.MethodGet, podsPath(ns)+"/"+url.PathEscape(name), nil, &out)
}

// DeletePod deletes one pod. A pod that does not exist is not an error.
func (c *Client) DeletePod(ctx context.Context, ns, name string, graceSeconds int) error {
	q := url.Values{"gracePeriodSeconds": {fmt.Sprint(graceSeconds)}}
	err := c.do(ctx, http.MethodDelete, podsPath(ns)+"/"+url.PathEscape(name)+"?"+q.Encode(), nil, nil)
	if IsNotFound(err) {
		return nil
	}
	return err
}

// ListPods lists the pods that match a label selector.
func (c *Client) ListPods(ctx context.Context, ns, selector string) ([]Pod, error) {
	var out struct {
		Items []Pod `json:"items"`
	}
	q := url.Values{"labelSelector": {selector}}
	return out.Items, c.do(ctx, http.MethodGet, podsPath(ns)+"?"+q.Encode(), nil, &out)
}

// PVC is the part of a PersistentVolumeClaim that happiest reads.
type PVC struct {
	Metadata struct {
		Name   string            `json:"name"`
		Labels map[string]string `json:"labels"`
	} `json:"metadata"`
	Spec struct {
		Resources struct {
			Requests map[string]string `json:"requests"`
		} `json:"resources"`
	} `json:"spec"`
	Status struct {
		Phase string `json:"phase"`
	} `json:"status"`
}

func pvcsPath(ns string) string {
	return "/api/v1/namespaces/" + url.PathEscape(ns) + "/persistentvolumeclaims"
}

// GetPVC reads one PersistentVolumeClaim.
func (c *Client) GetPVC(ctx context.Context, ns, name string) (*PVC, error) {
	var out PVC
	return &out, c.do(ctx, http.MethodGet, pvcsPath(ns)+"/"+url.PathEscape(name), nil, &out)
}

// CreatePVC creates a PersistentVolumeClaim.
func (c *Client) CreatePVC(ctx context.Context, ns string, pvc any) error {
	return c.do(ctx, http.MethodPost, pvcsPath(ns), pvc, nil)
}

// ListPVCs lists the PersistentVolumeClaims that match a label selector.
func (c *Client) ListPVCs(ctx context.Context, ns, selector string) ([]PVC, error) {
	var out struct {
		Items []PVC `json:"items"`
	}
	q := url.Values{"labelSelector": {selector}}
	return out.Items, c.do(ctx, http.MethodGet, pvcsPath(ns)+"?"+q.Encode(), nil, &out)
}

// PatchDeployment changes a Deployment with a strategic merge patch.
func (c *Client) PatchDeployment(ctx context.Context, ns, name string, patch any) error {
	return c.doType(ctx, http.MethodPatch, "/apis/apps/v1/namespaces/"+url.PathEscape(ns)+"/deployments/"+
		url.PathEscape(name), "application/strategic-merge-patch+json", patch, nil)
}
