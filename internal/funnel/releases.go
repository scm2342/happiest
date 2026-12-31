package funnel

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// activate makes a release active: only one release for each target branch (question 71). A complete release that
// waits for the user does not count (question 108). The first activation makes the template tasks "before the tag".
func (t *tx) activate(r *Release) error {
	if r.State != RelPlanned {
		return refused("%s is %s, not planned", r.ID, r.State)
	}
	for _, o := range t.st.releases {
		if o.ID != r.ID && o.Target == r.Target && o.State == RelActive {
			return refused("%s on %s is %s: only one active release for each target branch", o.ID, o.Target, o.State)
		}
	}
	r.State = RelActive
	if !r.Templates {
		r.Templates = true
		if err := t.templates(r, "active", r.ID, false); err != nil {
			return err
		}
	}
	return t.save(r)
}

func (t *tx) templates(r *Release, when, release string, afterTag bool) error {
	for _, tpl := range t.cfg().ReleaseTemplates {
		if tpl.When != when {
			continue
		}
		acc := tpl.Acceptance
		if len(acc) == 0 {
			acc = []string{tpl.Title}
		}
		task, err := t.newTask(TaskSpec{Title: fmt.Sprintf("%s (release %s)", tpl.Title, r.Name), Role: tpl.Role,
			Release: release, Acceptance: acc}, StateReady)
		if err != nil {
			return err
		}
		if afterTag || tpl.Last {
			task.AfterTag, task.Last = afterTag, tpl.Last
			if err := t.save(task); err != nil {
				return err
			}
		}
	}
	return nil
}

// counted are the tasks of a release that count for the Definition of Done: not the release task, not a check. The
// template tasks after the tag of the previous release count (question 75).
func (t *tx) counted(r *Release) []*Task {
	var out []*Task
	for _, id := range sortedKeys(t.st.tasks) {
		task := t.st.tasks[id]
		if task.Release == r.ID && task.Kind != KindRelease && task.Kind != KindCheck {
			out = append(out, task)
		}
	}
	return out
}

// done reports each point of the Definition of Done of a release (plan 06): the open points, and if a check task is
// the only missing point.
func (t *tx) doneProblems(r *Release) (problems []string, needCheck bool) {
	allDone := true
	for _, task := range t.counted(r) {
		if task.State != StateDone && task.State != StateCancelled {
			allDone = false
			p := task.ID + " is " + task.State
			if w := t.withWaits(task).WaitsFor; len(w) > 0 {
				p += " and waits for " + strings.Join(w, ", ")
			}
			problems = append(problems, p)
		}
		if qs := t.openBlocking(task.ID); len(qs) > 0 {
			problems = append(problems, task.ID+" has open blocking questions")
		}
	}
	if qs := t.openBlocking(r.ID); len(qs) > 0 {
		problems = append(problems, "the release has open blocking questions")
	}
	if !checkValid(r) {
		if r.LastIntegration == "" {
			// A release that integrated no code: the check is for the head of the target branch (question 74).
			problems = append(problems, "no passed integration check on the head of "+r.Target)
		} else {
			problems = append(problems, "no passed integration check on "+r.LastIntegration)
		}
		needCheck = allDone && len(problems) == 1
	}
	return problems, needCheck
}

// checkValid says if a passed check is valid for the release: on the commit of the last integration, or, without an
// integration, on the head of the target branch that the verifier reported.
func checkValid(r *Release) bool {
	if r.LastIntegration == "" {
		return r.CheckPassed != ""
	}
	return r.CheckPassed == r.LastIntegration
}

// releaseCommit is the commit of the release task.
func releaseCommit(r *Release) string {
	if r.LastIntegration != "" {
		return r.LastIntegration
	}
	return r.CheckPassed
}

// evalReleases runs after each operation: an active release becomes complete when its Definition of Done passes (the
// service makes the release task), or gets its check task; a complete release goes back to active when a point
// is not true any more (the service cancels the open release task).
func (t *tx) evalReleases() error {
	for _, id := range sortedKeys(t.st.releases) {
		r := t.st.releases[id]
		if r.State != RelActive && r.State != RelComplete {
			continue
		}
		problems, needCheck := t.doneProblems(r)
		switch {
		case r.State == RelActive && len(problems) == 0:
			task, err := t.newTask(TaskSpec{Title: "Release " + r.Name, Kind: KindRelease, Role: RoleHuman,
				Release: r.ID, Acceptance: []string{
					fmt.Sprintf("Put commit %s onto %s, make the tag and the signature, and push", releaseCommit(r),
						r.ReleaseBranch),
					"Run the own check before the push: the commit ID and the check result are reports of sessions"},
				Body: releaseText(r, t.cfg().Project)}, StateReady)
			if err != nil {
				return err
			}
			r.State, r.ReleaseTask = RelComplete, task.ID
			if err := t.save(r); err != nil {
				return err
			}
		case r.State == RelActive && needCheck && !t.hasOpenCheck(r):
			if err := t.cancelStaleChecks(r); err != nil {
				return err
			}
			on := r.LastIntegration
			if on == "" {
				on = "the head of " + r.Target + " (report its commit)"
			}
			check, err := t.newTask(TaskSpec{Title: fmt.Sprintf("Integration check of release %s", r.Name),
				Kind: KindCheck, Role: RoleVerifier, Release: r.ID, Target: r.Target,
				Acceptance: []string{"The integration checks of the project pass on " + on}},
				StateReady)
			if err != nil {
				return err
			}
			check.CheckCommit = r.LastIntegration
			if err := t.save(check); err != nil {
				return err
			}
		case r.State == RelComplete && len(problems) > 0:
			r.State = RelActive
			if rt, ok := t.st.tasks[r.ReleaseTask]; ok && rt.State == StateReady {
				if err := t.cancel(rt, "the release is active again: "+problems[0]); err != nil {
					return err
				}
			}
			r.ReleaseTask, r.Grant = "", nil
			if err := t.save(r); err != nil {
				return err
			}
		}
	}
	return t.autoActivate()
}

// NextRelease is a planned release that waits for its activation.
type NextRelease struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// nextOn gives the first planned release of a target branch, by the order of the releases, that has an open task. Nil
// when a release on the target is active. An empty release is not work: it is not next.
func nextOn(st *store, target string) *Release {
	var next *Release
	for _, id := range sortedKeys(st.releases) {
		r := st.releases[id]
		if r.Target != target {
			continue
		}
		if r.State == RelActive {
			return nil
		}
		if r.State != RelPlanned || (next != nil && next.Order <= r.Order) {
			continue
		}
		for _, task := range st.tasks {
			if task.Release == r.ID && task.State != StateDone && task.State != StateCancelled {
				next = r
				break
			}
		}
	}
	return next
}

// nextRelease gives the release that the user can activate next, over all target branches, or nil.
func nextRelease(st *store) *NextRelease {
	var out *Release
	for _, id := range sortedKeys(st.releases) {
		if r := nextOn(st, st.releases[id].Target); r != nil && (out == nil || r.Order < out.Order) {
			out = r
		}
	}
	if out == nil {
		return nil
	}
	return &NextRelease{ID: out.ID, Name: out.Name}
}

// autoActivate activates the next release of a target branch after a complete one, when the project wants it
// (release_auto, question 111). The user starts the first release. A release whose tasks are all plain drafts is still
// in planning: it waits, and no later release goes before it.
func (t *tx) autoActivate() error {
	if !t.cfg().ReleaseAuto {
		return nil
	}
	// The release that became complete last, for each target branch.
	last := map[string]*Release{}
	completeAt := func(r *Release) time.Time {
		if task, ok := t.st.tasks[r.ReleaseTask]; ok {
			return task.Created
		}
		return time.Time{}
	}
	for _, id := range sortedKeys(t.st.releases) {
		r := t.st.releases[id]
		if r.State != RelComplete && r.State != RelReleased {
			continue
		}
		if o := last[r.Target]; o == nil || !completeAt(r).Before(completeAt(o)) {
			last[r.Target] = r
		}
	}
	for _, target := range sortedKeys(last) {
		next := nextOn(t.st, target)
		if next == nil {
			continue
		}
		for _, task := range t.st.tasks {
			if task.Release == next.ID && !task.AfterTag && (task.Queued || (task.State != StateDraft &&
				task.State != StateDone && task.State != StateCancelled)) {
				next.AutoStarted, next.StartedAfter = true, last[target].ID
				if err := t.activate(next); err != nil {
					return err
				}
				break
			}
		}
	}
	return nil
}

// cancelRelease ends a planned or active release that has no open task (question 110). The check that the service made
// for it goes away too.
func (t *tx) cancelRelease(r *Release, reason string) error {
	if r.State != RelPlanned && r.State != RelActive {
		return refused("%s is %s: only a planned or active release can be cancelled", r.ID, r.State)
	}
	var open []string
	var checks []*Task
	for _, id := range sortedKeys(t.st.tasks) {
		task := t.st.tasks[id]
		switch {
		case task.Release != r.ID || task.State == StateDone || task.State == StateCancelled:
		case task.Kind == KindCheck && task.State == StateReady:
			checks = append(checks, task)
		default:
			open = append(open, id)
		}
	}
	if len(open) > 0 {
		return refused("%s has open tasks (%s): cancel them, or move them with update_item (release)", r.ID,
			strings.Join(open, ", "))
	}
	for _, task := range checks {
		if err := t.cancel(task, "the release is cancelled"); err != nil {
			return err
		}
	}
	r.State, r.CancelReason = RelCancelled, reason
	if err := t.save(r); err != nil {
		return err
	}
	return t.withdraw(r.ID)
}

func (t *tx) hasOpenCheck(r *Release) bool {
	for _, task := range t.st.tasks {
		if task.Release == r.ID && task.Kind == KindCheck && task.CheckCommit == r.LastIntegration &&
			task.State != StateDone && task.State != StateCancelled {
			return true
		}
	}
	return false
}

// cancelStaleChecks cancels the ready check tasks of an older commit.
func (t *tx) cancelStaleChecks(r *Release) error {
	for _, id := range sortedKeys(t.st.tasks) {
		task := t.st.tasks[id]
		if task.Release == r.ID && task.Kind == KindCheck && task.State == StateReady &&
			task.CheckCommit != r.LastIntegration {
			if err := t.cancel(task, "a newer integration: "+r.LastIntegration); err != nil {
				return err
			}
		}
	}
	return nil
}

// released ends a release after the user completed its release task. The template tasks "after the tag" belong to
// the next release on the same target branch, else to the backlog.
func (t *tx) released(task *Task) error {
	r, ok := t.st.releases[task.Release]
	if !ok {
		return fmt.Errorf("the release task %s has no release", task.ID)
	}
	if r.State != RelComplete || r.ReleaseTask != task.ID {
		return refused("%s is %s", r.ID, r.State)
	}
	r.State, r.Tag, r.Grant = RelReleased, task.Result, nil
	if err := t.save(r); err != nil {
		return err
	}
	next, best := "", math.MaxInt
	for _, o := range t.st.releases {
		if o.ID != r.ID && o.Target == r.Target && (o.State == RelPlanned || o.State == RelActive) && o.Order < best {
			next, best = o.ID, o.Order
		}
	}
	return t.templates(r, "released", next, true)
}
