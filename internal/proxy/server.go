package proxy

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/scm2342/happiest/internal/kube"
	"github.com/scm2342/happiest/internal/session"
)

// SessionHeader carries the session token on /mcp requests. Not "Authorization": the MCP server of Happier can
// have its own headers, and they must pass unchanged.
const SessionHeader = "X-Happiest-Session"

// Handler serves the routes for session pods. model can be nil (no /model route).
func Handler(reg *Registry, model *Model, log *slog.Logger) http.Handler {
	return HandlerWithGit(reg, model, nil, log)
}

// HandlerWithGit also serves /git/ (plan 02, "Git") when git is not nil.
func HandlerWithGit(reg *Registry, model *Model, git *Git, log *slog.Logger) http.Handler {
	return HandlerAll(reg, model, git, nil, log)
}

// HandlerAll also serves /funnel/ (plan 06) when fl is not nil.
func HandlerAll(reg *Registry, model *Model, git *Git, fl *Funnel, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	if git != nil {
		mux.Handle("/git/", git)
	}
	if fl != nil {
		mux.HandleFunc("/funnel/mcp", fl.serveMCP)
		mux.HandleFunc("POST /funnel/hook/{event}", fl.serveHook)
	} else {
		// The session image has the hooks also in an instance without the work funnel: no context, and the stop is
		// permitted (plan 06, "Hooks").
		mux.HandleFunc("POST /funnel/hook/{event}", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("{}\n"))
		})
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	if model != nil {
		mux.Handle("/model/", model)
		mux.HandleFunc("GET /status", model.Status)
	}
	mux.HandleFunc("/mcp/{key}/{port}/", func(w http.ResponseWriter, r *http.Request) {
		mcp(reg, log, w, r)
	})
	return mux
}

// mcp forwards /mcp/<key>/<port>/<rest> to http://127.0.0.1:<port>/<rest> (plan 02, "MCP").
func mcp(reg *Registry, log *slog.Logger, w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	port, err := strconv.Atoi(r.PathValue("port"))
	token := r.Header.Get(SessionHeader)
	if err != nil || token == "" || !reg.Permits(token, key, port) {
		log.Warn("mcp refused", "key", key, "port", r.PathValue("port"), "token", token != "")
		reg.Metrics.Inc("happiest_mcp_requests_total", "result", "refused")
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	list := false
	entry, _ := reg.Lookup(token)
	allowed := reg.toolsFor(entry)
	if r.Method == http.MethodPost {
		body, err := io.ReadAll(io.LimitReader(r.Body, maxMCPBody+1))
		r.Body.Close()
		if err != nil || len(body) > maxMCPBody {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		var refused []rpcMessage
		body, refused, list = reg.mcpCheck(ctx, entry, body, allowed)
		cancel()
		if len(refused) > 0 {
			log.Warn("mcp tool refused", "key", key, "tool", refused[0].Params.Name, "reason", refused[0].reason)
			reg.Metrics.Inc("happiest_mcp_requests_total", "result", "refused_tool")
			if len(refused) == 1 && !bytes.HasPrefix(bytes.TrimSpace(body), []byte("[")) {
				refuseTool(w, refused[0])
				return
			}
			http.Error(w, "happiest: an MCP tool in the batch is not permitted", http.StatusForbidden)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.ContentLength = int64(len(body))
	}
	reg.Metrics.Inc("happiest_mcp_requests_total", "result", "ok")
	prefix := "/mcp/" + key + "/" + strconv.Itoa(port)
	target := &url.URL{Scheme: "http", Host: "127.0.0.1:" + strconv.Itoa(port)}
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.URL.Path = strings.TrimPrefix(r.URL.Path, prefix)
			pr.Out.URL.RawPath = ""
			if pr.Out.URL.Path == "" {
				pr.Out.URL.Path = "/"
			}
			pr.Out.Host = target.Host
			pr.Out.Header.Del(SessionHeader)
		},
		FlushInterval: -1, // MCP over SSE
	}
	if list {
		rp.ModifyResponse = func(resp *http.Response) error { return filterToolsResponse(resp, allowed) }
	}
	rp.ServeHTTP(w, r)
}

// PodAPI is the part of the kube client that the reaper uses.
type PodAPI interface {
	ListPods(ctx context.Context, ns, selector string) ([]kube.Pod, error)
	DeletePod(ctx context.Context, ns, name string, graceSeconds int) error
}

// Reaper deletes session pods of its user that no launcher holds: pods of an earlier daemon pod, and pods whose
// launcher is gone (plan 02, "Launcher").
type Reaper struct {
	API       PodAPI
	Registry  *Registry
	Namespace string
	User      string
	DaemonUID string
	// Grace protects a pod between its creation and the registration (the launcher registers first, so this
	// only covers clock skew and slow API calls).
	Grace    time.Duration
	Interval time.Duration
	Log      *slog.Logger
	Now      func() time.Time
}

// Once runs one pass and returns the names of the deleted pods.
func (rp *Reaper) Once(ctx context.Context) ([]string, error) {
	sel := session.LabelApp + "=" + session.AppName + "," + session.LabelComponent + "=" + session.ComponentPod +
		"," + session.LabelUser + "=" + rp.User
	pods, err := rp.API.ListPods(ctx, rp.Namespace, sel)
	if err != nil {
		return nil, err
	}
	now := time.Now
	if rp.Now != nil {
		now = rp.Now
	}
	var deleted []string
	for _, p := range pods {
		name := p.Metadata.Name
		var why string
		switch {
		case p.Metadata.DeletionTimestamp != nil:
			continue
		case p.Metadata.Labels[session.LabelDaemonUID] != rp.DaemonUID:
			why = "pod of an earlier daemon"
		case !rp.Registry.HasPod(name) && now().Sub(p.Metadata.CreationTimestamp) > rp.Grace:
			why = "no launcher holds it"
		default:
			continue
		}
		if err := rp.API.DeletePod(ctx, rp.Namespace, name, 0); err != nil {
			rp.Log.Warn("reap failed", "pod", name, "err", err)
			continue
		}
		rp.Log.Info("reaped", "pod", name, "reason", why)
		rp.Registry.Metrics.Inc("happiest_reaped_pods_total", "reason", why)
		deleted = append(deleted, name)
	}
	return deleted, nil
}

// Run repeats Once until ctx ends.
func (rp *Reaper) Run(ctx context.Context) {
	t := time.NewTicker(rp.Interval)
	defer t.Stop()
	for {
		if _, err := rp.Once(ctx); err != nil && ctx.Err() == nil {
			rp.Log.Warn("reaper", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
