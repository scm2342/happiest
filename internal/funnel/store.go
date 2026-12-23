package funnel

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// The layout of the state repository of a project (plan 06, "The service"; the defaults of "Files of the state"):
//
//	config/project.yaml   the configuration (JSON, valid YAML)
//	tasks/<id>.md         one file for each item: a JSON frontmatter between two lines "---", then the body
//	questions/<id>.md
//	releases/<id>.md
const (
	configPath = "config/project.yaml"
)

var dirOf = map[string]string{TypeTask: "tasks", TypeQuestion: "questions", TypeRelease: "releases"}

var projectName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

// store is the state repository of one project. Only the Service writes it.
type store struct {
	dir       string
	cfg       Config
	tasks     map[string]*Task
	questions map[string]*Question
	releases  map[string]*Release
	// roles are the bound roles of the sessions (roles.go).
	roles map[string]string
	// archived are the sessions that the dispatcher archived in Happier (roles.go).
	archived map[string]bool
	dirty    map[string]bool
}

func (s *store) git(args ...string) (string, error) {
	base := []string{"-C", s.dir, "-c", "user.name=happiest-funnel", "-c", "user.email=happiest-funnel@localhost",
		"-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null",
		// The automatic gc and maintenance run in the foreground: a detached gc writes into the repository after the
		// operation (a test cleanup failed on it), and it would race with the next operation.
		"-c", "gc.autoDetach=false", "-c", "maintenance.autoDetach=false"}
	cmd := exec.Command("git", append(base, args...)...)
	// No system or global configuration: the result must not depend on the host.
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// initStore makes the state repository of a new project.
func initStore(dir string, cfg Config) (*store, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return nil, fmt.Errorf("project %s exists already", cfg.Project)
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	s := &store{dir: dir, cfg: cfg, tasks: map[string]*Task{}, questions: map[string]*Question{},
		releases: map[string]*Release{}, roles: map[string]string{}, dirty: map[string]bool{}}
	if _, err := s.git("init", "-q"); err != nil {
		return nil, err
	}
	if _, err := s.git("symbolic-ref", "HEAD", "refs/heads/main"); err != nil {
		return nil, err
	}
	for _, d := range dirOf {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o750); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(dir, d, ".keep"), nil, 0o640); err != nil {
			return nil, err
		}
		s.dirty[filepath.Join(d, ".keep")] = true
	}
	if err := s.writeConfig(); err != nil {
		return nil, err
	}
	return s, nil
}

// openStore reads the state repository of a project.
func openStore(dir string) (*store, error) {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return nil, fmt.Errorf("no project at %s (run init first)", dir)
	}
	s := &store{dir: dir}
	return s, s.load()
}

func (s *store) load() error {
	s.tasks, s.questions, s.releases, s.dirty = map[string]*Task{}, map[string]*Question{}, map[string]*Release{}, map[string]bool{}
	b, err := os.ReadFile(filepath.Join(s.dir, configPath))
	if err != nil {
		return err
	}
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		return fmt.Errorf("%s: %w", configPath, err)
	}
	s.cfg = cfg
	if err := s.loadRoles(); err != nil {
		return fmt.Errorf("%s: %w", rolesPath, err)
	}
	for typ, d := range dirOf {
		entries, err := os.ReadDir(filepath.Join(s.dir, d))
		if errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".md") {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(s.dir, d, e.Name()))
			if err != nil {
				return err
			}
			front, body, err := splitFront(raw)
			if err != nil {
				return fmt.Errorf("%s/%s: %w", d, e.Name(), err)
			}
			switch typ {
			case TypeTask:
				var t Task
				if err := json.Unmarshal(front, &t); err != nil {
					return fmt.Errorf("%s/%s: %w", d, e.Name(), err)
				}
				t.Body = body
				s.tasks[t.ID] = &t
			case TypeQuestion:
				var q Question
				if err := json.Unmarshal(front, &q); err != nil {
					return fmt.Errorf("%s/%s: %w", d, e.Name(), err)
				}
				q.Body = body
				s.questions[q.ID] = &q
			case TypeRelease:
				var r Release
				if err := json.Unmarshal(front, &r); err != nil {
					return fmt.Errorf("%s/%s: %w", d, e.Name(), err)
				}
				r.Body = body
				s.releases[r.ID] = &r
			}
		}
	}
	return nil
}

func splitFront(raw []byte) ([]byte, string, error) {
	text := string(raw)
	if !strings.HasPrefix(text, "---\n") {
		return nil, "", errors.New("no frontmatter")
	}
	rest := text[4:]
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		return nil, "", errors.New("frontmatter has no end")
	}
	return []byte(rest[:end]), strings.TrimPrefix(rest[end+5:], "\n"), nil
}

func (s *store) writeConfig() error {
	b, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(s.dir, "config"), 0o750); err != nil {
		return err
	}
	s.dirty[configPath] = true
	return os.WriteFile(filepath.Join(s.dir, configPath), append(b, '\n'), 0o640)
}

// put marks an item for the next commit and writes its file.
func (s *store) put(item any) error {
	var typ, id, title, body string
	switch v := item.(type) {
	case *Task:
		typ, id, title, body = TypeTask, v.ID, v.Title, v.Body
	case *Question:
		typ, id, title, body = TypeQuestion, v.ID, v.Text, v.Body
	case *Release:
		typ, id, title, body = TypeRelease, v.ID, "Release "+v.Name, v.Body
	default:
		return fmt.Errorf("unknown item %T", item)
	}
	front, err := json.MarshalIndent(item, "", "  ")
	if err != nil {
		return err
	}
	if body == "" {
		body = "# " + title + "\n"
	}
	rel := filepath.Join(dirOf[typ], id+".md")
	s.dirty[rel] = true
	content := "---\n" + string(front) + "\n---\n\n" + body
	return os.WriteFile(filepath.Join(s.dir, rel), []byte(content), 0o640)
}

// commit makes one commit for the files of one operation, with the identity of the caller in the trailers. It does
// nothing when no file changed.
func (s *store) commit(op string, ids []string, c Caller) error {
	if len(s.dirty) == 0 {
		return nil
	}
	paths := make([]string, 0, len(s.dirty))
	for p := range s.dirty {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	if _, err := s.git(append([]string{"add", "-A", "--"}, paths...)...); err != nil {
		return err
	}
	if out, err := s.git("status", "--porcelain"); err != nil {
		return err
	} else if strings.TrimSpace(out) == "" {
		s.dirty = map[string]bool{}
		return nil
	}
	subject := op
	if len(ids) > 0 {
		subject += ": " + strings.Join(ids, ", ")
	}
	trailers := fmt.Sprintf("Funnel-Session: %s\nFunnel-Role: %s\nFunnel-User: %s", c.Session, c.Role, c.User)
	if _, err := s.git("commit", "-q", "-m", subject, "-m", trailers); err != nil {
		return err
	}
	s.dirty = map[string]bool{}
	return nil
}

// rollback drops the changes of a failed operation: the files and the memory go back to the last commit.
func (s *store) rollback() error {
	if _, err := s.git("reset", "-q", "--hard", "HEAD"); err != nil {
		return err
	}
	if _, err := s.git("clean", "-q", "-fd"); err != nil {
		return err
	}
	return s.load()
}

// nextID gives a new ID of an item type. The service never deletes an item, thus the highest number in use plus one
// never gives a number again.
func (s *store) nextID(typ string) string {
	n := s.cfg.FirstNumbers[typ]
	check := func(id string) {
		if v, ok := s.cfg.parseID(typ, id); ok && v >= n {
			n = v + 1
		}
	}
	switch typ {
	case TypeTask:
		for id := range s.tasks {
			check(id)
		}
	case TypeQuestion:
		for id := range s.questions {
			check(id)
		}
	case TypeRelease:
		for id := range s.releases {
			check(id)
		}
	}
	return s.cfg.formatID(typ, n)
}
