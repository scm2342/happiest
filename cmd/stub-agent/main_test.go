package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestCommandIsTheLastLine(t *testing.T) {
	st := &state{}
	if got := run(st, "s", "# Context from Happier\nsome text\n\necho hi\n"); got != "hi" {
		t.Fatalf("got %q", got)
	}
	if got := run(st, "s", "echo plain"); got != "plain" {
		t.Fatalf("got %q", got)
	}
	got := run(st, "s", "# header\nwhat is this")
	if !strings.HasPrefix(got, "ERR:unknown command what") || !strings.Contains(got, "# header") {
		t.Fatalf("got %q", got)
	}
}

func TestPermit(t *testing.T) {
	var buf bytes.Buffer
	out = json.NewEncoder(&buf)
	lines <- []byte(`{"jsonrpc":"2.0","id":"stub-permit-req","result":{"outcome":{"outcome":"selected","optionId":"allow"}}}`)
	if got := permit("s1"); got != "PERMIT allow" {
		t.Fatalf("got %q", got)
	}
	if !strings.Contains(buf.String(), `"method":"session/request_permission"`) || !strings.Contains(buf.String(), `"sessionUpdate":"tool_call"`) {
		t.Fatalf("sent: %s", buf.String())
	}
	lines <- []byte(`{"jsonrpc":"2.0","id":"stub-permit-req","result":{"outcome":{"outcome":"cancelled"}}}`)
	if got := permit("s1"); got != "PERMIT cancelled" {
		t.Fatalf("got %q", got)
	}
	t.Setenv("STUB_AGENT_PERMIT_TIMEOUT", "50ms")
	if got := permit("s1"); got != "PERMIT timeout" {
		t.Fatalf("got %q", got)
	}
}

func TestOnPrompt(t *testing.T) {
	t.Setenv("STUB_AGENT_ON_PROMPT", "/bin/sh")
	// /bin/sh reads the prompt as its script.
	if got := run(&state{}, "sess1", `printf 'got %s' "$STUB_AGENT_SESSION"`); got != "got sess1" {
		t.Fatalf("got %q", got)
	}
}
