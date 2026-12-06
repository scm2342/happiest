package main

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

func TestCLI(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	run1 := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := run(append([]string{"--state", dir, "--project", "p"}, args...), &out); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return out.String()
	}
	run1("init", "p", "--owner", "scm")
	run1("config", "set", "first_numbers.question", "391")
	if got := run1("config", "get", "first_numbers.question"); strings.TrimSpace(got) != "391" {
		t.Fatal(got)
	}
	run1("create", "release", "--name", "0.38")
	run1("create", "task", "--title", "phone test", "--role", "human", "--release", "R-0001", "--accept", "it passes")
	run1("mark-ready", "T-0001")
	run1("update", "R-0001", "state=active")
	if got := run1("inbox"); !strings.Contains(got, "T-0001") {
		t.Fatalf("inbox:\n%s", got)
	}
	run1("complete", "T-0001", "passed on Pixel 8")
	run1("pause")
	if got := run1("config", "get", "roles.implementer.paused"); strings.TrimSpace(got) != "true" {
		t.Fatalf("pause: %q", got)
	}
	run1("resume", "implementer")
	if got := run1("config", "get", "roles.implementer.paused"); strings.TrimSpace(got) == "true" {
		t.Fatalf("resume: %q", got)
	}
	if got := run1("roadmap"); !strings.Contains(got, "R-0001 0.38 [active]") || !strings.Contains(got, "check on the head of happiest/integration") {
		t.Fatalf("roadmap:\n%s", got)
	}
	if got := run1("list", "--state", "done"); !strings.Contains(got, "T-0001") {
		t.Fatalf("list:\n%s", got)
	}
	if got := run1("--json", "show", "T-0001"); !strings.Contains(got, `"result": "passed on Pixel 8"`) {
		t.Fatalf("show:\n%s", got)
	}
	var out bytes.Buffer
	if err := run([]string{"--state", dir, "--project", "p", "mark-ready", "T-0001"}, &out); err == nil {
		t.Fatal("mark-ready of a done task was accepted")
	}
	if err := run([]string{"--state", dir, "bogus"}, &out); err == nil {
		t.Fatal("a command without a project was accepted")
	}
}
