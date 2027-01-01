package funnel

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The role of a session (plan 06, "How a session reaches the service"; question 80). There is one backend entry
// `happiest` in Happier. The service gives the role, not the backend entry:
//
//   - A session of the dispatcher has the role of a ticket. The dispatcher (a trusted local client) gets a ticket
//     for a role and a project, and starts the session with HAPPIEST_FUNNEL_TICKET. happiest-proxy gives the ticket
//     to the service when the session registers.
//   - A session that the user starts in the workspace of a project, without a ticket, has the role inbox. It can take the
//     role updates once (updates.go).
//   - A session outside a project, a probe (no session ID), or a session with a ticket that is not valid has no role.
//
// The role is bound to the Happier session ID and kept in the state repository of the project (sessions/roles.json),
// thus a resume keeps it, also after a restart of the service.

// OpTicket makes a ticket (only the role human: the local socket).
const OpTicket = "ticket"

// TicketTTL is the time in which a ticket is valid.
const TicketTTL = 5 * time.Minute

// rolesPath is the file of the bound roles in the state repository of a project.
const rolesPath = "sessions/roles.json"

// TicketRoles are the roles that a ticket can give: the roles of the sessions of the dispatcher.
var TicketRoles = []string{RoleSpec, RoleImplementer, RoleVerifier}

type ticket struct {
	role, project string
	expires       time.Time
}

// MakeTicket gives a new ticket for a role in the project of the caller. Only the role human (the dispatcher, the
// terminal). The ticket is valid for TicketTTL, and only once.
func (s *Service) MakeTicket(c Caller, role string) (string, error) {
	if c.Role != RoleHuman {
		return "", refused("only a trusted local client makes a ticket")
	}
	if !slices.Contains(TicketRoles, role) {
		return "", refused("a ticket for the role %q (spec, implementer or verifier)", role)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.open(c.Project); err != nil {
		return "", err
	}
	now := s.now()
	for v, t := range s.tickets {
		if !now.Before(t.expires) {
			delete(s.tickets, v)
		}
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	v := hex.EncodeToString(b)
	s.tickets[v] = ticket{role: role, project: c.Project, expires: now.Add(TicketTTL)}
	return v, nil
}

// BindSession gives the role of a session that registers (happiest-proxy calls it before it answers the launcher).
// note says why, for the log. The result is "" for a probe, a session outside a project, and a session with a ticket
// that is not valid. A session that has a role keeps it (a resume); a ticket is then not used.
func (s *Service) BindSession(user, session, project, tick string) (role, note string, err error) {
	if session == "" {
		return "", "a probe", nil
	}
	if project == "" {
		return "", "not in a workspace", nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.open(project)
	if err != nil {
		return "", "not a project", nil
	}
	if r, ok := st.roles[session]; ok {
		s.info[session] = SessionInfo{ID: session, Role: r, Project: project}
		s.markRegistered(session)
		return r, "bound before", nil
	}
	switch {
	case tick != "":
		t, ok := s.tickets[tick]
		delete(s.tickets, tick)
		switch {
		case !ok:
			return "", "unknown or used ticket", nil
		case !s.now().Before(t.expires):
			return "", "expired ticket", nil
		case t.project != project:
			return "", "ticket of another project", nil
		}
		role, note = t.role, "ticket"
	default:
		role, note = RoleInbox, "started by the user"
	}
	st.roles[session] = role
	if err := st.writeRoles(); err != nil {
		_ = st.rollback()
		return "", "", err
	}
	if err := st.commit("bind", []string{session}, Caller{User: user, Session: session, Role: role, Project: project}); err != nil {
		_ = st.rollback()
		return "", "", err
	}
	s.info[session] = SessionInfo{ID: session, Role: role, Project: project}
	s.markRegistered(session)
	return role, note, nil
}

// markRegistered: the bind is a part of the registration in happiest-proxy, thus the session is registered at once
// (as SessionRegistered). Else the dispatcher sees, between the bind and the event "registered", a session with a
// role that is not registered, and starts a second session. The caller holds s.mu.
func (s *Service) markRegistered(session string) {
	s.registered[session] = true
	s.lastSeen[session] = s.now()
	delete(s.goneAt, session)
	s.bump()
}

// RoleOf gives the bound role of a session in a project ("" if it has none).
func (s *Service) RoleOf(project, session string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.open(project)
	if err != nil {
		return ""
	}
	return st.roles[session]
}

// SessionRole gives the role that a session has or had in any project, also for a prefix of the session ID
// (question 69: happiest-proxy refuses a tool of Happier whose target is such a session). "" for none.
func (s *Service) SessionRole(id string) (string, error) {
	role, _, err := s.SessionRoleIn(id)
	return role, err
}

// SessionRoleIn is SessionRole with the project of the session.
func (s *Service) SessionRoleIn(id string) (role, project string, err error) {
	if id == "" {
		return "", "", errors.New("no session ID")
	}
	projects, err := s.Projects()
	if err != nil {
		return "", "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range projects {
		st, err := s.open(p)
		if err != nil {
			return "", "", fmt.Errorf("project %s: %w", p, err)
		}
		for _, sess := range sortedKeys(st.roles) {
			if strings.HasPrefix(sess, id) && st.roles[sess] != "" {
				return st.roles[sess], p, nil
			}
		}
	}
	return "", "", nil
}

// archivedPath is the file of the sessions that the dispatcher archived in Happier.
const archivedPath = "sessions/archived.json"

func (st *store) loadArchived() error {
	st.archived = map[string]bool{}
	b, err := os.ReadFile(filepath.Join(st.dir, archivedPath))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	var ids []string
	if err := json.Unmarshal(b, &ids); err != nil {
		return err
	}
	for _, id := range ids {
		st.archived[id] = true
	}
	return nil
}

func (st *store) writeArchived() error {
	b, err := json.MarshalIndent(sortedKeys(st.archived), "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(st.dir, "sessions"), 0o750); err != nil {
		return err
	}
	st.dirty[archivedPath] = true
	return os.WriteFile(filepath.Join(st.dir, archivedPath), append(b, '\n'), 0o640)
}

func (st *store) loadRoles() error {
	if err := st.loadArchived(); err != nil {
		return fmt.Errorf("%s: %w", archivedPath, err)
	}
	st.roles = map[string]string{}
	b, err := os.ReadFile(filepath.Join(st.dir, rolesPath))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return json.Unmarshal(b, &st.roles)
}

func (st *store) writeRoles() error {
	b, err := json.MarshalIndent(st.roles, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(st.dir, "sessions"), 0o750); err != nil {
		return err
	}
	st.dirty[rolesPath] = true
	return os.WriteFile(filepath.Join(st.dir, rolesPath), append(b, '\n'), 0o640)
}
