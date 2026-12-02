package metrics

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWrite(t *testing.T) {
	r := New(map[string]string{"user": "sven"})
	r.Counter("happiest_model_requests_total", "Model requests.")
	r.Gauge("happiest_sessions", "Registered sessions.", func() float64 { return 2 })
	r.Inc("happiest_model_requests_total", "status", "200")
	r.Inc("happiest_model_requests_total", "status", "200")
	r.Inc("happiest_model_requests_total", "status", "refused")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	out := rec.Body.String()
	for _, want := range []string{
		"# TYPE happiest_model_requests_total counter\n",
		`happiest_model_requests_total{status="200",user="sven"} 2` + "\n",
		`happiest_model_requests_total{status="refused",user="sven"} 1` + "\n",
		"# TYPE happiest_sessions gauge\n" + `happiest_sessions{user="sven"} 2` + "\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}

func TestNilRegistry(t *testing.T) {
	var r *Registry
	r.Counter("x", "x")
	r.Gauge("y", "y", func() float64 { return 1 })
	r.Inc("x", "a", "b")
	r.Write(nil)
}

func TestLabelValuesAreQuoted(t *testing.T) {
	r := New(nil)
	r.Inc("c", "path", `a"b`)
	var b strings.Builder
	r.Write(&b)
	if !strings.Contains(b.String(), `c{path="a\"b"} 1`) {
		t.Fatal(b.String())
	}
}
