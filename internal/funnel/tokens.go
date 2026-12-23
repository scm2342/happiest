package funnel

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// The tokens of a project and their cost (plan 06, "The budget"; question 98): happiest-proxy reads the usage from
// each model answer, and the service counts it for the project, the role, the model and the task of the session.
// The cost is the number of tokens times the list prices of the provider, also for a subscription.

// TokenUse is the usage of one model answer.
type TokenUse struct {
	// Input is the input that the provider did not read from the cache and did not write to it.
	Input  int64 `json:"input"`
	Output int64 `json:"output"`
	// CacheRead is the input from the cache. CacheWrite is the input to the cache with the lifetime of 5 minutes,
	// CacheWrite1h with the lifetime of 1 hour.
	CacheRead    int64 `json:"cache_read,omitempty"`
	CacheWrite   int64 `json:"cache_write,omitempty"`
	CacheWrite1h int64 `json:"cache_write_1h,omitempty"`
}

// Spent is a sum of model answers.
type Spent struct {
	TokenUse
	Requests int64 `json:"requests"`
	// Micro is the cost in millionths of a dollar. Cost is the same in dollars, for the answers of the tools.
	Micro int64   `json:"micro"`
	Cost  float64 `json:"cost"`
}

func (a *Spent) add(u TokenUse, micro int64) {
	a.Input += u.Input
	a.Output += u.Output
	a.CacheRead += u.CacheRead
	a.CacheWrite += u.CacheWrite
	a.CacheWrite1h += u.CacheWrite1h
	a.Requests++
	a.Micro += micro
	a.Cost = dollars(a.Micro)
}

func dollars(micro int64) float64 { return math.Round(float64(micro)/1e4) / 100 }

// Spend is the count of one project. It is a file next to the state repositories (not in git: it changes with each
// model answer).
type Spend struct {
	Total  Spent            `json:"total"`
	Roles  map[string]Spent `json:"roles,omitempty"`
	Models map[string]Spent `json:"models,omitempty"`
	// Tasks has the answers for a session that held the task at that time.
	Tasks map[string]Spent `json:"tasks,omitempty"`
	// Unpriced are the models without a price in the table; their cost is the cost of the most expensive model.
	Unpriced []string `json:"unpriced,omitempty"`
}

// Price is the list price of a model in dollars for one million tokens.
type Price struct {
	Input  float64 `json:"input"`
	Output float64 `json:"output"`
	// CacheRead: 0 is a tenth of Input. A write to the cache costs 1.25 times Input (5 minutes) or 2 times Input
	// (1 hour).
	CacheRead float64 `json:"cache_read,omitempty"`
	// LongOver: a request with more input tokens than this has the prices LongInput and LongOutput (0: no such
	// prices).
	LongOver   int64   `json:"long_over,omitempty"`
	LongInput  float64 `json:"long_input,omitempty"`
	LongOutput float64 `json:"long_output,omitempty"`
}

// Prices are the list prices of the provider on 2026-12-23, for the start of a model ID. The longest start that
// fits is the price of a model. Config.Prices adds to the table and replaces entries of it.
var Prices = map[string]Price{
	"claude-fable-5-2":  {Input: 8, Output: 40, CacheRead: 0.20},
	"claude-mythos-5-2": {Input: 8, Output: 40, CacheRead: 0.20},
	"claude-fable-5-1":  {Input: 10, Output: 50, CacheRead: 0.25},
	"claude-mythos-5-1": {Input: 10, Output: 50, CacheRead: 0.25},
	"claude-fable-5":    {Input: 10, Output: 50},
	"claude-mythos-5":   {Input: 10, Output: 50},
	"claude-opus-5-5":   {Input: 4, Output: 20, CacheRead: 0.20},
	"claude-opus-5":     {Input: 5, Output: 25},
	"claude-opus-4":     {Input: 5, Output: 25},
	"claude-sonnet-5-5": {Input: 2, Output: 10, CacheRead: 0.10},
	"claude-sonnet-5":   {Input: 2, Output: 10},
	"claude-sonnet-4":   {Input: 3, Output: 15},
	"claude-haiku-5-5":  {Input: 0.10, Output: 0.50, LongOver: 100_000, LongInput: 0.50, LongOutput: 2.50},
	"claude-haiku-4-5":  {Input: 1, Output: 5},
}

// priceOf gives the price of a model: the longest start of its ID in extra, then in Prices. known is false for a
// model without a price; its price is the highest input price of the table, so that a budget does not count too
// little.
func priceOf(model string, extra map[string]Price) (p Price, known bool) {
	best := -1
	for _, table := range []map[string]Price{extra, Prices} {
		for start, v := range table {
			if strings.HasPrefix(model, start) && len(start) > best {
				p, best = v, len(start)
			}
		}
		if best >= 0 {
			return p, true
		}
	}
	for _, v := range Prices {
		if v.Input > p.Input {
			p = v
		}
	}
	return p, false
}

// micro gives the cost of one model answer in millionths of a dollar.
func (p Price) micro(u TokenUse) int64 {
	in, out := p.Input, p.Output
	read := p.CacheRead
	if read == 0 {
		read = in / 10
	}
	if p.LongOver > 0 && u.Input+u.CacheRead+u.CacheWrite+u.CacheWrite1h > p.LongOver {
		read *= p.LongInput / in
		in, out = p.LongInput, p.LongOutput
	}
	// A price is dollars for a million tokens, thus tokens times the price is millionths of a dollar.
	c := float64(u.Input)*in + float64(u.Output)*out + float64(u.CacheRead)*read +
		float64(u.CacheWrite)*in*1.25 + float64(u.CacheWrite1h)*in*2
	return int64(math.Round(c))
}

func (s *Service) spendPath(project string) string {
	return filepath.Join(s.stateDir, ".tokens", project+".json")
}

// spendOf gives the count of a project; it reads the file at the first call.
func (s *Service) spendOf(project string) *Spend {
	if sp, ok := s.spend[project]; ok {
		return sp
	}
	sp := &Spend{}
	if b, err := os.ReadFile(s.spendPath(project)); err == nil {
		if err := json.Unmarshal(b, sp); err != nil {
			// A broken file must not stop the service: the count starts again, and the old file stays for the user.
			_ = os.Rename(s.spendPath(project), s.spendPath(project)+".broken")
			sp = &Spend{}
		}
	}
	s.spend[project] = sp
	return sp
}

func (s *Service) writeSpend(project string, sp *Spend) error {
	b, err := json.MarshalIndent(sp, "", "  ")
	if err != nil {
		return err
	}
	path := s.spendPath(project)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o640); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// RecordTokens counts the usage of one model answer of a session (happiest-proxy). A session without a project of
// the work funnel is not counted.
func (s *Service) RecordTokens(session, model string, u TokenUse) error {
	if u == (TokenUse{}) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	info, ok := s.info[session]
	if !ok || info.Project == "" {
		return nil
	}
	st, err := s.open(info.Project)
	if err != nil {
		return err
	}
	now := s.now()
	before := s.budgetStop(st, now) != nil
	price, known := priceOf(model, st.cfg.Prices)
	micro := price.micro(u)
	sp := s.spendOf(info.Project)
	sp.Total.add(u, micro)
	count := func(m *map[string]Spent, key string) {
		if key == "" {
			return
		}
		if *m == nil {
			*m = map[string]Spent{}
		}
		v := (*m)[key]
		v.add(u, micro)
		(*m)[key] = v
	}
	count(&sp.Roles, info.Role)
	count(&sp.Models, model)
	for _, id := range sortedKeys(st.tasks) {
		t := st.tasks[id]
		if (t.Lease != nil && t.Lease.Session == session) || (t.ReviewLease != nil && t.ReviewLease.Session == session) {
			count(&sp.Tasks, id)
		}
	}
	if !known && model != "" && !contains(sp.Unpriced, model) {
		sp.Unpriced = append(sp.Unpriced, model)
		sort.Strings(sp.Unpriced)
	}
	if !before && s.budgetStop(st, now) != nil {
		s.bump()
	}
	return s.writeSpend(info.Project, sp)
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// costStop says if the cost of the project reached its budget. The stop has no end: the user gives the next amount.
func (s *Service) costStop(st *store) *BudgetStop {
	limit := st.cfg.BudgetCost
	if limit <= 0 {
		return nil
	}
	spent := s.spendOf(st.cfg.Project).Total
	if spent.Micro < int64(math.Round(limit*1e6)) {
		return nil
	}
	return &BudgetStop{Window: BudgetCost, Cost: spent.Cost, CostLimit: limit}
}

// CostBudget is the budget of the cost of a project in the answer of budget.
type CostBudget struct {
	// Limit is the cost at which the agents stop (0: no budget). Left is the rest to the limit.
	Limit float64 `json:"limit"`
	Spent float64 `json:"spent"`
	Left  float64 `json:"left"`
}

// BudgetChange is a change of the budget (the tool budget).
type BudgetChange struct {
	// Window is 5h or 7d with Percent, or cost with Amount (dollars). "" changes nothing.
	Window  string
	Percent int
	Amount  float64
	// Add: Amount is more cost from now (from the limit, or from the cost now when that is higher). Else Amount is
	// the limit; 0 removes it.
	Add bool
	// Tasks: the answer has the count of each task.
	Tasks bool
}

// setCost changes the budget of the cost in a configuration.
func (ch BudgetChange) setCost(cfg *Config, spent Spent) error {
	if ch.Amount < 0 || math.IsNaN(ch.Amount) || math.IsInf(ch.Amount, 0) || ch.Amount > 1e6 {
		return refused("amount %v: a number of dollars from 0 to 1000000", ch.Amount)
	}
	next := math.Round(ch.Amount*100) / 100
	if ch.Add {
		if next == 0 {
			return refused("amount: the cost to add is more than 0")
		}
		next = math.Round((math.Max(cfg.BudgetCost, float64(spent.Micro)/1e6)+next)*100) / 100
	}
	cfg.BudgetCost = next
	return nil
}
