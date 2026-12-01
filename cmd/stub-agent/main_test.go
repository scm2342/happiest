package main

import (
	"strings"
	"testing"
)

func TestCommandIsTheLastLine(t *testing.T) {
	st := &state{}
	if got := run(st, "# Context from Happier\nsome text\n\necho hi\n"); got != "hi" {
		t.Fatalf("got %q", got)
	}
	if got := run(st, "echo plain"); got != "plain" {
		t.Fatalf("got %q", got)
	}
	got := run(st, "# header\nwhat is this")
	if !strings.HasPrefix(got, "ERR:unknown command what") || !strings.Contains(got, "# header") {
		t.Fatalf("got %q", got)
	}
}
