package proxy

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/scm2342/happiest/internal/funnel"
	"github.com/scm2342/happiest/internal/workspace"
)

// The table of the MCP tools of Happier (plan 02, "MCP"; questions 38 and 69). Each tool of the pinned Happier
// (0.2.28) has a class, and the class gives the check of the proxy. A tool that is not in the table is refused: an
// update of Happier with a new tool fails the check mcp-tool-table (nix/checks.nix) until the tool has a class.
//
// Which of the tools Happier shows depends on the action settings of the account; the table has all of them.

// The classes.
const (
	// classNone: the tool does not name another session (the own session, or information without a session).
	classNone = "none"
	// classRead: the tool reads a session (sessionId; empty is the own session). The target is not a session with
	// a role of the work funnel.
	classRead = "read"
	// classControl: the tool changes a session or sends to it. The target is the own session, or a session that
	// never had a role.
	classControl = "control"
	// classSpawn: the tool starts a session or an agent run. The target backend is on the list mcpSpawnBackends;
	// the proxy removes the fields of the caller that set the environment or the runtime (removedSpawnFields).
	classSpawn = "spawn"
	// classRefused: the proxy refuses the tool (it runs any action, changes the default target, or changes the
	// account or a machine).
	classRefused = "refused"
)

// titleTool changes the title of the own session. A title of a session of the role inbox starts with inboxTitle, so
// that the list of the app shows the type of each session of the work funnel (question 117).
const (
	titleTool  = "change_title"
	inboxTitle = "inbox: "
)

type toolSpec struct {
	class string
	// notOwn: the tool must not have the own session as its target (an agent answers the permission requests of
	// its own session).
	notOwn bool
	// why is the reason of a refused tool.
	why string
}

var happierTools = map[string]toolSpec{
	// classNone
	"change_title":                           {class: classNone},
	"action_spec_search":                     {class: classNone},
	"action_spec_get":                        {class: classNone},
	"agents_backends_list":                   {class: classNone},
	"agents_models_list":                     {class: classNone},
	"agents_session_modes_list":              {class: classNone},
	"agents_config_options_list":             {class: classNone},
	"sessions_spawn_profiles_list":           {class: classNone},
	"sessions_spawn_connected_services_list": {class: classNone},
	"sessions_spawn_mcp_servers_preview":     {class: classNone},
	"session_list":                           {class: classNone},
	"memory_search":                          {class: classNone},
	"account_plan_get":                       {class: classNone},
	"billing_refresh":                        {class: classNone},
	"machines_localHistory_status_get":       {class: classNone},
	"machines_localHistory_due_list":         {class: classNone},
	// Since Happier 0.2.28: lists of the account without a session target, as session_list.
	"machines_list":     {class: classNone},
	"paths_list_recent": {class: classNone},
	// classRead
	"action_options_resolve":             {class: classRead},
	"execution_run_list":                 {class: classRead},
	"execution_run_get":                  {class: classRead},
	"execution_run_wait":                 {class: classRead},
	"session_status_get":                 {class: classRead},
	"session_work_state_get":             {class: classRead},
	"session_goal_get":                   {class: classRead},
	"session_vendor_plugin_catalog_list": {class: classRead},
	"session_skill_catalog_list":         {class: classRead},
	"session_history_get":                {class: classRead},
	"session_transcript_get":             {class: classRead},
	"session_events_get":                 {class: classRead},
	"session_wait_idle":                  {class: classRead},
	"session_activity_get":               {class: classRead},
	"session_messages_recent_get":        {class: classRead},
	"memory_get_window":                  {class: classRead},
	"memory_ensure_up_to_date":           {class: classRead},
	// classControl
	"session_title_set":                        {class: classControl},
	"session_goal_set":                         {class: classControl},
	"session_goal_clear":                       {class: classControl},
	"session_message_send":                     {class: classControl},
	"session_stop":                             {class: classControl},
	"session_permission_mode_set":              {class: classControl},
	"session_model_set":                        {class: classControl},
	"session_config_option_set":                {class: classControl},
	"session_archive":                          {class: classControl},
	"session_unarchive":                        {class: classControl},
	"session_usage_limit_wait_resume_enable":   {class: classControl},
	"session_usage_limit_wait_resume_cancel":   {class: classControl},
	"session_usage_limit_check_now":            {class: classControl},
	"session_usage_limit_consume_reset_credit": {class: classControl},
	"execution_run_send":                       {class: classControl},
	"execution_run_stop":                       {class: classControl},
	"session_permission_respond":               {class: classControl, notOwn: true},
	"session_user_action_answer":               {class: classControl, notOwn: true},
	// classSpawn
	"session_spawn_new":        {class: classSpawn},
	"execution_run_start":      {class: classSpawn},
	"review_start":             {class: classSpawn},
	"subagents_plan_start":     {class: classSpawn},
	"subagents_delegate_start": {class: classSpawn},
	"voice_agent_start":        {class: classSpawn},
	// classRefused
	"action_execute":                      {class: classRefused, why: "it runs any action without the checks of its tool"},
	"execution_run_action":                {class: classRefused, why: "it runs any action of a run without the checks of its tool"},
	"session_target_primary_set":          {class: classRefused, why: "it changes the default target of the tools"},
	"session_target_tracked_set":          {class: classRefused, why: "it changes the default targets of the tools"},
	"supporter_ring_set":                  {class: classRefused, why: "it changes the account"},
	"machines_localHistory_retention_set": {class: classRefused, why: "it changes the history of a machine"},
	"machines_localHistory_keep":          {class: classRefused, why: "it changes the history of a machine"},
	"machines_localHistory_letGo":         {class: classRefused, why: "it deletes the history of a machine"},
}

// removedSpawnFields are the fields of a spawn that the proxy removes: the environment variables, the profile (it
// can have environment variables) and the runtime of the caller.
var removedSpawnFields = []string{"environmentVariables", "profileId", "agentRuntimeDescriptorV1", "terminal",
	"experimentalCodexAcp", "codexBackendMode", "windowsRemoteSessionLaunchMode", "windowsRemoteSessionConsole",
	"windowsTerminalWindowName"}

// DefaultSpawnBackends is the default of mcpSpawnBackends: the backend entry of happiest (question 81).
var DefaultSpawnBackends = []string{"happiest"}

// HappierToolNames are the tools of the table, sorted (happiest-proxy --print-mcp-tools; the check mcp-tool-table).
func HappierToolNames() []string {
	out := make([]string, 0, len(happierTools))
	for n := range happierTools {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// toolVisible: tools/list shows the tool.
func toolVisible(name string, allowed map[string]bool) bool {
	spec, ok := happierTools[name]
	return ok && spec.class != classRefused && (allowed == nil || allowed[name])
}

// checkCall checks one tools/call of the session e. args can change (classSpawn): changed is then true. reason is
// "" when the call is permitted.
func (r *Registry) checkCall(ctx context.Context, e *Entry, allowed map[string]bool, name string, args map[string]any) (changed bool, reason string) {
	spec, ok := happierTools[name]
	switch {
	case !ok:
		return false, "it is not in the table of the MCP tools of happiest"
	case spec.class == classRefused:
		return false, spec.why
	case allowed != nil && !allowed[name]:
		return false, "it is not on the list of the tools of this session; the user can permit it in the happiest configuration"
	}
	if name == titleTool && e != nil && e.Role == funnel.RoleInbox {
		title, _ := args["title"].(string)
		if title = strings.TrimSpace(title); title != "" && !strings.HasPrefix(strings.ToLower(title), "inbox:") {
			args["title"] = inboxTitle + title
			return true, ""
		}
	}
	switch spec.class {
	case classRead:
		return false, r.checkTarget(ctx, e, args["sessionId"], false, true)
	case classControl:
		return false, r.checkTarget(ctx, e, args["sessionId"], spec.notOwn, false)
	case classSpawn:
		return r.checkSpawn(ctx, e, name, args)
	}
	return false, ""
}

// checkTarget checks the session that a tool names. Empty is the own session (Happier then uses the session of the
// MCP server). Another session must not have a role of the work funnel now (the registry) or before (the service);
// a prefix of such a session is refused too.
//
// One exception, only for a tool that reads (read): a session of the role inbox reads the sessions that have or
// had a role in its own project, and no other session.
func (r *Registry) checkTarget(ctx context.Context, e *Entry, v any, notOwn, read bool) string {
	if v == nil {
		v = ""
	}
	id, ok := v.(string)
	if !ok {
		return "its target sessionId is not a string"
	}
	id = strings.TrimSpace(id)
	if id == "" || (e != nil && id == e.ID) {
		if notOwn {
			return "a session cannot answer the requests of its own session"
		}
		return ""
	}
	inbox := read && e != nil && e.Role == funnel.RoleInbox && e.Project != ""
	if role, project := r.roleOfTarget(id); role != "" {
		if inbox && project == e.Project {
			return ""
		}
		return fmt.Sprintf("its target is a session with the role %s of the work funnel", role)
	}
	if r.SessionRole != nil {
		role, err := r.SessionRole(ctx, id)
		if err != nil {
			return "the work funnel did not say whether the target had a role: " + err.Error()
		}
		if role != "" {
			if inbox && r.SessionProject != nil {
				if project, err := r.SessionProject(ctx, id); err == nil && project == e.Project {
					return ""
				}
			}
			return fmt.Sprintf("its target is a session that had the role %s of the work funnel", role)
		}
	}
	if inbox {
		return "its target is not a session of the project " + e.Project + " (the tool sessions of the work funnel lists them)"
	}
	return ""
}

// roleOfTarget is the role and the project of a registered session whose ID is id or starts with id.
func (r *Registry) roleOfTarget(id string) (role, project string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.byPod {
		if e.Role != "" && strings.HasPrefix(e.ID, id) {
			return e.Role, e.Project
		}
	}
	return "", ""
}

// checkSpawn checks a tool of classSpawn: the target backends, the session of a run, and it removes the fields of
// the caller.
func (r *Registry) checkSpawn(ctx context.Context, e *Entry, name string, args map[string]any) (bool, string) {
	backends := r.SpawnBackends
	if backends == nil {
		backends = DefaultSpawnBackends
	}
	listed := func(key string) bool {
		id, ok := strings.CutPrefix(key, "acpBackend:")
		return ok && slices.Contains(backends, id)
	}
	listMsg := fmt.Sprintf("its target must be a backend on the list mcpSpawnBackends (%s), as backendTargetKey "+
		"\"acpBackend:<name>\"", strings.Join(backends, ", "))
	if reason := r.checkSpawnProject(ctx, e, name, args); reason != "" {
		return false, reason
	}
	switch name {
	case "session_spawn_new":
		var keys []string
		for _, f := range []string{"agentId", "backend", "target", "backendTargetKey"} {
			if v, ok := args[f]; ok && v != nil && v != "" {
				s, _ := v.(string)
				if f == "agentId" {
					s = "agent:" + s // a built-in agent, or customAcp without a backend
				}
				keys = append(keys, strings.TrimSpace(s))
			}
		}
		if v, ok := args["backendTarget"]; ok && v != nil {
			keys = append(keys, targetKey(v))
		}
		if len(keys) != 1 || !listed(keys[0]) {
			return false, listMsg + ", in exactly one target field"
		}
		for _, f := range []string{"machineId", "host"} {
			if v, ok := args[f]; ok && v != nil && v != "" {
				return false, "a session starts sessions only on its own machine (remove " + f + ")"
			}
		}
		if v, ok := args["resume"]; ok && v != nil && v != "" {
			if reason := r.checkTarget(ctx, e, v, false, false); reason != "" {
				return false, "resume: " + reason
			}
		}
	case "execution_run_start":
		if !listed(targetKey(args["backendTarget"])) {
			return false, listMsg
		}
	case "subagents_plan_start", "subagents_delegate_start", "voice_agent_start", "review_start":
		field := "backendTargetKeys"
		if name == "review_start" {
			field = "engineIds"
		}
		list, ok := args[field].([]any)
		if !ok || len(list) == 0 {
			return false, listMsg + " (" + field + ")"
		}
		for _, v := range list {
			if s, _ := v.(string); !listed(strings.TrimSpace(s)) {
				return false, listMsg + " (" + field + ")"
			}
		}
	}
	if name != "session_spawn_new" {
		// The run belongs to a session: the own session, or one without a role.
		if reason := r.checkTarget(ctx, e, args["sessionId"], false, false); reason != "" {
			return false, reason
		}
	}
	changed := false
	for _, f := range removedSpawnFields {
		if _, ok := args[f]; ok {
			delete(args, f)
			changed = true
		}
	}
	return changed, ""
}

// checkSpawnProject is the rule of question 80: a session that a tool of Happier starts in a project of the work
// funnel must not get the role inbox. With the work funnel, the proxy refuses each spawn of a session that is in a
// project (its runs and sub-agents start there), and a new session in a project, without a directory, or with a
// relative directory.
func (r *Registry) checkSpawnProject(ctx context.Context, e *Entry, name string, args map[string]any) string {
	if r.IsProject == nil {
		return ""
	}
	isProject := func(ws string) string {
		ok, err := r.IsProject(ctx, ws)
		if err != nil {
			return "the work funnel did not say whether " + ws + " is a project: " + err.Error()
		}
		if ok {
			return "the workspace " + ws + " is a project of the work funnel: a session that a tool starts there " +
				"would get the role inbox (question 80); the user starts sessions in a project"
		}
		return ""
	}
	if e != nil && e.Project != "" {
		if reason := isProject(e.Project); reason != "" {
			return "this session is in a project; " + reason
		}
	}
	if name != "session_spawn_new" {
		return ""
	}
	root := r.WorkspaceRoot
	if root == "" {
		root = "/workspaces"
	}
	dirs := 0
	for _, f := range []string{"directory", "path"} {
		v, ok := args[f]
		if !ok || v == nil || v == "" {
			continue
		}
		dir, _ := v.(string)
		if !strings.HasPrefix(dir, "/") {
			return f + " must be an absolute directory"
		}
		dirs++
		if ws := workspace.Name(root, dir); ws != "" {
			if reason := isProject(ws); reason != "" {
				return reason
			}
		}
	}
	if dirs == 0 {
		return "give the directory of the new session (directory): it must not be in a project of the work funnel"
	}
	return ""
}

// targetKey gives the backendTargetKey of a backendTarget object ("" for another value).
func targetKey(v any) string {
	m, ok := v.(map[string]any)
	if !ok {
		return ""
	}
	switch m["kind"] {
	case "configuredAcpBackend":
		if id, _ := m["backendId"].(string); id != "" {
			return "acpBackend:" + strings.TrimSpace(id)
		}
	case "builtInAgent":
		if id, _ := m["agentId"].(string); id != "" {
			return "agent:" + id
		}
	}
	return ""
}
