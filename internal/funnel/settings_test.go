package funnel

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

func (e *env) call(c Caller, tool, args string) (any, error) {
	e.t.Helper()
	return e.s.Dispatch(c, tool, json.RawMessage(args))
}

// Question 114: the session of the user sees the settings and changes the keys that weaken no control.
func TestSettings(t *testing.T) {
	e := setup(t)
	in := e.caller(RoleInbox, "in1")
	v, err := e.call(in, OpSettings, `{}`)
	e.ok(err)
	shown := map[string]string{}
	for _, x := range append(v.(SettingsAnswer).Settings, v.(SettingsAnswer).Terminal...) {
		shown[x.Key] = string(x.Value)
	}
	for k, w := range map[string]string{"release_auto": "false", "progress_report": `"5m"`, "archive_sessions": `"10m"`,
		"roles.implementer.max_sessions": "1", "finding_severity_first": `"off"`, "release_push": "false"} {
		if shown[k] != w {
			t.Errorf("%s is %s, want %s", k, shown[k], w)
		}
	}
	// A value as text, as another JSON value, and the default.
	for _, c := range [][3]string{
		{"release_auto", `"true"`, "true"}, {"release_auto", `false`, "false"},
		{"roles.implementer.max_sessions", `"3"`, "3"}, {"roles.implementer.max_sessions", `2`, "2"},
		{"roles.implementer.max_sessions", `"default"`, "1"},
		{"progress_report", `"off"`, `"off"`}, {"progress_report", `"default"`, `"5m"`},
		{"archive_sessions", `"1h"`, `"1h"`}, {"leases.idle", `"3h"`, `"3h"`}, {"leases.idle", `"default"`, `"2h"`},
		{"finding_severity_first", `"high"`, `"high"`}, {"finding_severity_first", `"off"`, `"off"`},
	} {
		v, err := e.call(in, OpSettings, `{"key":"`+c[0]+`","value":`+c[1]+`}`)
		e.ok(err)
		if got := string(v.(SettingsAnswer).Settings[0].Value); got != c[2] {
			t.Errorf("%s = %s gives %s, want %s", c[0], c[1], got, c[2])
		}
	}
	_, err = e.call(in, OpSettings, `{"key":"release_templates","value":[{"title":"Slides","role":"implementer","when":"active","last":true}]}`)
	e.ok(err)
	if got, _ := e.s.ConfigGet(e.human, "release_templates"); !strings.Contains(got, "Slides") {
		t.Fatalf("templates: %s", got)
	}
	// Bad values, and the keys of the terminal and of the other tools.
	before, err := e.s.ConfigGet(e.human, "")
	e.ok(err)
	for args, why := range map[string]string{
		`{"key":"roles.implementer.max_sessions","value":"0"}`:          "from 1 to 10",
		`{"key":"roles.implementer.max_sessions","value":"99"}`:         "from 1 to 10",
		`{"key":"roles.implementer.max_sessions","value":null}`:         "",
		`{"key":"release_auto","value":"yes"}`:                          "true or false",
		`{"key":"progress_report","value":"5"}`:                         "or off",
		`{"key":"progress_report","value":"10s"}`:                       "1m",
		`{"key":"leases.idle","value":"off"}`:                           "is not a time",
		`{"key":"release_templates","value":"x"}`:                       "release_templates",
		`{"key":"release_push","value":"true"}`:                         "in the terminal",
		`{"key":"checks","value":{}}`:                                   "in the terminal",
		`{"key":"checks.submit","value":[]}`:                            "in the terminal",
		`{"key":"roles","value":{}}`:                                    "in the terminal",
		`{"key":"roles.implementer","value":{"max_sessions":2}}`:        "in the terminal",
		`{"key":"roles.implementer.permission_mode","value":"default"}`: "in the terminal",
		`{"key":"roles.implementer.credential","value":"api-key"}`:      "in the terminal",
		`{"key":"roles.implementer.model","value":"opus"}`:              "set_model",
		`{"key":"push.idle","value":"off"}`:                             "set_push",
		`{"key":"budget.5h","value":"80"}`:                              OpSetBudget,
		`{"key":"nonsense","value":"1"}`:                                "no setting",
	} {
		v, err := e.call(in, OpSettings, args)
		if why == "" { // null is no value: the tool only shows
			e.ok(err)
			if string(v.(SettingsAnswer).Settings[0].Value) != "1" {
				t.Errorf("%s: %+v", args, v)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v, want %q", args, err, why)
		}
	}
	if after, _ := e.s.ConfigGet(e.human, ""); after != before {
		t.Fatalf("a refused change changed the configuration:\n%s", after)
	}
	for _, r := range WorkerRoles {
		_, err := e.call(e.caller(r, "w-"+r), OpSettings, `{}`)
		e.refused(err)
	}
	if err := e.s.ConfigSet(e.human, "progress_report", "soon"); err == nil {
		t.Fatal("the terminal set a bad progress_report")
	}
}

// Question 116: a ready or queued task goes back to draft.
func TestATaskGoesBackToDraft(t *testing.T) {
	e := setup(t)
	in := e.caller(RoleInbox, "in1")
	draft := func(id string) error {
		_, err := e.s.UpdateItem(in, id, map[string]string{"state": "draft"})
		return err
	}
	id := e.ready(TaskSpec{Title: "x"})
	_, err := e.s.UpdateItem(in, id, map[string]string{"state": "ready"})
	e.refused(err)
	e.ok(draft(id))
	e.state(id, StateDraft)
	if a, err := e.s.NextItem(e.caller(RoleImplementer, "i0")); err != nil || a != nil {
		t.Fatalf("next_item gave a draft: %v %v", a, err)
	}
	queued, err := e.s.CreateTask(in, TaskSpec{Title: "q", Role: RoleImplementer, Acceptance: []string{"x"}, DependsOn: []string{id}})
	e.ok(err)
	_, err = e.s.Mark(in, queued.ID, nil)
	e.ok(err)
	e.ok(draft(queued.ID))
	if e.task(queued.ID).Queued {
		t.Fatal("still queued")
	}
	e.ok(e.s.MarkReady(in, id, nil))
	_, got := e.claim("i1")
	if got != id {
		t.Fatalf("claimed %s", got)
	}
	e.refused(draft(id))
	blocked, _ := e.blockedTask("b")
	if err := draft(blocked); err == nil || !strings.Contains(err.Error(), "park true") {
		t.Fatalf("blocked: %v", err)
	}
	r := e.completeRelease("1", relCommit, "none")
	e.refused(draft(r.ReleaseTask))
}

// Question 116: "park until …" was an answer that made the task ready again at once.
func TestAnAnswerParksTheTask(t *testing.T) {
	e := setup(t)
	in := e.caller(RoleInbox, "in1")
	id, q := e.blockedTask("a")
	v, err := e.call(in, OpAnswer, `{"answers":[{"id":"`+q.ID+`","option":2,"park":true}]}`)
	e.ok(err)
	if r := v.(Answered).Results[0]; !r.OK || r.Parked != id || r.Ready != "" || r.Answer != "right" {
		t.Fatalf("%+v", r)
	}
	e.state(id, StateDraft)
	e.ok(e.s.MarkReady(in, id, nil))
	// The session that knows the task gets it, with the answer.
	a, err := e.s.NextItem(e.caller(RoleImplementer, "i-a"))
	e.ok(err)
	if a == nil || a.Task.ID != id || len(a.Answers) != 1 {
		t.Fatalf("%+v", a)
	}
	// A question about a task that a session works on: the answer is refused as a whole.
	c := e.caller(RoleImplementer, "i-a")
	_, err = e.s.Heartbeat(c, id, "")
	e.ok(err)
	open, _, err := e.s.Ask(c, AskSpec{Item: id, Text: "?", Options: []string{"a", "b"}, Guess: "a"})
	e.ok(err)
	res, err := e.s.AnswerBatch(in, []AnswerSpec{{ID: open.ID, Option: 2, Park: true}})
	e.ok(err)
	if res[0].OK {
		t.Fatalf("%+v", res[0])
	}
	item, err := e.s.GetItem(in, open.ID)
	e.ok(err)
	if item.(Question).State != QOpen {
		t.Fatalf("%+v", item)
	}
}

// Question 116: the answers say when a change has no effect now.
func TestNotesAboutHeldAndRunningTasks(t *testing.T) {
	e := setup(t)
	in := e.caller(RoleInbox, "in1")
	r := e.planned("later")
	task, err := e.s.CreateTask(in, TaskSpec{Title: "x", Role: RoleImplementer, Release: r, Acceptance: []string{"x"}})
	e.ok(err)
	m, err := e.s.Mark(in, task.ID, nil)
	e.ok(err)
	if !m.OK || !strings.Contains(m.Note, r+" (later) is planned") || strings.Contains(m.Note, "Auto mode") {
		t.Fatalf("%+v", m)
	}
	run := e.ready(TaskSpec{Title: "run"})
	e.claim("i1")
	v, err := e.call(in, OpUpdateItem, `{"id":"`+run+`","fields":{"depends_on":"`+task.ID+`"}}`)
	e.ok(err)
	if u := v.(Updated); !u.OK || !strings.Contains(u.Note, "does not stop") {
		t.Fatalf("%+v", u)
	}
	v, err = e.call(in, OpUpdateItem, `{"id":"`+run+`","fields":{"priority":"3"}}`)
	e.ok(err)
	if u := v.(Updated); u.Note != "" {
		t.Fatalf("%+v", u)
	}
}

func TestProgress(t *testing.T) {
	e := setup(t)
	in := e.caller(RoleInbox, "in1")
	r := e.completeRelease("1", relCommit, "none")
	e.clk.advance(2 * time.Hour)
	run := e.ready(TaskSpec{Title: "run"})
	next := e.ready(TaskSpec{Title: "next"})
	c, _ := e.claim("i1")
	_, err := e.s.Heartbeat(c, run, "tests pass")
	e.ok(err)
	e.clk.advance(7 * time.Minute)
	v, err := e.call(in, OpProgress, `{}`)
	e.ok(err)
	p := v.(ProgressView)
	if len(p.Done) != 0 || len(p.Running) != 1 || p.Running[0].ID != run || p.Running[0].Minutes != 7 ||
		!strings.Contains(p.Running[0].Note, "tests pass") || len(p.Next) != 1 || p.Next[0].ID != next ||
		!slices.Equal(p.Human, []string{r.ReleaseTask}) || len(p.Releases) != 1 || p.Releases[0].State != RelComplete {
		t.Fatalf("%+v", p)
	}
	v, err = e.call(in, OpProgress, `{"minutes":180}`)
	e.ok(err)
	if len(v.(ProgressView).Done) == 0 {
		t.Fatalf("%+v", v)
	}
	_, err = e.call(c, OpProgress, `{}`)
	e.refused(err)
}
