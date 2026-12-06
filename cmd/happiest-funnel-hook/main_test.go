package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type got struct{ path, token, body string }

func TestHook(t *testing.T) {
	seen := make(chan got, 10)
	answer := `{"decision":"block","reason":"call next_item"}`
	status := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen <- got{r.URL.Path, r.Header.Get("X-Happiest-Session"), string(b)}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	defer srv.Close()
	env := map[string]string{"HAPPIEST_PROXY_URL": srv.URL, "HAPPIEST_SESSION_TOKEN": "tok"}
	call := func(args ...string) (int, string, string) {
		var out, errb bytes.Buffer
		code := run(args, strings.NewReader(`{"hook_event_name":"Stop"}`), &out, &errb, func(k string) string { return env[k] }, time.Second)
		if code == 2 {
			t.Fatalf("exit code 2 blocks the stop: %v %q", args, errb.String())
		}
		return code, out.String(), errb.String()
	}

	code, out, _ := call("Stop")
	g := <-seen
	if code != 0 || out != answer || g.path != "/funnel/hook/Stop" || g.token != "tok" || g.body != `{"hook_event_name":"Stop"}` {
		t.Fatalf("permitted: %d %q %+v", code, out, g)
	}

	for _, c := range []struct {
		name   string
		args   []string
		answer string
		status int
		env    map[string]string
	}{
		{"no event", nil, answer, 200, env},
		{"a bad event", []string{"../x"}, answer, 200, env},
		{"HTTP 502", []string{"Stop"}, answer, 502, env},
		{"not JSON", []string{"SessionStart"}, "context as plain text", 200, env},
		{"not an object", []string{"Stop"}, `"x"`, 200, env},
		{"no token", []string{"Stop"}, answer, 200, map[string]string{"HAPPIEST_PROXY_URL": srv.URL}},
		{"no proxy", []string{"Stop"}, answer, 200, map[string]string{"HAPPIEST_PROXY_URL": "http://127.0.0.1:1", "HAPPIEST_SESSION_TOKEN": "t"}},
	} {
		answer, status, env = c.answer, c.status, c.env
		code, out, errText := call(c.args...)
		if code != 1 || out != "" || strings.Count(errText, "\n") != 1 {
			t.Errorf("%s: code %d, stdout %q, stderr %q", c.name, code, out, errText)
		}
		for len(seen) > 0 {
			<-seen
		}
	}
}

// A proxy that does not answer: the hook ends at its limit with exit code 1 (the session stops: fail open).
func TestHookTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2 * time.Second)
	}))
	defer srv.Close()
	env := map[string]string{"HAPPIEST_PROXY_URL": srv.URL, "HAPPIEST_SESSION_TOKEN": "tok"}
	var out, errb bytes.Buffer
	start := time.Now()
	code := run([]string{"Stop"}, strings.NewReader(`{}`), &out, &errb, func(k string) string { return env[k] }, 200*time.Millisecond)
	if code != 1 || time.Since(start) > 1500*time.Millisecond {
		t.Fatalf("code %d after %s: %q", code, time.Since(start), errb.String())
	}
}
