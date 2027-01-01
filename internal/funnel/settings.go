package funnel

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The tool settings: the session of the user (the role inbox) reads the configuration, and changes the keys that
// cannot weaken a control (question 114). The other keys stay with the terminal: the session reads text of other
// agents and of the repository, and such a text must not take away a check or open a push.

// setting is a key that the tool settings can change. check gets the value after the default was resolved.
type setting struct {
	key, help string
	// shown is the value that counts when the key is not set.
	shown string
	check func(value string) error
}

func intBetween(low, high int) func(string) error {
	return func(v string) error {
		if n, err := strconv.Atoi(v); err != nil || n < low || n > high {
			return refused("%q is not a number from %d to %d", v, low, high)
		}
		return nil
	}
}

// durationFrom accepts a Go duration of low or more, and "off" when off is true.
func durationFrom(low time.Duration, off bool) func(string) error {
	return func(v string) error {
		if off && v == "off" {
			return nil
		}
		if d, err := time.ParseDuration(v); err != nil || d < low {
			more := ""
			if off {
				more = ", or off"
			}
			return refused("%q is not a time of %s or more (for example 5m or 1h)%s", v, low, more)
		}
		return nil
	}
}

// openSettings are the keys that a session of the role inbox can change.
func openSettings() []setting {
	var out []setting
	for _, r := range WorkerRoles {
		out = append(out,
			setting{key: "roles." + r + ".max_sessions", help: "sessions of the role that work at the same time (1 to 10)",
				check: intBetween(1, 10)},
			setting{key: "roles." + r + ".tasks_per_session", help: "tasks before a session ends; 0 is no limit",
				check: intBetween(0, 100)})
	}
	return append(out,
		setting{key: "release_auto", help: "auto mode: true starts the next release when one is complete", check: func(v string) error {
			if v != "true" && v != "false" {
				return refused("release_auto is true or false")
			}
			return nil
		}},
		setting{key: "release_templates", help: "the tasks that the service makes for each release: a JSON list of " +
			`{"title", "role", "when": "active"|"released", "last", "acceptance"}; the new list replaces the old one`},
		setting{key: "progress_report", shown: ProgressDefault, check: durationFrom(time.Minute, true),
			help: "time between the progress reports to the updates session while work runs, or off"},
		setting{key: "archive_sessions", shown: ArchiveDefault, check: durationFrom(time.Minute, true),
			help: "time after which an ended session of an agent goes to the archive of the app, or off"},
		setting{key: "finding_severity_first", shown: "off",
			help: "findings of this severity or higher go first: low, medium, high, critical, or off"},
		setting{key: "leases.grace", help: "time that a task waits for a session that went away", check: durationFrom(time.Minute, false)},
		setting{key: "leases.idle", help: "time without a call after which a session loses its task", check: durationFrom(time.Minute, false)},
		setting{key: "leases.hold", help: "time that a task that came back waits for its earlier session", check: durationFrom(time.Minute, false)},
	)
}

// terminalSettings are the keys that the tool shows and does not change.
var terminalSettings = []string{"release_push", "checks", "blocking_subjects", "integration_method", "integration_branch"}

// Setting is one key with its value.
type Setting struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
	Help  string          `json:"help,omitempty"`
}

// SettingsAnswer is the answer of settings: all keys, or only the changed key.
type SettingsAnswer struct {
	Settings []Setting `json:"settings"`
	// Terminal are the keys that only the user changes, in the terminal.
	Terminal []Setting `json:"only_in_the_terminal,omitempty"`
	Note     string    `json:"note,omitempty"`
}

func (c Config) shown(key, unset string) json.RawMessage {
	v, err := c.Get(key)
	if err != nil || v == `""` {
		b, _ := json.Marshal(unset)
		return b
	}
	return json.RawMessage(v)
}

// otherTool names the tool that changes a key which settings does not change ("": only the terminal).
func otherTool(key string) string {
	first, _, _ := strings.Cut(key, ".")
	switch {
	case first == "push":
		return OpSetPush
	case first == "budget" || first == "budget_cost":
		return OpSetBudget
	case first == "roles" && strings.HasSuffix(key, ".model"):
		return OpSetModel
	case first == "roles" && (strings.HasSuffix(key, ".paused") || strings.HasSuffix(key, ".stopped")):
		return OpPause
	}
	return ""
}

// Settings is the tool settings. Without a key it shows the settings; with a key and a value it changes one key (one
// commit). The value "default" sets the default again.
func (s *Service) Settings(c Caller, key, value string) (SettingsAnswer, error) {
	var out SettingsAnswer
	err := s.do(c, OpSettings, func(t *tx) error {
		list := openSettings()
		if key == "" {
			for _, o := range list {
				out.Settings = append(out.Settings, Setting{Key: o.key, Value: t.cfg().shown(o.key, o.shown), Help: o.help})
			}
			for _, k := range terminalSettings {
				out.Terminal = append(out.Terminal, Setting{Key: k, Value: t.cfg().shown(k, "")})
			}
			out.Note = "Other settings have their own tools: set_model, set_push, pause, budget. A key of " +
				"only_in_the_terminal: the user runs happiest-funnel config set KEY VALUE in the terminal of the machine."
			return nil
		}
		i := slices.IndexFunc(list, func(o setting) bool { return o.key == key })
		if i < 0 {
			if tool := otherTool(key); tool != "" {
				return refused("the tool %s changes %s", tool, key)
			}
			if first, _, _ := strings.Cut(key, "."); slices.Contains(configKeys(), first) {
				return refused("only the user changes %s, in the terminal of the machine: happiest-funnel --project %s "+
					"config set %s VALUE", key, t.cfg().Project, key)
			}
			return refused("no setting %q: call settings without a key for the list", key)
		}
		o := list[i]
		if value == "" {
			out.Settings = []Setting{{Key: key, Value: t.cfg().shown(key, o.shown), Help: o.help}}
			return nil
		}
		if value == "default" {
			value = ""
			if v, err := DefaultConfig(t.cfg().Project, t.cfg().Owner).Get(key); err == nil {
				value = strings.Trim(v, `"`)
			}
		} else if o.check != nil {
			if err := o.check(value); err != nil {
				return err
			}
		}
		if key == "finding_severity_first" && value == "off" {
			value = ""
		}
		cfg, err := t.cfg().Set(key, value)
		if err != nil {
			return refused("%s", err)
		}
		t.st.cfg = cfg
		t.ids = append(t.ids, "config")
		if err := t.st.writeConfig(); err != nil {
			return err
		}
		out.Settings = []Setting{{Key: key, Value: cfg.shown(key, o.shown)}}
		out.Note = "The setting counts from now."
		if key == "release_templates" {
			out.Note = "The list counts for each release that starts after this. A release that is active keeps its tasks."
		}
		return nil
	})
	return out, err
}

// configKeys are the first parts of the keys of the configuration, also of the keys that are not set.
func configKeys() []string {
	tree, err := toTree(DefaultConfig("p", "o"))
	if err != nil {
		return nil
	}
	return append(sortedKeys(tree), "publish_dir", "prices")
}

// Text is a string argument that also accepts another JSON value (a number, true, a list): it keeps its JSON text.
type Text string

// UnmarshalJSON implements json.Unmarshaler.
func (x *Text) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*x = Text(s)
		return nil
	}
	if !json.Valid(b) {
		return fmt.Errorf("the value is not JSON")
	}
	*x = Text(b)
	return nil
}
