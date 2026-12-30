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
// without a release only while no release on its target branch is active (question 71). A complete release waits only for
// the user, and its commit does not change: it does not hold back other work (question 108).
func (t *tx) releaseAllows(task *Task) bool {
	if task.Release != "" {
		r, ok := t.st.releases[task.Release]
		return ok && r.State == RelActive
	}
	tgt := t.target(task)
	for _, r := range t.st.releases {
		if r.Target == tgt && r.State == RelActive {
			return false
		}
	}
	return true
}

// held says if a ready task is kept for the session that had it before (default 15 minutes). sess is the session
// that asks.
func (t *tx) held(task *Task, sess string) bool {
	if task.LastSession == "" || task.LastSession == sess {
		return false
	}
	// A session that is not registered went away, and the task does not wait for it. With tasks_per_session the
	// dispatcher stops a session after its task and wakes it for this task: then the task waits also (if the wake
	// fails, for the hold time).
	if !t.s.registered[task.LastSession] && t.cfg().Roles[task.Role].TasksPerSession == 0 {
		return false
	}
	return t.now.Sub(task.ReadyAt) < t.cfg().duration(t.cfg().Leases.Hold)
}

// The groups of next_item, in their order.
const (
	groupHad = iota
	groupApproved
	groupReview
	groupReady
	groupNone
)

// candidate says if next_item can give a task to the session sess of the role, and in which group. sess "" is a
// new session (the dispatcher counts the work with it).
func (t *tx) candidate(task *Task, role, sess string) int {
	if t.cfg().Roles[role].Paused || t.s.budgetStop(t.st, t.now) != nil || !t.releaseAllows(task) || len(t.openBlocking(task.ID)) > 0 {
		return groupNone
	}
	switch task.State {
	case StateReady:
		if task.Role != role || t.held(task, sess) {
			return groupNone
		}
		// A task that came back to ready (an answer, a reject) waits for a dependency that is not done.
		if len(t.depsOpen(task)) > 0 {
			return groupNone
		}
		if task.Kind == KindCheck {
			if r, ok := t.st.releases[task.Release]; ok && sess != "" && r.LastIntegratedBy == sess {
				return groupNone
			}
		}
		if sess != "" && slices.Contains(task.Sessions, sess) {
			return groupHad
		}
		return groupReady
	case StateApproved, StateReview:
		if role != RoleVerifier || task.ReviewLease != nil || (sess != "" && task.SubmittedBy == sess) {
			return groupNone
		}
		if task.State == StateApproved {
			return groupApproved
		}
		return groupReview
	}
	return groupNone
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
	// A session at tasks_per_session gets no new task. A task that it had before does not count: it comes back to
	// the session that knows it (after a reject, or after an answer of the user).
	limit := t.cfg().Roles[role].TasksPerSession
	atLimit := limit > 0 && t.countHeld(sess) >= limit
	groups := make([][]*Task, groupNone)
	for _, task := range t.st.tasks {
		if g := t.candidate(task, role, sess); g != groupNone && (!atLimit || g == groupHad) {
			groups[g] = append(groups[g], task)
		}
	}
	for _, group := range groups {
		if len(group) > 0 {
			return t.sorted(group)[0]
		}
	}
	return nil
}
