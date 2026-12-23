package funnel

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Step F5: the inbox (plan 06, "The inbox: how the user answers").

// blockedTask gives a task in blocked with one open blocking question of the implementer session i1.
func (e *env) blockedTask(title string) (string, Question) {
	e.t.Helper()
	e.ready(TaskSpec{Title: title})
	c, id := e.claim("i-" + title)
	q, _, err := e.s.Ask(c, AskSpec{Item: id, Text: "Which way for " + title + "?", Options: []string{"left", "right"},
		Guess: "left", Blocking: true})
	e.ok(err)
	e.state(id, StateBlocked)
	return id, q
}

func TestAnswerBatch(t *testing.T) {
	e := setup(t)
	inbox := e.caller(RoleInbox, "in1")
	idA, qA := e.blockedTask("a")
	idB, qB := e.blockedTask("b")
	_, qC := e.blockedTask("c")
	_, qD := e.blockedTask("d")
	res, err := e.s.AnswerBatch(inbox, []AnswerSpec{
		{ID: qA.ID, Option: 2},                            // option 2: "right"
		{ID: qB.ID, Recommended: true},                    // the guess: "left"
		{ID: qC.ID, Option: 3},                            // no option 3: refused, the others continue
		{ID: qD.ID, Option: 1, Text: "but keep it short"}, // option and a note
	})
	e.ok(err)
	if len(res) != 4 {
		t.Fatalf("results: %+v", res)
	}
	if !res[0].OK || res[0].Answer != "right" || res[0].Ready != idA {
		t.Errorf("option 2: %+v", res[0])
	}
	if !res[1].OK || res[1].Answer != "left" || res[1].Ready != idB {
		t.Errorf("recommended: %+v", res[1])
	}
	if res[2].OK || res[2].Error == "" {
		t.Errorf("option 3 of 2: %+v", res[2])
	}
	if !res[3].OK || res[3].Answer != "left" {
		t.Errorf("option with a note: %+v", res[3])
	}
	e.state(idA, StateReady)
	e.state(idB, StateReady)
	v, err := e.s.GetItem(e.human, qD.ID)
	e.ok(err)
	if q := v.(Question); q.Answer != "left" || q.Note != "but keep it short" || q.AnsweredBy != "in1" {
		t.Errorf("stored answer: %+v", q)
	}
	v, err = e.s.GetItem(e.human, qC.ID)
	e.ok(err)
	if q := v.(Question); q.State != QOpen {
		t.Errorf("the refused answer changed the question: %+v", q)
	}
}

func TestAnswerBatchAgainstTheGuessAndProposals(t *testing.T) {
	e := setup(t)
	inbox := e.caller(RoleInbox, "in1")
	e.ready(TaskSpec{Title: "x"})
	c, id := e.claim("i1")
	q, _, err := e.s.Ask(c, AskSpec{Item: id, Text: "?", Options: []string{"a", "b"}, Guess: "a"})
	e.ok(err)
	_, err = e.s.Submit(c, id, "happiest/"+id, "abcdef1234", "ok")
	e.ok(err)
	res, err := e.s.AnswerBatch(inbox, []AnswerSpec{{ID: q.ID, Option: 2}})
	e.ok(err)
	if !res[0].OK || res[0].Flagged != id {
		t.Fatalf("against the guess: %+v", res[0])
	}
	// A proposal: option 1 is accept.
	rel, err := e.s.CreateRelease(e.human, ReleaseSpec{Name: "0.1", Order: 1, Target: "main"})
	e.ok(err)
	pid, err := e.s.UpdateItem(e.caller(RoleSpec, "sp1"), rel.ID, map[string]string{"order": "5"})
	e.ok(err)
	res, err = e.s.AnswerBatch(inbox, []AnswerSpec{{ID: pid, Option: 1}})
	e.ok(err)
	if !res[0].OK || res[0].Answer != "accept" {
		t.Fatalf("proposal: %+v", res[0])
	}
	if r := e.release(rel.ID); r.Order != 5 {
		t.Fatalf("the accepted proposal is not applied: %+v", r)
	}
}

// Accept of F5: the answer to the last open blocking question puts its task to ready in one second.
func TestLastBlockingAnswerIsReadyAtOnce(t *testing.T) {
	e := setup(t)
	e.ready(TaskSpec{Title: "x"})
	c, id := e.claim("i1")
	// A question that does not block, then a blocking question that parks the task.
	var qs []Question
	for i, blocking := range []bool{false, true} {
		q, _, err := e.s.Ask(c, AskSpec{Item: id, Text: fmt.Sprintf("q%d?", i), Options: []string{"a", "b"}, Guess: "a",
			Blocking: blocking})
		e.ok(err)
		qs = append(qs, q)
	}
	res, err := e.s.AnswerBatch(e.human, []AnswerSpec{{ID: qs[0].ID, Recommended: true}})
	e.ok(err)
	if res[0].Ready != "" {
		t.Fatalf("ready with the blocking question open: %+v", res[0])
	}
	e.state(id, StateBlocked)
	start := time.Now()
	res, err = e.s.AnswerBatch(e.human, []AnswerSpec{{ID: qs[1].ID, Recommended: true}})
	e.ok(err)
	if res[0].Ready != id {
		t.Fatalf("not ready: %+v", res[0])
	}
	e.state(id, StateReady)
	if d := time.Since(start); d > time.Second {
		t.Fatalf("the answer took %s", d)
	}
}

// 35 answers (Magrathea, 2026-12-05) in one tool call. The time of the user is not in this test; the service must not
// add to it.
func TestThirtyFiveAnswersInOneCall(t *testing.T) {
	e := setup(t)
	var answers []map[string]any
	for i := range 35 {
		q, _, err := e.s.Ask(e.caller(RoleImplementer, "i1"), AskSpec{Text: fmt.Sprintf("q%d?", i),
			Options: []string{"a", "b"}, Guess: "a"})
		e.ok(err)
		answers = append(answers, map[string]any{"id": q.ID, "recommended": true})
	}
	raw, _ := json.Marshal(map[string]any{"answers": answers})
	start := time.Now()
	v, err := e.s.Dispatch(e.caller(RoleInbox, "in1"), OpAnswer, raw)
	e.ok(err)
	d := time.Since(start)
	out := v.(Answered)
	if len(out.Results) != 35 {
		t.Fatalf("results: %d", len(out.Results))
	}
	for _, r := range out.Results {
		if !r.OK {
			t.Fatalf("not recorded: %+v", r)
		}
	}
	t.Logf("35 answers in one call: %s", d)
	if d > 10*time.Second {
		t.Fatalf("35 answers took %s", d)
	}
	in, err := e.s.Inbox(e.human, 0)
	e.ok(err)
	if in.Open != 0 || len(in.Questions) != 0 {
		t.Fatalf("open questions after the batch: %+v", in)
	}
}

// The single form of answer stays (the terminal, older briefs).
func TestAnswerSingleFormThroughDispatch(t *testing.T) {
	e := setup(t)
	id, q := e.blockedTask("a")
	v, err := e.s.Dispatch(e.caller(RoleInbox, "in1"), OpAnswer, json.RawMessage(`{"id":"`+q.ID+`","option":2}`))
	e.ok(err)
	if out := v.(Answered); len(out.Results) != 1 || out.Results[0].Answer != "right" || out.Results[0].Ready != id {
		t.Fatalf("single answer: %+v", v)
	}
	_, err = e.s.Dispatch(e.caller(RoleInbox, "in1"), OpAnswer, json.RawMessage(`{}`))
	e.refused(err)
}

func TestInboxForTheInboxSession(t *testing.T) {
	e := setup(t)
	inbox := e.caller(RoleInbox, "in1")
	e.ready(TaskSpec{Title: "plain"})
	c, plain := e.claim("i0")
	_, _, err := e.s.Ask(c, AskSpec{Item: plain, Text: "plain?", Options: []string{"a", "b"}, Guess: "a"})
	e.ok(err)
	blocked, _ := e.blockedTask("urgent")
	names := map[string]bool{}
	for _, tool := range ToolsFor(RoleInbox) {
		names[tool.Name] = true
	}
	if !names[OpInbox] || !names[OpRoadmap] {
		t.Fatalf("tools of the inbox: %v", names)
	}
	for _, role := range []string{RoleImplementer, RoleVerifier, RoleSpec} {
		for _, tool := range ToolsFor(role) {
			if tool.Name == OpInbox || tool.Name == OpRoadmap {
				t.Errorf("%s sees %s", role, tool.Name)
			}
		}
		if _, err := e.s.Dispatch(e.caller(role, "w1"), OpInbox, nil); !errors.Is(err, ErrRefused) {
			t.Errorf("%s may call inbox: %v", role, err)
		}
	}
	v, err := e.s.Dispatch(inbox, OpInbox, json.RawMessage(`{"limit":1}`))
	e.ok(err)
	in := v.(Inbox)
	// Blocking questions first; the limit cuts the list, Open counts all.
	if len(in.Questions) != 1 || !in.Questions[0].Blocking || in.Open != 2 || in.More != 1 {
		t.Fatalf("inbox with limit 1: %+v", in)
	}
	if in.Titles[blocked] != "urgent" {
		t.Fatalf("titles: %+v", in.Titles)
	}
	_, err = e.s.Dispatch(inbox, OpRoadmap, nil)
	e.ok(err)
}

func TestHookStartOfTheInboxCountsTheItems(t *testing.T) {
	e := setup(t)
	e.blockedTask("a")
	out, err := e.s.HookStart(e.caller(RoleInbox, "in1"))
	e.ok(err)
	if !strings.Contains(out, "1 open question (1 blocking)") || !strings.Contains(out, "call inbox") {
		t.Fatalf("SessionStart of the inbox: %q", out)
	}
	e2 := setup(t)
	out, err = e2.s.HookStart(e2.caller(RoleInbox, "in1"))
	e2.ok(err)
	if !strings.Contains(out, "nothing open") {
		t.Fatalf("SessionStart of an empty inbox: %q", out)
	}
}

// The tool inbox gives one question at a time, or the questions that a message names: with ids a new question is
// not hidden behind the older ones. The brief and the hint tell the session to show buttons.
func TestInboxOneQuestionAndButtons(t *testing.T) {
	e := setup(t)
	id := e.ready(TaskSpec{Title: "one"})
	c, _ := e.claim("i1")
	var ids []string
	for i := 0; i < 6; i++ {
		q, _, err := e.s.Ask(c, AskSpec{Item: id, Text: fmt.Sprintf("question %d?", i), Options: []string{"a", "b"},
			Guess: "a"})
		e.ok(err)
		ids = append(ids, q.ID)
		e.clk.advance(time.Second)
	}
	in := e.caller(RoleInbox, "in1")
	v, err := e.s.Dispatch(in, OpInbox, json.RawMessage(`{"limit":1}`))
	e.ok(err)
	got := v.(Inbox)
	if len(got.Questions) != 1 || got.Questions[0].ID != ids[0] || got.Open != 6 || got.More != 5 ||
		!strings.Contains(got.Hint, "<options>") {
		t.Fatalf("limit 1: %+v", got)
	}
	v, err = e.s.Dispatch(in, OpInbox, json.RawMessage(`{"ids":["`+ids[5]+`"]}`))
	e.ok(err)
	if got := v.(Inbox); len(got.Questions) != 1 || got.Questions[0].ID != ids[5] || got.Titles[id] != "one" {
		t.Fatalf("ids: %+v", got)
	}
	v, err = e.s.Dispatch(in, OpInbox, json.RawMessage(`{"blocking":true}`))
	e.ok(err)
	if got := v.(Inbox); len(got.Questions) != 0 {
		t.Fatalf("blocking: %+v", got.Questions)
	}
	// The terminal gets no hint.
	if out, err := e.s.Inbox(e.human, 0); err != nil || out.Hint != "" || len(out.Questions) != 6 {
		t.Fatalf("the terminal: %+v %v", out, err)
	}
	brief := DefaultBriefs[RoleInbox]
	for _, w := range []string{"<options>", "<option>label</option>", "one question in a message", "limit 1",
		"never ask the user to type a number", "Yes, all as recommended"} {
		if !strings.Contains(brief, w) {
			t.Errorf("the brief of the inbox does not have %q", w)
		}
	}
	for _, w := range []string{"limit 5", "all ok\" or", "1: 2, 2: ok"} {
		if strings.Contains(brief, w) {
			t.Errorf("the brief of the inbox still has %q", w)
		}
	}
}
