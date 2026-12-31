package funnel

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
)

// Filter selects items for list_items. An empty field matches all.
type Filter struct {
	Type    string
	State   string
	Release string
	Role    string
	Kind    string
}

// Items is the answer of list_items.
type Items struct {
	Tasks     []Task     `json:"tasks,omitempty"`
	Questions []Question `json:"questions,omitempty"`
	Releases  []Release  `json:"releases,omitempty"`
	// openQuestions has the item of each open question of the project (for Rows).
	openQuestions []string
}

// ListItems is the tool list_items.
func (s *Service) ListItems(c Caller, f Filter) (Items, error) {
	var out Items
	err := s.do(c, OpListItems, func(t *tx) error {
		if f.Type == "" || f.Type == TypeTask {
			for _, id := range sortedKeys(t.st.tasks) {
				task := t.st.tasks[id]
				if (f.State == "" || task.State == f.State) && (f.Release == "" || task.Release == f.Release) &&
					(f.Role == "" || task.Role == f.Role) && (f.Kind == "" || task.Kind == f.Kind) {
					out.Tasks = append(out.Tasks, t.withWaits(task))
				}
			}
		}
		for _, q := range t.st.questions {
			if q.State == QOpen && q.Item != "" {
				out.openQuestions = append(out.openQuestions, q.Item)
			}
		}
		if f.Type == "" || f.Type == TypeQuestion {
			for _, id := range sortedKeys(t.st.questions) {
				q := t.st.questions[id]
				if f.State == "" || q.State == f.State {
					out.Questions = append(out.Questions, *q)
				}
			}
		}
		if f.Type == "" || f.Type == TypeRelease {
			for _, id := range sortedKeys(t.st.releases) {
				r := t.st.releases[id]
				if f.State == "" || r.State == f.State {
					out.Releases = append(out.Releases, *r)
				}
			}
		}
		return nil
	})
	return out, err
}

// TaskRow and QuestionRow are the short forms of a task and a question in the answer of list_items for a session.
// The third run: the full records of 40 tasks were more than 90,000 characters, too large for the tool result.
type TaskRow struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	State     string   `json:"state"`
	Role      string   `json:"role,omitempty"`
	Kind      string   `json:"kind,omitempty"`
	Release   string   `json:"release,omitempty"`
	Priority  int      `json:"priority,omitempty"`
	DependsOn []string `json:"depends_on,omitempty"`
	WaitsFor  []string `json:"waits_for,omitempty"`
	// Session holds the task now. Findings and OpenQuestions are numbers; LastNote is the newest note (cut).
	Session       string `json:"session,omitempty"`
	Findings      int    `json:"findings,omitempty"`
	OpenQuestions int    `json:"open_questions,omitempty"`
	LastNote      string `json:"last_note,omitempty"`
}

type QuestionRow struct {
	ID       string `json:"id"`
	Item     string `json:"item,omitempty"`
	State    string `json:"state"`
	Blocking bool   `json:"blocking,omitempty"`
	Text     string `json:"text"`
	Answer   string `json:"answer,omitempty"`
}

// ItemRows is the short answer of list_items.
type ItemRows struct {
	Tasks     []TaskRow     `json:"tasks,omitempty"`
	Questions []QuestionRow `json:"questions,omitempty"`
	Releases  []Release     `json:"releases,omitempty"`
	Note      string        `json:"note"`
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// Rows makes the short form of a list of items.
func (it Items) Rows() ItemRows {
	out := ItemRows{Releases: it.Releases, Note: "Short rows. get_item gives one full item; full true gives the full list."}
	open := map[string]int{}
	for _, q := range it.Questions {
		out.Questions = append(out.Questions, QuestionRow{ID: q.ID, Item: q.Item, State: q.State, Blocking: q.Blocking,
			Text: cut(q.Text, 200), Answer: cut(q.Answer, 120)})
	}
	for _, q := range it.openQuestions {
		open[q]++
	}
	for _, t := range it.Tasks {
		r := TaskRow{ID: t.ID, Title: t.Title, State: t.State, Role: t.Role, Kind: t.Kind, Release: t.Release,
			Priority: t.Priority, DependsOn: t.DependsOn, WaitsFor: t.WaitsFor, Findings: len(t.Findings), OpenQuestions: open[t.ID]}
		if t.Lease != nil {
			r.Session = t.Lease.Session
		} else if t.ReviewLease != nil {
			r.Session = t.ReviewLease.Session
		}
		if n := len(t.Notes); n > 0 {
			r.LastNote = cut(t.Notes[n-1], 200)
		}
		out.Tasks = append(out.Tasks, r)
	}
	return out
}

// TaskView, QuestionView and ReleaseItemView are an item with its body (the text of its file), for the answer of
// the tool get_item. The lists of items have no bodies.
type TaskView struct {
	Task
	Body string `json:"body,omitempty"`
}

type QuestionView struct {
	Question
	Body string `json:"body,omitempty"`
}

type ReleaseItemView struct {
	Release
	Body string `json:"body,omitempty"`
}

// withBody gives an item of GetItem in the form with its body.
func withBody(v any) any {
	switch x := v.(type) {
	case Task:
		return TaskView{x, x.Body}
	case Question:
		return QuestionView{x, x.Body}
	case Release:
		return ReleaseItemView{x, x.Body}
	}
	return v
}

// GetItem reads one item: a Task, a Question or a Release.
func (s *Service) GetItem(c Caller, id string) (any, error) {
	var out any
	err := s.do(c, OpGetItem, func(t *tx) error {
		if v, ok := t.st.tasks[id]; ok {
			out = t.withWaits(v)
		} else if v, ok := t.st.questions[id]; ok {
			out = *v
		} else if v, ok := t.st.releases[id]; ok {
			out = *v
		} else {
			return fmt.Errorf("no item %s", id)
		}
		return nil
	})
	return out, err
}

// Inbox is what the user must look at (plan 06, "The inbox").
type Inbox struct {
	// Questions are the open questions: the blocking questions first, then by age. A limit cuts this list.
	Questions []Question `json:"questions,omitempty"`
	// Open is the number of all open questions (without the proposals); More is the number that the limit cut.
	Open       int        `json:"open"`
	More       int        `json:"more,omitempty"`
	Proposals  []Question `json:"proposals,omitempty"`
	Amendments []Task     `json:"amendments,omitempty"`
	HumanTasks []Task     `json:"human_tasks,omitempty"`
	// Decided are the questions that the service closed with the guess of the agent when their task was done, and
	// that the user did not confirm (question 99): the newest first, 10 at most. DecidedCount is the number of all.
	Decided      []QuestionRow `json:"decided_by_the_agent,omitempty"`
	DecidedCount int           `json:"decided_by_the_agent_count,omitempty"`
	// Flagged are tasks in progress or in review whose answer is against the guess of the agent.
	Flagged []Task `json:"flagged,omitempty"`
	// Titles are the titles of the items of the questions and proposals, so that a question stands alone.
	Titles map[string]string `json:"titles,omitempty"`
	// Hint tells a session of the user how to show a question (the tool inbox).
	Hint string `json:"hint,omitempty"`
}

// InboxFilter selects the questions of Inbox. Limit (0 is no limit) cuts the list; IDs gives only these questions
// (and no proposal with another ID); Blocking gives only the blocking questions.
type InboxFilter struct {
	Limit    int
	IDs      []string
	Blocking bool
}

// Inbox shows the open questions, the proposals, the proposed amendments and the tasks of the role human. limit (0
// is no limit) is the size of a batch of questions.
func (s *Service) Inbox(c Caller, limit int) (Inbox, error) {
	return s.InboxOf(c, InboxFilter{Limit: limit})
}

// InboxOf is Inbox with a filter for the questions.
func (s *Service) InboxOf(c Caller, f InboxFilter) (Inbox, error) {
	limit := f.Limit
	var out Inbox
	err := s.do(c, OpInbox, func(t *tx) error {
		// Questions of tasks that were done before question 99 was built.
		if err := t.closeGuessed(); err != nil {
			return err
		}
		var questions []Question
		var decided []*Question
		for _, id := range sortedKeys(t.st.questions) {
			q := t.st.questions[id]
			named := len(f.IDs) > 0 && slices.Contains(f.IDs, q.ID)
			if q.Unconfirmed && !named {
				decided = append(decided, q)
				continue
			}
			// A question that the agent decided is shown in full when the caller names it.
			open := q.State == QOpen || (q.Unconfirmed && named)
			if !open || (len(f.IDs) > 0 && !named) || (f.Blocking && !q.Blocking) {
				continue
			}
			if q.Proposal != nil {
				out.Proposals = append(out.Proposals, *q)
			} else {
				questions = append(questions, *q)
			}
		}
		sort.SliceStable(questions, func(i, j int) bool {
			if questions[i].Blocking != questions[j].Blocking {
				return questions[i].Blocking
			}
			return questions[i].Created.Before(questions[j].Created)
		})
		out.Open = 0
		for _, q := range questions {
			if q.State == QOpen {
				out.Open++
			}
		}
		sort.SliceStable(decided, func(i, j int) bool { return decided[i].AnsweredAt.After(decided[j].AnsweredAt) })
		out.DecidedCount = len(decided)
		for i, q := range decided {
			if i == 10 {
				break
			}
			out.Decided = append(out.Decided, QuestionRow{ID: q.ID, Item: q.Item, State: q.State, Text: cut(q.Text, 160),
				Answer: cut(q.Answer, 120)})
		}
		if limit > 0 && len(questions) > limit {
			out.More = len(questions) - limit
			questions = questions[:limit]
		}
		out.Questions = questions
		for _, id := range sortedKeys(t.st.tasks) {
			task := t.st.tasks[id]
			switch {
			case task.Amendment != "" && task.State == StateDraft:
				out.Amendments = append(out.Amendments, *task)
			case task.Role == RoleHuman && (task.State == StateReady || task.State == StateDraft):
				out.HumanTasks = append(out.HumanTasks, *task)
			}
			if len(task.GuessContradict) > 0 && task.State != StateDone && task.State != StateCancelled {
				out.Flagged = append(out.Flagged, *task)
			}
		}
		for _, q := range append(slices.Clone(out.Questions), out.Proposals...) {
			if q.Item == "" {
				continue
			}
			if out.Titles == nil {
				out.Titles = map[string]string{}
			}
			if task, ok := t.st.tasks[q.Item]; ok {
				out.Titles[q.Item] = task.Title
			} else if r, ok := t.st.releases[q.Item]; ok {
				out.Titles[q.Item] = r.Name
			}
		}
		return nil
	})
	return out, err
}

// ReleaseView is one release in the roadmap; the release with an empty ID is the backlog.
type ReleaseView struct {
	Release       Release        `json:"release"`
	Tasks         map[string]int `json:"tasks"`
	OpenBlocking  []string       `json:"open_blocking,omitempty"`
	HumanTasks    []string       `json:"human_tasks,omitempty"`
	DoneProblems  []string       `json:"done_problems,omitempty"`
	ReleaseTaskID string         `json:"release_task,omitempty"`
}

// Roadmap shows each release in order, then the backlog.
func (s *Service) Roadmap(c Caller) ([]ReleaseView, error) {
	var out []ReleaseView
	err := s.do(c, OpRoadmap, func(t *tx) error {
		views := map[string]*ReleaseView{"": {Release: Release{Name: "backlog", Order: math.MaxInt}, Tasks: map[string]int{}}}
		for _, r := range t.st.releases {
			if r.State == RelCancelled { // list_items and get_item still show it
				continue
			}
			v := &ReleaseView{Release: *r, Tasks: map[string]int{}, ReleaseTaskID: r.ReleaseTask}
			if r.State == RelActive || r.State == RelComplete {
				v.DoneProblems, _ = t.doneProblems(r)
			}
			v.OpenBlocking = t.openBlocking(r.ID)
			views[r.ID] = v
		}
		for _, id := range sortedKeys(t.st.tasks) {
			task := t.st.tasks[id]
			v, ok := views[task.Release]
			if !ok {
				continue
			}
			v.Tasks[task.State]++
			v.OpenBlocking = append(v.OpenBlocking, t.openBlocking(task.ID)...)
			if task.Role == RoleHuman && task.State == StateReady {
				v.HumanTasks = append(v.HumanTasks, task.ID)
			}
		}
		for _, v := range views {
			out = append(out, *v)
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].Release.Order != out[j].Release.Order {
				return out[i].Release.Order < out[j].Release.Order
			}
			return out[i].Release.ID < out[j].Release.ID
		})
		return nil
	})
	return out, err
}

// ConfigGet gives a key of the configuration of the project as JSON. Only the role human.
func (s *Service) ConfigGet(c Caller, key string) (string, error) {
	var out string
	err := s.do(c, OpConfig, func(t *tx) error {
		var err error
		out, err = t.cfg().Get(key)
		return err
	})
	return out, err
}

// Models is the answer of set_model: the model of each role ("" is the default of Claude Code).
type Models struct {
	Models map[string]string `json:"models"`
	Note   string            `json:"note,omitempty"`
}

// validModel checks the name of a model: an alias of Claude Code (for example opus) or a model ID.
func validModel(m string) bool {
	if len(m) > 64 {
		return false
	}
	for i, r := range m {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if !ok && (i == 0 || !strings.ContainsRune("-._[]:", r)) {
			return false
		}
	}
	return true
}

// SetModel is the tool set_model: it sets the model of a role, or of all roles (role "all"), and gives the models
// of all roles. Without a role it only gives them. model "default" (or "") removes the setting. A session uses the
// model of its role from its next start; a running session keeps its model. The user and the role inbox.
func (s *Service) SetModel(c Caller, role, model string) (Models, error) {
	out := Models{Models: map[string]string{}}
	err := s.do(c, OpSetModel, func(t *tx) error {
		cfg := t.cfg()
		if role != "" {
			if model == "default" {
				model = ""
			}
			if !validModel(model) {
				return refused("%q is not the name of a model (for example opus, sonnet, haiku, or a model ID)", model)
			}
			roles := []string{role}
			if role == "all" {
				roles = SessionRoles
			} else if !slices.Contains(SessionRoles, role) {
				return refused("role %q: one of %v, or all", role, SessionRoles)
			}
			next := map[string]RoleConfig{}
			for k, v := range cfg.Roles {
				next[k] = v
			}
			for _, r := range roles {
				rc := next[r]
				rc.Model = model
				next[r] = rc
			}
			cfg.Roles = next
			t.st.cfg = cfg
			t.ids = append(t.ids, "config")
			if err := t.st.writeConfig(); err != nil {
				return err
			}
			out.Note = "A session uses the model from its next start. A running session keeps its model."
		}
		for _, r := range SessionRoles {
			out.Models[r] = cfg.Roles[r].Model
		}
		return nil
	})
	return out, err
}

// Pushes is the answer of set_push: the mode of each event, and what the events and the modes are.
type Pushes struct {
	Push map[string]string `json:"push"`
	Note string            `json:"note,omitempty"`
}

// SetPush is the tool set_push: it sets how the dispatcher tells the user about an event, and gives the mode of
// each event. Without an event it only gives them. The mode "default" (or "") removes the setting. The user and the
// role inbox.
func (s *Service) SetPush(c Caller, event, mode string) (Pushes, error) {
	var out Pushes
	err := s.do(c, OpSetPush, func(t *tx) error {
		cfg := t.cfg()
		if event != "" {
			e, ok := pushEvent(event)
			if !ok {
				return refused("no event %q: one of idle, questions, blocking, task_done, release_started, budget", event)
			}
			next := map[string]string{}
			for k, v := range cfg.Push {
				next[k] = v
			}
			switch {
			case mode == "" || mode == "default":
				delete(next, event)
			case slices.Contains(e.Modes, mode):
				next[event] = mode
			default:
				return refused("the event %s has the modes %v (or default), not %q", event, e.Modes, mode)
			}
			cfg.Push = next
			t.st.cfg = cfg
			t.ids = append(t.ids, "config")
			if err := t.st.writeConfig(); err != nil {
				return err
			}
		}
		out.Push = cfg.PushModes()
		out.Note = "notify is a notification of Happier; session is a message to the idle session of the user; both " +
			"is the two."
		return nil
	})
	return out, err
}

// ModelOf gives the model of a role in a project ("" is the default of Claude Code, also on an error).
func (s *Service) ModelOf(project, role string) string {
	if project == "" || role == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.open(project)
	if err != nil {
		return ""
	}
	if m := st.cfg.Roles[role].Model; validModel(m) {
		return m
	}
	return ""
}

// ConfigSet changes a key of the configuration of the project: one commit. Only the role human.
func (s *Service) ConfigSet(c Caller, key, value string) error {
	return s.do(c, OpConfig, func(t *tx) error {
		cfg, err := t.cfg().Set(key, value)
		if err != nil {
			return err
		}
		if cfg.Project != t.cfg().Project {
			return refused("the project name cannot change")
		}
		t.st.cfg = cfg
		t.ids = append(t.ids, "config")
		return t.st.writeConfig()
	})
}
