package funnel

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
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

// forcedBlocking says if the service makes a question blocking (question 62): its refs name an ADR or a
// requirement, or it names a subject on the list of the project. An ADR in the text only does not count
// (question 101): an agent cites an ADR as a reason for many questions that change no ADR.
func forcedBlocking(cfg Config, text string, refs []string) bool {
	all := text + " " + strings.Join(refs, " ")
	if adrOrRequirement.MatchString(strings.Join(refs, " ")) {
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
		// The guess is one of the options (or its number): else each answer with an option would count as an answer
		// against the guess.
		guess := -1
		for i, o := range spec.Options {
			if strings.TrimSpace(o) == "" {
				return refused("option %d is empty", i+1)
			}
			if strings.EqualFold(strings.TrimSpace(o), strings.TrimSpace(spec.Guess)) {
				guess = i
			}
		}
		if n, err := strconv.Atoi(strings.TrimSpace(spec.Guess)); guess < 0 && err == nil && n >= 1 && n <= len(spec.Options) {
			guess = n - 1
		}
		if guess < 0 {
			return refused("the guess %q is not one of the options: give the text of the option that you recommend, "+
				"or its number (1 to %d)", spec.Guess, len(spec.Options))
		}
		spec.Guess = spec.Options[guess]
		blocking := spec.Blocking
		forced := !blocking && forcedBlocking(t.cfg(), spec.Text, spec.Refs)
		if forced {
			blocking = true
		}
		var task *Task
		parked := false
		if spec.Item != "" {
			if tk, ok := t.st.tasks[spec.Item]; ok {
				task = tk
				switch {
				case holds(tk.Lease, c.Session):
					// A question before the first heartbeat (the setup command failed): the question starts the work.
					if tk.State != StateClaimed && tk.State != StateInProgress {
						return refused("%s is %s", tk.ID, tk.State)
					}
				case holds(tk.ReviewLease, c.Session):
				case t.parkedBy(tk.ID, c.Session):
					// A blocking question of this session parked the task (the service can force a question to
					// blocking): the session can ask its other questions for the task.
					parked = true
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
		if !blocking || parked {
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

// parkedBy says if an open blocking question of the session waits on the item.
func (t *tx) parkedBy(item, session string) bool {
	for _, q := range t.st.questions {
		if q.Item == item && q.State == QOpen && q.Blocking && q.AskedBy == session {
			return true
		}
	}
	return false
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

// AnswerSpec is one answer of a batch (step F5). Option (from 1) takes the text of that option; Recommended takes
// the guess of the agent. With an option or the recommendation, Text is a note to the answer. Else Text is the answer.
type AnswerSpec struct {
	ID          string `json:"id"`
	Text        string `json:"text,omitempty"`
	Option      int    `json:"option,omitempty"`
	Recommended bool   `json:"recommended,omitempty"`
	// Park: the user wants the task to wait. It goes to draft, not to ready.
	Park bool `json:"park,omitempty"`
}

// AnswerResult is the effect of one answer: Ready is the task that the answer put back to ready, Parked the task that
// waits in draft until mark_ready, Flagged the task
// that the answer flags for the verifier, Finding the task of the kind finding that the answer made.
type AnswerResult struct {
	ID      string `json:"id"`
	OK      bool   `json:"ok"`
	Error   string `json:"error,omitempty"`
	Answer  string `json:"answer,omitempty"`
	Ready   string `json:"ready,omitempty"`
	Parked  string `json:"parked,omitempty"`
	Flagged string `json:"flagged,omitempty"`
	Finding string `json:"finding,omitempty"`
}

// AnswerBatch records a batch of answers, each in its own operation: a refused answer does not stop the others. The
// error is only for a call that the role may not make, or for an empty batch.
func (s *Service) AnswerBatch(c Caller, answers []AnswerSpec) ([]AnswerResult, error) {
	if !slices.Contains(May[c.Role], OpAnswer) {
		return nil, refused("the role %q may not call %s", c.Role, OpAnswer)
	}
	if len(answers) == 0 {
		return nil, refused("answer needs an id, or a list of answers")
	}
	out := make([]AnswerResult, 0, len(answers))
	for _, a := range answers {
		r, err := s.answer(c, a)
		if err != nil {
			r = AnswerResult{ID: a.ID, Error: err.Error()}
		}
		out = append(out, r)
	}
	return out, nil
}

// NotConfirmed is the note of a question that the service closed with the guess of the agent.
const NotConfirmed = "not confirmed by the user: the task is done on the guess of the agent"

// closeGuessed closes the open questions of a done task that do not block, with the guess as the answer and the
// mark Unconfirmed (question 99). The user sees them in the inbox as "decided by the agent" and can answer one
// again. A question without a guess stays open.
func (t *tx) closeGuessed() error {
	for _, id := range sortedKeys(t.st.questions) {
		q := t.st.questions[id]
		if q.State != QOpen || q.Blocking || q.Proposal != nil || strings.TrimSpace(q.Guess) == "" {
			continue
		}
		if task, ok := t.st.tasks[q.Item]; !ok || task.State != StateDone {
			continue
		}
		q.State, q.Answer, q.Note, q.AnsweredAt, q.Unconfirmed = QAnswered, strings.TrimSpace(q.Guess), NotConfirmed, t.now, true
		if err := t.save(q); err != nil {
			return err
		}
	}
	return nil
}

// Answer records the answer of the user to a question (the text of the answer).
func (s *Service) Answer(c Caller, id, text string) error {
	_, err := s.answer(c, AnswerSpec{ID: id, Text: text})
	return err
}

// answer records one answer. The answer to the last open blocking question of a task puts the task back to ready.
// The answer "accept" to a proposal applies its change.
func (s *Service) answer(c Caller, a AnswerSpec) (AnswerResult, error) {
	res := AnswerResult{ID: a.ID}
	err := s.do(c, OpAnswer, func(t *tx) error {
		q, ok := t.st.questions[a.ID]
		if !ok {
			return fmt.Errorf("no question %s", a.ID)
		}
		// The user can answer a question again that the service closed with the guess of the agent (question 99).
		if q.State != QOpen && !q.Unconfirmed {
			return refused("%s is %s", a.ID, q.State)
		}
		text, note := strings.TrimSpace(a.Text), ""
		switch {
		case a.Option != 0 && a.Recommended:
			return refused("%s: give option or recommended, not both", a.ID)
		case a.Option != 0:
			if a.Option < 1 || a.Option > len(q.Options) {
				return refused("%s has no option %d (it has %d)", a.ID, a.Option, len(q.Options))
			}
			text, note = q.Options[a.Option-1], text
		case a.Recommended:
			text, note = strings.TrimSpace(q.Guess), text
		}
		if text == "" {
			return refused("an answer needs a text, an option or recommended")
		}
		q.State, q.Answer, q.Note, q.AnsweredBy, q.AnsweredAt = QAnswered, text, note, c.Session, t.now
		q.Unconfirmed = false
		res.Answer = text
		if err := t.save(q); err != nil {
			return err
		}
		if a.Park {
			task, ok := t.st.tasks[q.Item]
			if !ok || q.Proposal != nil {
				return refused("%s is not a question about a task: park is not possible", q.ID)
			}
			if task.State != StateBlocked && task.State != StateReady {
				return refused("%s is %s: only a blocked or ready task can be parked", task.ID, task.State)
			}
			res.Parked = task.ID
			return t.toDraft(task)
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
				res.Ready = task.ID
				return t.save(task)
			}
			return nil
		}
		if strings.EqualFold(text, strings.TrimSpace(q.Guess)) {
			return nil
		}
		// The answer is against the guess on which the agent worked (plan 06, "Questions"). For a task that is done
		// the new task is a draft: the user starts it (question 99).
		if task.State == StateDone {
			f, err := t.newTask(TaskSpec{Title: fmt.Sprintf("%s: the answer to %s is against the guess", task.ID, q.ID),
				Kind: KindFinding, Role: RoleImplementer, Release: task.Release, Parent: task.ID, Base: task.Base,
				Target: task.Target, Acceptance: []string{
					fmt.Sprintf("The work of %s follows the answer to %s: %s (guess was: %s)", task.ID, q.ID, text, q.Guess)},
			}, StateDraft)
			if f != nil {
				res.Finding = f.ID
			}
			return err
		}
		task.GuessContradict = append(task.GuessContradict, q.ID)
		res.Flagged = task.ID
		return t.save(task)
	})
	if err != nil {
		return AnswerResult{}, err
	}
	res.OK = true
	return res, nil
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
