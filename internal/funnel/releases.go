package funnel

import (
	"fmt"
	"math"
)

// activate makes a release active: only one release for each target branch (question 71). The first activation
// makes the template tasks "before the tag".
func (t *tx) activate(r *Release) error {
	if r.State != RelPlanned {
		return refused("%s is %s, not planned", r.ID, r.State)
	}
	for _, o := range t.st.releases {
		if o.ID != r.ID && o.Target == r.Target && (o.State == RelActive || o.State == RelComplete) {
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
		if afterTag {
			task.AfterTag = true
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
			problems = append(problems, task.ID+" is "+task.State)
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
				Body: fmt.Sprintf("# Release %s\n\nCommit: %s (target branch %s)\nRelease branch: %s\n",
					r.Name, releaseCommit(r), r.Target, r.ReleaseBranch)}, StateReady)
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
			r.ReleaseTask = ""
			if err := t.save(r); err != nil {
				return err
			}
		}
	}
	return nil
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
	r.State, r.Tag = RelReleased, task.Result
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
