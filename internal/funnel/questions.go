package funnel

import (
	"fmt"
	"regexp"
	"strings"
)

// AskSpec is the input of the tool ask.
type AskSpec struct {
	// Item is the task, the release or another item of the question; empty for a question without an item.
	Item     string
	Text     string
	Options  []string
	Guess    string
	Blocking bool
	// Refs are references of the question (for example ADR-0016, R12, a plan section).
	Refs []string
}

var adrOrRequirement = regexp.MustCompile(`\b(ADR-\d+|R\d+)\b`)

// forcedBlocking says if the service makes a question blocking (question 62): it refers to an ADR, a requirement,
// or a subject on the list of the project.
func forcedBlocking(cfg Config, text string, refs []string) bool {
	all := text + " " + strings.Join(refs, " ")
	if adrOrRequirement.MatchString(all) {
		return true
	}
	low := strings.ToLower(all)
	for _, subj := range cfg.BlockingSubjects {
		if subj != "" && strings.Contains(low, strings.ToLower(subj)) {
			return true
		}
	}
	return false
}

func (t *tx) openBlocking(item string) []string {
	var ids []string
	for _, id := range sortedKeys(t.st.questions) {
		q := t.st.questions[id]
		if q.Item == item && q.State == QOpen && q.Blocking {
			ids = append(ids, id)
		}
	}
	return ids
}

// Ask records a question. A blocking question parks its task; the answer then has the next task.
func (s *Service) Ask(c Caller, spec AskSpec) (Question, *Assignment, error) {
	var out Question
	var next *Assignment
	err := s.do(c, OpAsk, func(t *tx) error {
		if strings.TrimSpace(spec.Text) == "" {
			return refused("a question needs a text")
		}
		if len(spec.Options) < 2 || strings.TrimSpace(spec.Guess) == "" {
			return refused("a question needs a minimum of two options and a recommendation (guess)")
		}
		blocking := spec.Blocking
		forced := !blocking && forcedBlocking(t.cfg(), spec.Text, spec.Refs)
		if forced {
			blocking = true
		}
		var task *Task
		if spec.Item != "" {
			if tk, ok := t.st.tasks[spec.Item]; ok {
				task = tk
				switch {
				case holds(tk.Lease, c.Session):
					if blocking && tk.State != StateInProgress {
						return refused("%s is %s: send a heartbeat before a blocking question", tk.ID, tk.State)
					}
				case holds(tk.ReviewLease, c.Session):
				default:
					return refused("the session does not hold %s", spec.Item)
				}
			} else if _, ok := t.st.releases[spec.Item]; !ok {
				if _, ok := t.st.questions[spec.Item]; !ok {
					return fmt.Errorf("no item %s", spec.Item)
				}
			}
		}
		q := &Question{ID: t.st.nextID(TypeQuestion), Type: TypeQuestion, Item: spec.Item, Text: spec.Text,
			Options: spec.Options, Guess: spec.Guess, Blocking: blocking, Forced: forced, Refs: spec.Refs,
			State: QOpen, Owner: t.cfg().Owner, AskedBy: c.Session, AskedRole: c.Role, Created: t.now}
		t.st.questions[q.ID] = q
		if err := t.save(q); err != nil {
			return err
		}
		out = *q
		if !blocking {
			return nil
		}
		if task != nil {
			if holds(task.Lease, c.Session) {
				task.State, task.Lease, task.LastSession = StateBlocked, nil, c.Session
			} else {
				task.ReviewLease = nil
			}
			if err := t.save(task); err != nil {
				return err
			}
		}
		var err error
		next, err = t.next()
		return err
	})
	return out, next, err
}

// propose stores a change of the order of the work as a proposal for the user.
func (t *tx) propose(item string, fields map[string]string) (string, error) {
	var field, value string
	for k, v := range fields {
		field, value = k, v
	}
	q := &Question{ID: t.st.nextID(TypeQuestion), Type: TypeQuestion, Item: item,
		Text:    fmt.Sprintf("Change %s of %s to %q?", field, item, value),
		Options: []string{"accept", "reject"}, Guess: "accept", State: QOpen, Owner: t.cfg().Owner,
		AskedBy: t.c.Session, AskedRole: t.c.Role, Proposal: &Change{Item: item, Field: field, Value: value},
		Created: t.now}
	t.st.questions[q.ID] = q
	return q.ID, t.save(q)
}

// Answer records the answer of the user to a question. The answer to the last open blocking question of a task puts
// the task back to ready. The answer "accept" to a proposal applies its change.
func (s *Service) Answer(c Caller, id, text string) error {
	return s.do(c, OpAnswer, func(t *tx) error {
		q, ok := t.st.questions[id]
		if !ok {
			return fmt.Errorf("no question %s", id)
		}
		if q.State != QOpen {
			return refused("%s is %s", id, q.State)
		}
		text = strings.TrimSpace(text)
		if text == "" {
			return refused("an answer needs a text")
		}
		q.State, q.Answer, q.AnsweredBy, q.AnsweredAt = QAnswered, text, c.Session, t.now
		if err := t.save(q); err != nil {
			return err
		}
		if q.Proposal != nil {
			switch strings.ToLower(text) {
			case "accept":
				return t.apply(q.Proposal)
			case "reject":
				return nil
			default:
				return refused("the answer to a proposal is accept or reject")
			}
		}
		task, ok := t.st.tasks[q.Item]
		if !ok {
			return nil
		}
		if q.Blocking {
			if task.State == StateBlocked && len(t.openBlocking(task.ID)) == 0 {
				task.State, task.ReadyAt = StateReady, t.now
				return t.save(task)
			}
			return nil
		}
		if strings.EqualFold(text, strings.TrimSpace(q.Guess)) {
			return nil
		}
		// The answer is against the guess on which the agent worked (plan 06, "Questions").
		if task.State == StateDone {
			_, err := t.newTask(TaskSpec{Title: fmt.Sprintf("%s: the answer to %s is against the guess", task.ID, q.ID),
				Kind: KindFinding, Role: RoleImplementer, Release: task.Release, Parent: task.ID, Base: task.Base,
				Target: task.Target, Acceptance: []string{
					fmt.Sprintf("The work of %s follows the answer to %s: %s (guess was: %s)", task.ID, q.ID, text, q.Guess)},
			}, StateReady)
			return err
		}
		task.GuessContradict = append(task.GuessContradict, q.ID)
		return t.save(task)
	})
}

// apply applies the change of an accepted proposal, as the user.
func (t *tx) apply(ch *Change) error {
	fields := map[string]string{ch.Field: ch.Value}
	if task, ok := t.st.tasks[ch.Item]; ok {
		if task.State == StateDone || task.State == StateCancelled {
			return refused("%s is %s", task.ID, task.State)
		}
		return t.updateTask(task, fields)
	}
	if r, ok := t.st.releases[ch.Item]; ok {
		return t.updateRelease(r, fields)
	}
	return fmt.Errorf("no item %s", ch.Item)
}
