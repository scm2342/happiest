package funnel

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// RoleConfig is the configuration of one role in a project (plan 06, "Configuration").
type RoleConfig struct {
	Model string `json:"model,omitempty"`
	// TasksPerSession: 0 is no limit.
	TasksPerSession int    `json:"tasks_per_session"`
	MaxSessions     int    `json:"max_sessions"`
	PermissionMode  string `json:"permission_mode,omitempty"`
	Credential      string `json:"credential"`
	BackendID       string `json:"backend_id,omitempty"`
	// Paused: next_item gives the role no task, and the dispatcher starts and wakes no session of the role. A
	// running session finishes the task that it holds (docs/user-guide.md, "Stop the agents").
	Paused bool `json:"paused"`
	// Stopped (only with Paused): the dispatcher also stops the running sessions of the role. A task stays with its
	// session, and the session continues it when the role runs again (docs/user-guide.md, "Stop the agents").
	Stopped bool `json:"stopped,omitempty"`
}

// Template is a task that the service makes for each release: When is "active" (before the tag) or "released"
// (after the tag). Last: the task waits for the other tasks of its release (question 113; only with "active").
type Template struct {
	Title      string   `json:"title"`
	Role       string   `json:"role"`
	When       string   `json:"when"`
	Last       bool     `json:"last,omitempty"`
	Acceptance []string `json:"acceptance,omitempty"`
}

// Durations of the leases (plan 06, "Leases"), as Go durations ("15m").
type Durations struct {
	Grace string `json:"grace"`
	Idle  string `json:"idle"`
	Hold  string `json:"hold"`
}

// Config is config/project.yaml. The file is JSON, which is also valid YAML.
type Config struct {
	Project string `json:"project"`
	Owner   string `json:"owner"`
	// IDFormats has one fmt format with one %d for each item type; FirstNumbers the first number of each type.
	IDFormats    map[string]string     `json:"id_formats"`
	FirstNumbers map[string]int        `json:"first_numbers"`
	Roles        map[string]RoleConfig `json:"roles"`
	Checks       map[string][]string   `json:"checks"`
	// BlockingSubjects make a question blocking when its text contains one of them (question 62).
	BlockingSubjects  []string `json:"blocking_subjects"`
	IntegrationMethod string   `json:"integration_method"`
	IntegrationBranch string   `json:"integration_branch"`
	// FindingSeverityFirst: next_item gives findings of this severity or higher first ("" is off).
	FindingSeverityFirst string     `json:"finding_severity_first,omitempty"`
	ReleaseTemplates     []Template `json:"release_templates"`
	PublishDir           string     `json:"publish_dir,omitempty"`
	// ReleasePush permits the push of a complete release onto its release branch from the session of the user, after
	// the approval of the user (the tool publish; ADR-0020). Only the user can change it, in the terminal.
	ReleasePush bool `json:"release_push"`
	// ReleaseAuto: when the active release of a target branch is complete, the service activates the next planned one
	// (question 111). Off: the user activates it.
	ReleaseAuto bool      `json:"release_auto"`
	Leases      Durations `json:"leases"`
	// Push says how the dispatcher tells the user about an event (plan 06, "What happiest tells the user"): the
	// event to its mode. A missing event has its default (PushEvents).
	Push map[string]string `json:"push,omitempty"`
	// Budget is the usage of the subscription, in percent of a window of the provider ("5h", "7d"), at which the
	// agents of the project stop until the window starts again (plan 06, "The budget"). No entry: no stop.
	Budget map[string]int `json:"budget,omitempty"`
	// BudgetCost is the cost of the tokens of the project, in dollars at the list prices, at which the agents stop
	// until the user gives the next amount (0: no stop). Prices adds prices to the table Prices: the start of a
	// model ID to its price.
	BudgetCost float64 `json:"budget_cost,omitempty"`
	// ArchiveSessions is the time after the end of a session of an agent after which the dispatcher archives it in
	// Happier, when no task can come back to it (plan 06, "The third run"). "" is ArchiveDefault; "off": never.
	ArchiveSessions string `json:"archive_sessions,omitempty"`
	// ProgressReport is the time between two progress reports to the updates session while work runs
	// (questions 115 and 119). "" is ProgressDefault; "off": never.
	ProgressReport string           `json:"progress_report,omitempty"`
	Prices         map[string]Price `json:"prices,omitempty"`
}

// The modes of an event of Config.Push.
const (
	PushOff     = "off"
	PushNotify  = "notify"  // a notification of Happier (the phone)
	PushSession = "session" // a message to the idle session of the user (the role inbox)
	PushBoth    = "both"
)

// The events of Config.Push.
const (
	// PushQuestions: a new question, blocking or not.
	PushQuestions = "questions"
	// PushBlocking: a new blocking question.
	PushBlocking = "blocking"
	// PushIdle: no work runs any more, and no session can start a task: all is done, or the rest waits.
	PushIdle = "idle"
	// PushTaskDone: a task is done.
	PushTaskDone = "task_done"
	// PushRelease: the service started a release by itself (release_auto).
	PushRelease = "release_started"
	// PushBudget: the usage of the subscription reached the budget of the project, and the agents stopped.
	PushBudget = "budget"
)

// BudgetWindows are the usage windows of the provider that a budget can name.
var BudgetWindows = []string{"5h", "7d"}

// ArchiveDefault is the default of Config.ArchiveSessions.
const ArchiveDefault = "10m"

// ProgressDefault is the default of Config.ProgressReport.
const ProgressDefault = "5m"

// ProgressEvery is the time between two progress reports; 0 is off.
func (c Config) ProgressEvery() time.Duration {
	v := c.ProgressReport
	if v == "" {
		v = ProgressDefault
	}
	return c.duration(v) // "off" is not a duration: 0
}

// BudgetCost is the name of the budget of the cost in the tool budget.
const BudgetCost = "cost"

// PushEvent is one event that the dispatcher can tell the user about.
type PushEvent struct {
	Name    string
	Default string
	Modes   []string
	Text    string
}

// PushEvents are the events, in the order of the command `happiest-funnel push`.
var PushEvents = []PushEvent{
	{PushIdle, PushBoth, []string{PushOff, PushNotify, PushSession, PushBoth},
		"no work runs any more: all is done, or the rest waits for the user"},
	{PushQuestions, PushSession, []string{PushOff, PushSession}, "a new question, blocking or not"},
	{PushBlocking, PushNotify, []string{PushOff, PushNotify}, "a new blocking question"},
	{PushTaskDone, PushOff, []string{PushOff, PushNotify, PushSession, PushBoth}, "a task is done (session: the updates session)"},
	{PushRelease, PushSession, []string{PushOff, PushNotify, PushSession, PushBoth},
		"auto mode started a release"},
	{PushBudget, PushBoth, []string{PushOff, PushNotify, PushSession, PushBoth},
		"the agents stopped because the budget is reached; the session also hears when they continue"},
}

func pushEvent(name string) (PushEvent, bool) {
	for _, e := range PushEvents {
		if e.Name == name {
			return e, true
		}
	}
	return PushEvent{}, false
}

// PushModes gives the mode of each event, with the defaults.
func (c Config) PushModes() map[string]string {
	out := map[string]string{}
	for _, e := range PushEvents {
		out[e.Name] = e.Default
		if m := c.Push[e.Name]; slices.Contains(e.Modes, m) {
			out[e.Name] = m
		}
	}
	return out
}

// Severities in ascending order.
var Severities = []string{"low", "medium", "high", "critical"}

func severityRank(s string) int {
	for i, v := range Severities {
		if v == s {
			return i
		}
	}
	return -1
}

// DefaultConfig is the configuration that `happiest-funnel init` writes.
func DefaultConfig(project, owner string) Config {
	return Config{
		Project:      project,
		Owner:        owner,
		IDFormats:    map[string]string{TypeTask: "T-%04d", TypeQuestion: "Q-%04d", TypeRelease: "R-%04d"},
		FirstNumbers: map[string]int{TypeTask: 1, TypeQuestion: 1, TypeRelease: 1},
		Roles: map[string]RoleConfig{
			RoleSpec:        {MaxSessions: 1, Credential: "subscription"},
			RoleImplementer: {MaxSessions: 1, TasksPerSession: 1, Credential: "subscription"},
			RoleVerifier:    {MaxSessions: 1, TasksPerSession: 1, Credential: "subscription"},
			RoleInbox:       {MaxSessions: 1, Credential: "subscription"},
		},
		Checks:            map[string][]string{"submit": {}, "approve": {}, "integration": {}},
		BlockingSubjects:  []string{},
		IntegrationMethod: "rebase",
		IntegrationBranch: "happiest/integration",
		ReleaseTemplates:  []Template{},
		Leases:            Durations{Grace: "15m", Idle: "2h", Hold: "15m"},
	}
}

// Validate checks the configuration.
func (c Config) Validate() error {
	if c.Project == "" || c.Owner == "" {
		return fmt.Errorf("config: project and owner must be set")
	}
	for _, t := range []string{TypeTask, TypeQuestion, TypeRelease} {
		f := c.IDFormats[t]
		if strings.Count(f, "%") != 1 || !strings.Contains(f, "d") || strings.ContainsAny(f, "/\\ ") {
			return fmt.Errorf("config: id_formats.%s %q must have exactly one %%d verb and no '/', '\\' or space", t, f)
		}
		if c.FirstNumbers[t] < 1 {
			return fmt.Errorf("config: first_numbers.%s must be 1 or more", t)
		}
	}
	for w, p := range c.Budget {
		if !slices.Contains(BudgetWindows, w) || p < 1 || p > 100 {
			return fmt.Errorf("config: budget.%s %d: a window of %v and a percent from 1 to 100", w, p, BudgetWindows)
		}
	}
	for _, d := range []string{c.Leases.Grace, c.Leases.Idle, c.Leases.Hold} {
		if _, err := time.ParseDuration(d); err != nil {
			return fmt.Errorf("config: leases: %w", err)
		}
	}
	if v := c.ProgressReport; v != "" && v != "off" {
		if d, err := time.ParseDuration(v); err != nil || d < time.Minute {
			return fmt.Errorf("config: progress_report %q: a time of 1m or more, or off", v)
		}
	}
	for k, m := range c.Push {
		e, ok := pushEvent(k)
		if !ok {
			return fmt.Errorf("config: push: no event %q", k)
		}
		if !slices.Contains(e.Modes, m) {
			return fmt.Errorf("config: push.%s: the mode %q is not one of %v", k, m, e.Modes)
		}
	}
	for _, t := range c.ReleaseTemplates {
		if t.When != "active" && t.When != "released" {
			return fmt.Errorf("config: release template %q: when must be active or released", t.Title)
		}
		if t.Last && t.When != "active" {
			return fmt.Errorf("config: release template %q: last is only possible with when active", t.Title)
		}
		if !isTaskRole(t.Role) {
			return fmt.Errorf("config: release template %q: role %q", t.Title, t.Role)
		}
	}
	if c.FindingSeverityFirst != "" && severityRank(c.FindingSeverityFirst) < 0 {
		return fmt.Errorf("config: finding_severity_first %q is not one of %v", c.FindingSeverityFirst, Severities)
	}
	if c.IntegrationMethod != "merge" && c.IntegrationMethod != "rebase" {
		return fmt.Errorf("config: integration_method must be merge or rebase")
	}
	return nil
}

func (c Config) duration(s string) time.Duration {
	d, _ := time.ParseDuration(s)
	return d
}

// Get returns the value of a dotted key as JSON ("" is the whole configuration).
func (c Config) Get(key string) (string, error) {
	tree, err := toTree(c)
	if err != nil {
		return "", err
	}
	v := any(tree)
	if key != "" {
		for _, part := range strings.Split(key, ".") {
			m, ok := v.(map[string]any)
			if !ok {
				return "", fmt.Errorf("config: %s: not found", key)
			}
			if v, ok = m[part]; !ok {
				return "", fmt.Errorf("config: %s: not found", key)
			}
		}
	}
	b, err := json.MarshalIndent(v, "", "  ")
	return string(b), err
}

// Set returns a copy of the configuration with a dotted key set. The value is JSON when it parses as JSON, else a
// string. The result must validate.
func (c Config) Set(key, value string) (Config, error) {
	tree, err := toTree(c)
	if err != nil {
		return c, err
	}
	var v any
	if err := json.Unmarshal([]byte(value), &v); err != nil {
		v = value
	}
	parts := strings.Split(key, ".")
	m := tree
	for _, part := range parts[:len(parts)-1] {
		next, ok := m[part].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[part] = next
		}
		m = next
	}
	m[parts[len(parts)-1]] = v
	b, err := json.Marshal(tree)
	if err != nil {
		return c, err
	}
	var out Config
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return c, fmt.Errorf("config: %s: %w", key, err)
	}
	if err := out.Validate(); err != nil {
		return c, err
	}
	return out, nil
}

func toTree(c Config) (map[string]any, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	var tree map[string]any
	return tree, json.Unmarshal(b, &tree)
}

// formatID makes the ID of number n of an item type.
func (c Config) formatID(typ string, n int) string { return fmt.Sprintf(c.IDFormats[typ], n) }

// parseID returns the number of an ID of an item type, or false.
func (c Config) parseID(typ, id string) (int, bool) {
	f := c.IDFormats[typ]
	i := strings.Index(f, "%")
	j := i + 1
	for j < len(f) && f[j] != 'd' {
		j++
	}
	prefix, suffix := f[:i], f[j+1:]
	if !strings.HasPrefix(id, prefix) || !strings.HasSuffix(id, suffix) || len(id) <= len(prefix)+len(suffix) {
		return 0, false
	}
	n, err := strconv.Atoi(id[len(prefix) : len(id)-len(suffix)])
	return n, err == nil
}

func isTaskRole(r string) bool {
	return r == RoleSpec || r == RoleImplementer || r == RoleVerifier || r == RoleHuman
}
