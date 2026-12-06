// Package metrics is a small Prometheus text exporter without dependencies (ADR-0010): counters with labels and
// gauges from functions. The VictoriaMetrics of dc1 scrapes it (plan 02, "Monitoring").
//
// All methods accept a nil *Registry and then do nothing, so that a component without metrics needs no checks.
package metrics

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
)

// Registry keeps the metrics of one process.
type Registry struct {
	// Const are labels of all series (for example user="sven").
	Const map[string]string

	mu       sync.Mutex
	help     map[string]string
	counters map[string]map[string]uint64 // name -> label string -> value
	gauges   map[string]func() float64
}

func New(constLabels map[string]string) *Registry {
	return &Registry{Const: constLabels, help: map[string]string{}, counters: map[string]map[string]uint64{},
		gauges: map[string]func() float64{}}
}

// Counter declares a counter (it shows as 0 lines only after the first Inc).
func (r *Registry) Counter(name, help string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.help[name] = help
	if r.counters[name] == nil {
		r.counters[name] = map[string]uint64{}
	}
}

// Gauge declares a gauge; f gives its value at each scrape.
func (r *Registry) Gauge(name, help string, f func() float64) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.help[name] = help
	r.gauges[name] = f
}

// Inc adds 1 to a counter. labels are pairs: key, value, key, value.
func (r *Registry) Inc(name string, labels ...string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.counters[name] == nil {
		r.counters[name] = map[string]uint64{}
	}
	r.counters[name][r.labels(labels)]++
}

// Add adds v to a counter (for example seconds). labels as for Inc.
func (r *Registry) Add(name string, v uint64, labels ...string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.counters[name] == nil {
		r.counters[name] = map[string]uint64{}
	}
	r.counters[name][r.labels(labels)] += v
}

func (r *Registry) labels(pairs []string) string {
	m := map[string]string{}
	for k, v := range r.Const {
		m[k] = v
	}
	for i := 0; i+1 < len(pairs); i += 2 {
		m[pairs[i]] = pairs[i+1]
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%s=%q", k, m[k])
	}
	if b.Len() == 0 {
		return ""
	}
	return "{" + b.String() + "}"
}

// Write writes all metrics in the Prometheus text format.
func (r *Registry) Write(w io.Writer) {
	if r == nil {
		return
	}
	r.mu.Lock()
	fs := make(map[string]func() float64, len(r.gauges))
	for n, f := range r.gauges {
		fs[n] = f
	}
	r.mu.Unlock()
	gauges := make(map[string]float64, len(fs))
	for n, f := range fs { // outside the lock: a gauge function can use other locks
		gauges[n] = f()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	seen := map[string]bool{}
	var names []string
	for n := range r.help {
		seen[n] = true
	}
	for n := range r.counters {
		seen[n] = true
	}
	for n := range seen {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if h := r.help[n]; h != "" {
			fmt.Fprintf(w, "# HELP %s %s\n", n, h)
		}
		if v, ok := gauges[n]; ok {
			fmt.Fprintf(w, "# TYPE %s gauge\n%s%s %g\n", n, n, r.labels(nil), v)
			continue
		}
		fmt.Fprintf(w, "# TYPE %s counter\n", n)
		series := make([]string, 0, len(r.counters[n]))
		for l := range r.counters[n] {
			series = append(series, l)
		}
		sort.Strings(series)
		for _, l := range series {
			fmt.Fprintf(w, "%s%s %d\n", n, l, r.counters[n][l])
		}
	}
}

// ServeHTTP serves GET /metrics.
func (r *Registry) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet || req.URL.Path != "/metrics" {
		http.NotFound(w, req)
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	r.Write(w)
}
