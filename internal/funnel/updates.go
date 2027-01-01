package funnel

// The updates session (question 119). The user starts a session in the project, which has the role inbox, and writes
// "updates". The session calls start_updates, and the service gives it the role updates: it gets the progress reports
// and the done tasks, and it changes nothing. The role is bound as in roles.go, thus a resume keeps it. There is no
// way back: the user ends the session and the reports stop.

// OpStartUpdates makes the session of the caller the updates session.
const OpStartUpdates = "start_updates"

// UpdatesStarted is the answer of start_updates: what the session does from now on.
type UpdatesStarted struct {
	Role  string `json:"role"`
	Every string `json:"progress_report"`
	Brief string `json:"brief"`
	Note  string `json:"note,omitempty"`
}

// StartUpdates is the tool start_updates. Only a session of the role inbox that did no work yet: the session in which
// the user answers questions must not lose its role by a mistake.
func (s *Service) StartUpdates(c Caller) (UpdatesStarted, error) {
	var out UpdatesStarted
	err := s.do(c, OpStartUpdates, func(t *tx) error {
		if s.toolCalls[c.Session] > 1 { // do counted this call
			return refused("this session worked as the inbox already. Tell the user to start a new session in the " +
				"project and to write only: updates")
		}
		t.st.roles[c.Session] = RoleUpdates
		if err := t.st.writeRoles(); err != nil {
			return err
		}
		t.ids = append(t.ids, c.Session)
		out = UpdatesStarted{Role: RoleUpdates, Every: t.cfg().ProgressReport, Brief: brief(t.st.dir, RoleUpdates)}
		if out.Every == "" {
			out.Every = ProgressDefault
		}
		if t.cfg().ProgressEvery() <= 0 {
			out.Note = "The progress reports are off in the settings. Tell the user: the inbox session turns them on " +
				"(\"progress reports each 5 minutes\")."
		}
		return nil
	})
	if err != nil {
		return UpdatesStarted{}, err
	}
	s.NoteSession(SessionInfo{ID: c.Session, Role: RoleUpdates, Project: c.Project})
	return out, nil
}

// Current gives the caller with its role of now. happiest-proxy knows the role of the registration: for a session
// that called start_updates this is the role inbox until the session registers again.
func (s *Service) Current(c Caller) Caller {
	if c.Role == RoleInbox && s.RoleOf(c.Project, c.Session) == RoleUpdates {
		c.Role = RoleUpdates
	}
	return c
}

// ofUser tells if the user started the sessions of the role and talks to them.
func ofUser(role string) bool { return role == RoleInbox || role == RoleUpdates }
