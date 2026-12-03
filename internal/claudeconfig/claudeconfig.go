// Package claudeconfig carries the Claude configuration of a user into the session pods (plan 02, "Claude
// configuration"; question 16): skills, agents, commands, output styles and CLAUDE.md. Not settings.json: its hooks and
// MCP servers refer to the laptop.
//
// The files go into one ConfigMap, happiest-claude-config, in the namespace of the user. ConfigMap keys cannot hold a
// path, thus the keys are f0, f1, … and the key "index.json" maps each key to its path. Nix makes the ConfigMap from a
// directory (lib.mkK3sManifest, claudeConfig), or `happiest mirror-claude-config` from ~/.claude of the laptop.
//
// The session pod mounts the ConfigMap read-only at /etc/happiest/claude-config. acp-bridge copies the files into
// CLAUDE_CONFIG_DIR before the agent starts (Install); it removes the files of an earlier copy that the ConfigMap no
// longer has. Other files in CLAUDE_CONFIG_DIR stay.
package claudeconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

// ConfigMapName is the name of the ConfigMap in the namespace of each user.
const ConfigMapName = "happiest-claude-config"

// IndexKey is the key of the map from keys to paths.
const IndexKey = "index.json"

// MountPath is where a session pod mounts the ConfigMap.
const MountPath = "/etc/happiest/claude-config"

// managedFile is the list of the files of the last Install, in CLAUDE_CONFIG_DIR.
const managedFile = ".happiest-managed.json"

// Tops are the parts of a Claude configuration directory that are copied.
var Tops = []string{"skills", "agents", "commands", "output-styles", "CLAUDE.md"}

// MaxBytes limits the size of all files (a ConfigMap has at most 1 MiB).
const MaxBytes = 900 << 10

// Collect reads the files of the parts Tops of dir. Symlinks are followed. Files that are not UTF-8 text are left out
// and reported in skipped.
func Collect(dir string) (files map[string]string, skipped []string, err error) {
	files = map[string]string{}
	total := 0
	for _, top := range Tops {
		root := filepath.Join(dir, top)
		if _, err := os.Stat(root); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		err := walk(root, top, func(rel string, data []byte) error {
			if !utf8.Valid(data) {
				skipped = append(skipped, rel)
				return nil
			}
			total += len(data)
			if total > MaxBytes {
				return fmt.Errorf("claudeconfig: the files are larger than %d KiB (a ConfigMap has 1 MiB)", MaxBytes>>10)
			}
			files[rel] = string(data)
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}
	return files, skipped, nil
}

// walk visits the files below p (a file or a directory; symlinks followed, at most 20 levels).
func walk(p, rel string, f func(rel string, data []byte) error) error {
	var visit func(p, rel string, depth int) error
	visit = func(p, rel string, depth int) error {
		if depth > 20 {
			return fmt.Errorf("claudeconfig: %s: too deep (a symlink loop?)", p)
		}
		fi, err := os.Stat(p)
		if err != nil {
			return err
		}
		if !fi.IsDir() {
			if !fi.Mode().IsRegular() {
				return nil
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return f(filepath.ToSlash(rel), data)
		}
		entries, err := os.ReadDir(p)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			if err := visit(filepath.Join(p, e.Name()), rel+"/"+e.Name(), depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return visit(p, rel, 0)
}

// Data gives the data of the ConfigMap for files (path -> content).
func Data(files map[string]string) map[string]string {
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	data := map[string]string{}
	index := map[string]string{}
	for i, p := range paths {
		k := fmt.Sprintf("f%d", i)
		data[k] = files[p]
		index[k] = p
	}
	b, _ := json.Marshal(index)
	data[IndexKey] = string(b)
	return data
}

// ConfigMap gives the ConfigMap for the namespace ns.
func ConfigMap(ns, user string, files map[string]string) map[string]any {
	return map[string]any{
		"apiVersion": "v1",
		"kind":       "ConfigMap",
		"metadata": map[string]any{
			"name":      ConfigMapName,
			"namespace": ns,
			"labels": map[string]any{
				"app.kubernetes.io/name":      "happiest",
				"app.kubernetes.io/component": "claude-config",
				"happiest.dev/user":           user,
			},
		},
		"data": Data(files),
	}
}

// validPath is true for a relative path below one of Tops, without "..".
func validPath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || filepath.Clean(p) != p {
		return false
	}
	for _, part := range strings.Split(p, "/") {
		if part == ".." || part == "." || part == "" {
			return false
		}
	}
	top, _, _ := strings.Cut(p, "/")
	for _, t := range Tops {
		if t == top {
			return true
		}
	}
	return false
}

// Install copies the files of the mounted ConfigMap src into dst (CLAUDE_CONFIG_DIR). Without src (no ConfigMap) it
// only removes the files of an earlier Install. It gives the number of copied files.
func Install(src, dst string) (int, error) {
	var index map[string]string
	b, err := os.ReadFile(filepath.Join(src, IndexKey))
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return 0, err
	default:
		if err := json.Unmarshal(b, &index); err != nil {
			return 0, fmt.Errorf("claudeconfig: %s: %w", IndexKey, err)
		}
	}
	var old []string
	if b, err := os.ReadFile(filepath.Join(dst, managedFile)); err == nil {
		_ = json.Unmarshal(b, &old)
	}
	now := map[string]bool{}
	var managed []string
	for k, p := range index {
		if !validPath(p) {
			return 0, fmt.Errorf("claudeconfig: bad path %q", p)
		}
		data, err := os.ReadFile(filepath.Join(src, k))
		if err != nil {
			return 0, err
		}
		target := filepath.Join(dst, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return 0, err
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return 0, err
		}
		now[p] = true
		managed = append(managed, p)
	}
	for _, p := range old {
		if !now[p] && validPath(p) {
			_ = os.Remove(filepath.Join(dst, filepath.FromSlash(p)))
		}
	}
	sort.Strings(managed)
	b, _ = json.Marshal(managed)
	if err := os.WriteFile(filepath.Join(dst, managedFile), b, 0o644); err != nil {
		return 0, err
	}
	return len(managed), nil
}
