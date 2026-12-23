package main

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"

	"github.com/scm2342/happiest/internal/funnel"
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
	if got := run1("pause", "--now", "implementer"); !strings.Contains(got, "implementer  stopped") ||
		!strings.Contains(got, "verifier     paused") {
		t.Fatalf("pause --now implementer: %q", got)
	}
	if got := run1("config", "get", "roles.implementer.stopped"); strings.TrimSpace(got) != "true" {
		t.Fatalf("pause --now: stopped is %q", got)
	}
	if got := run1("pause", "--show"); !strings.Contains(got, "implementer  stopped") {
		t.Fatalf("pause --show: %q", got)
	}
	if got := run1("resume"); !strings.Contains(got, "implementer  runs") {
		t.Fatalf("resume: %q", got)
	}
	if got := run1("budget"); !strings.Contains(got, "5h   no budget") || !strings.Contains(got, "usage not known") {
		t.Fatalf("budget: %q", got)
	}
	if got := run1("budget", "5h", "80%"); !strings.Contains(got, "5h   budget 80 %") {
		t.Fatalf("budget 5h 80%%: %q", got)
	}
	if got := run1("budget", "5h", "off"); !strings.Contains(got, "5h   no budget") {
		t.Fatalf("budget 5h off: %q", got)
	}
	if got := run1("budget", "cost", "+2.5"); !strings.Contains(got, "cost budget $2.50, spent $0.00, left $2.50") {
		t.Fatalf("budget cost +2.5: %q", got)
	}
	if got := run1("budget", "cost", "$10"); !strings.Contains(got, "cost budget $10.00") {
		t.Fatalf("budget cost $10: %q", got)
	}
	if got := run1("budget", "cost", "off"); !strings.Contains(got, "cost no budget, spent $0.00") {
		t.Fatalf("budget cost off: %q", got)
	}
	if got := run1("budget", "tasks"); !strings.Contains(got, "cost no budget") {
		t.Fatalf("budget tasks: %q", got)
	}
	if got := run1("sessions"); strings.TrimSpace(got) != "" {
		t.Fatalf("sessions of a new project: %q", got)
	}
	if got := run1("push"); !strings.Contains(got, "idle       both") || !strings.Contains(got, "task_done  off") {
		t.Fatalf("push:\n%s", got)
	}
	if got := run1("push", "task_done", "notify"); !strings.Contains(got, "task_done  notify") {
		t.Fatalf("push task_done notify:\n%s", got)
	}
	if got := run1("config", "get", "push.task_done"); strings.TrimSpace(got) != `"notify"` {
		t.Fatalf("the mode in the configuration: %q", got)
	}
	if got := run1("model", "all", "opus"); strings.Count(got, "opus") < 4 {
		t.Fatalf("model all opus:\n%s", got)
	}
	if got := run1("model", "verifier", "default"); !strings.Contains(got, "verifier     default") ||
		!strings.Contains(got, "implementer  opus") {
		t.Fatalf("model verifier default:\n%s", got)
	}
	if got := run1("config", "get", "roles.implementer.model"); strings.TrimSpace(got) != `"opus"` {
		t.Fatalf("the model in the configuration: %q", got)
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

// Step F5: the terminal answers a batch: ID TEXT pairs, #N is option N, # is the recommendation.
func TestCLIAnswerBatch(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	run1 := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := run(append([]string{"--state", dir, "--project", "p"}, args...), &out); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out.String())
		}
		return out.String()
	}
	run1("init", "p", "--owner", "scm")
	svc := funnel.New(dir, nil)
	impl := funnel.Caller{User: "scm", Session: "i1", Role: funnel.RoleImplementer, Project: "p"}
	var ids []string
	for _, text := range []string{"Which colour?", "Which size?", "Which name?"} {
		q, _, err := svc.Ask(impl, funnel.AskSpec{Text: text, Options: []string{"red", "blue"}, Guess: "red"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, q.ID)
	}
	got := run1("inbox", "--limit", "2")
	for _, want := range []string{"1) red *", "2) blue", "1 more question"} {
		if !strings.Contains(got, want) {
			t.Fatalf("inbox --limit 2 has no %q:\n%s", want, got)
		}
	}
	got = run1("answer", ids[0], "#2", ids[1], "#", ids[2], "Bob")
	for _, want := range []string{ids[0] + ": blue", ids[1] + ": red", ids[2] + ": Bob"} {
		if !strings.Contains(got, want) {
			t.Fatalf("answer has no %q:\n%s", want, got)
		}
	}
	if got := run1("inbox"); !strings.Contains(got, "nothing for you") {
		t.Fatalf("inbox after the batch:\n%s", got)
	}
	var out bytes.Buffer
	if err := run([]string{"--state", dir, "--project", "p", "answer", ids[0]}, &out); err == nil {
		t.Fatal("answer without a text was accepted")
	}
}
