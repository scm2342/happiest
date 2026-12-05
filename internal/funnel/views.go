package funnel

import (
	"fmt"
	"math"
	"sort"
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
					out.Tasks = append(out.Tasks, *task)
				}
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

// GetItem is the tool get_item: a Task, a Question or a Release.
func (s *Service) GetItem(c Caller, id string) (any, error) {
	var out any
	err := s.do(c, OpGetItem, func(t *tx) error {
		if v, ok := t.st.tasks[id]; ok {
			out = *v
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
	Questions  []Question `json:"questions,omitempty"`
	Proposals  []Question `json:"proposals,omitempty"`
	Amendments []Task     `json:"amendments,omitempty"`
	HumanTasks []Task     `json:"human_tasks,omitempty"`
	// Flagged are tasks in progress or in review whose answer is against the guess of the agent.
	Flagged []Task `json:"flagged,omitempty"`
}

// Inbox shows the open questions, the proposals, the proposed amendments and the tasks of the role human.
func (s *Service) Inbox(c Caller) (Inbox, error) {
	var out Inbox
	err := s.do(c, OpListItems, func(t *tx) error {
		for _, id := range sortedKeys(t.st.questions) {
			q := t.st.questions[id]
			if q.State != QOpen {
				continue
			}
			if q.Proposal != nil {
				out.Proposals = append(out.Proposals, *q)
			} else {
				out.Questions = append(out.Questions, *q)
			}
		}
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
	err := s.do(c, OpListItems, func(t *tx) error {
		views := map[string]*ReleaseView{"": {Release: Release{Name: "backlog", Order: math.MaxInt}, Tasks: map[string]int{}}}
		for _, r := range t.st.releases {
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
