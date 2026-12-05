package funnel

import (
	"math"
	"slices"
	"sort"
)

// countHeld is the number of tasks that a session held (a claim or a review lease).
func (t *tx) countHeld(session string) int {
	n := 0
	for _, task := range t.st.tasks {
		if slices.Contains(task.Sessions, session) {
			n++
		}
	}
	return n
}

// releaseAllows says if next_item may give a task of its release: only tasks of an active release, and a task
// without a release only while no release on its target branch is active or complete (question 71).
func (t *tx) releaseAllows(task *Task) bool {
	if task.Release != "" {
		r, ok := t.st.releases[task.Release]
		return ok && r.State == RelActive
	}
	tgt := t.target(task)
	for _, r := range t.st.releases {
		if r.Target == tgt && (r.State == RelActive || r.State == RelComplete) {
			return false
		}
	}
	return true
}

// held says if a ready task is kept for the session that had it before (default 15 minutes).
func (t *tx) held(task *Task) bool {
	if task.LastSession == "" || task.LastSession == t.c.Session || !t.s.registered[task.LastSession] {
		return false
	}
	return t.now.Sub(task.ReadyAt) < t.cfg().duration(t.cfg().Leases.Hold)
}

func (t *tx) orderKey(task *Task) (int, int, int, int64, string) {
	order := math.MaxInt
	if r, ok := t.st.releases[task.Release]; ok {
		order = r.Order
	}
	sev := 1
	if th := t.cfg().FindingSeverityFirst; th != "" && task.Kind == KindFinding &&
		severityRank(task.Severity) >= severityRank(th) {
		sev = 0
	}
	return order, sev, -task.Priority, task.Created.UnixNano(), task.ID
}

func (t *tx) sorted(tasks []*Task) []*Task {
	sort.Slice(tasks, func(i, j int) bool {
		a1, a2, a3, a4, a5 := t.orderKey(tasks[i])
		b1, b2, b3, b4, b5 := t.orderKey(tasks[j])
		switch {
		case a1 != b1:
			return a1 < b1
		case a2 != b2:
			return a2 < b2
		case a3 != b3:
			return a3 < b3
		case a4 != b4:
			return a4 < b4
		}
		return a5 < b5
	})
	return tasks
}

// pick is the order of next_item (plan 06, "Which task next_item gives"):
//  1. a ready task that the session had before;
//  2. for a verifier: an approved task without a lease, then a task in review without a lease;
//  3. a ready task of the role, by the order of the releases, the priority, then the oldest first.
func (t *tx) pick() *Task {
	role, sess := t.c.Role, t.c.Session
	if limit := t.cfg().Roles[role].TasksPerSession; limit > 0 && t.countHeld(sess) >= limit {
		return nil
	}
	var had, approved, review, ready []*Task
	for _, task := range t.st.tasks {
		if !t.releaseAllows(task) || len(t.openBlocking(task.ID)) > 0 {
			continue
		}
		switch task.State {
		case StateReady:
			if task.Role != role || t.held(task) {
				continue
			}
			if task.Kind == KindCheck {
				if r, ok := t.st.releases[task.Release]; ok && r.LastIntegratedBy == sess {
					continue
				}
			}
			if slices.Contains(task.Sessions, sess) {
				had = append(had, task)
			} else {
				ready = append(ready, task)
			}
		case StateApproved, StateReview:
			if role != RoleVerifier || task.ReviewLease != nil || task.SubmittedBy == sess {
				continue
			}
			if task.State == StateApproved {
				approved = append(approved, task)
			} else {
				review = append(review, task)
			}
		}
	}
	for _, group := range [][]*Task{had, approved, review, ready} {
		if len(group) > 0 {
			return t.sorted(group)[0]
		}
	}
	return nil
}
