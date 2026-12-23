package proxy

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

const streamAnswer = `event: message_start
data: {"type":"message_start","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":12,"cache_creation_input_tokens":300,"cache_read_input_tokens":5000,"cache_creation":{"ephemeral_5m_input_tokens":100,"ephemeral_1h_input_tokens":200},"output_tokens":1}}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"the \"usage\" of a text is not counted"}}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":40}}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"input_tokens":14,"output_tokens":77}}

event: message_stop
data: {"type":"message_stop"}

`

// oneByte gives a body in reads of one byte, so that a line comes in many parts.
type oneByte struct{ r io.Reader }

func (o oneByte) Read(p []byte) (int, error) { return o.r.Read(p[:1]) }

func meter(t *testing.T, body io.Reader, stream bool) (string, Tokens, int) {
	t.Helper()
	var model string
	var got Tokens
	calls := 0
	m := &tokenMeter{ReadCloser: io.NopCloser(body), stream: stream, done: func(mo string, tk Tokens) {
		model, got = mo, tk
		calls++
	}}
	out, err := io.ReadAll(m)
	if err != nil {
		t.Fatal(err)
	}
	_ = m.Close()
	_ = out
	return model, got, calls
}

// The meter reads the usage of a stream and of a JSON answer, and it does not change the body.
func TestTokenMeter(t *testing.T) {
	want := Tokens{Input: 14, Output: 77, CacheRead: 5000, CacheWrite: 100, CacheWrite1h: 200}
	for name, body := range map[string]io.Reader{"whole": strings.NewReader(streamAnswer),
		"bytes": oneByte{strings.NewReader(streamAnswer)}} {
		if model, got, calls := meter(t, body, true); model != "claude-opus-5-5" || got != want || calls != 1 {
			t.Errorf("stream (%s): %q %+v, %d calls", name, model, got, calls)
		}
	}
	// A stream that ends early: the input of message_start counts.
	early := streamAnswer[:strings.Index(streamAnswer, "event: message_delta")]
	if _, got, _ := meter(t, strings.NewReader(early), true); got.Input != 12 || got.Output != 1 || got.CacheRead != 5000 {
		t.Errorf("an early end: %+v", got)
	}
	// A line that is too long is not read; the next lines are.
	long := "data: " + strings.Repeat("x", meterLine+10) + "\n" + streamAnswer
	if _, got, _ := meter(t, strings.NewReader(long), true); got != want {
		t.Errorf("after a long line: %+v", got)
	}
	js := `{"id":"m2","model":"claude-haiku-5-5","content":[],"usage":{"input_tokens":3,"output_tokens":9,` +
		`"cache_creation_input_tokens":20,"cache_read_input_tokens":0}}`
	if model, got, _ := meter(t, strings.NewReader(js), false); model != "claude-haiku-5-5" ||
		got != (Tokens{Input: 3, Output: 9, CacheWrite: 20}) {
		t.Errorf("JSON: %q %+v", model, got)
	}
	if _, _, calls := meter(t, strings.NewReader(`{"type":"error"}`), false); calls != 0 {
		t.Errorf("an answer without a usage: %d calls", calls)
	}
	// The body is the same.
	m := &tokenMeter{ReadCloser: io.NopCloser(oneByte{strings.NewReader(streamAnswer)}), stream: true}
	if b, _ := io.ReadAll(m); string(b) != streamAnswer {
		t.Error("the meter changed the body")
	}
}

// The proxy counts the tokens of the answers to /v1/messages, also when the upstream packs the answer.
func TestModelTokens(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			_, _ = io.WriteString(w, `{"input_tokens":5}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			w.Header().Set("Content-Encoding", "gzip")
			z := gzip.NewWriter(w)
			_, _ = io.WriteString(z, streamAnswer)
			_ = z.Close()
			return
		}
		_, _ = io.WriteString(w, streamAnswer)
	}))
	defer upstream.Close()
	reg, sock := startRegistry(t)
	a, err := Register(sock, Registration{Key: "ka", Pod: "pa"})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	u, _ := url.Parse(upstream.URL)
	var mu sync.Mutex
	var got []Tokens
	var pods []string
	m := &Model{Registry: reg, Upstream: u, Paths: DefaultModelPaths, Log: quiet(),
		OnTokens: func(e *Entry, model string, tk Tokens) {
			mu.Lock()
			defer mu.Unlock()
			got, pods = append(got, tk), append(pods, e.Pod+" "+model)
		}}
	m.SetClaudeToken("tok")
	front := httptest.NewServer(Handler(reg, m, quiet()))
	defer front.Close()
	for _, enc := range []string{"", "gzip, br"} {
		code, body := post(t, front.URL+"/model/v1/messages", a.Token, map[string]string{"Accept-Encoding": enc})
		if code != 200 || body != streamAnswer {
			t.Fatalf("Accept-Encoding %q: %d %q", enc, code, body)
		}
	}
	post(t, front.URL+"/model/v1/messages/count_tokens", a.Token, nil)
	mu.Lock()
	defer mu.Unlock()
	want := Tokens{Input: 14, Output: 77, CacheRead: 5000, CacheWrite: 100, CacheWrite1h: 200}
	if len(got) != 2 || got[0] != want || got[1] != want || pods[0] != "pa claude-opus-5-5" {
		t.Fatalf("OnTokens: %+v %v", got, pods)
	}
}
