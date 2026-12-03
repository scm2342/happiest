package claudeconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// From a ~/.claude to the ConfigMap to CLAUDE_CONFIG_DIR: only the parts Tops; settings.json stays on the laptop.
func TestCollectAndInstall(t *testing.T) {
	home := t.TempDir()
	write(t, home, "CLAUDE.md", "# me")
	write(t, home, "skills/a/SKILL.md", "skill a")
	write(t, home, "skills/a/scripts/run.sh", "echo a")
	write(t, home, "agents/r.md", "agent r")
	write(t, home, "settings.json", `{"hooks":{}}`)
	write(t, home, "skills/.hidden", "x")
	write(t, home, "commands/bin", "\xff\xfe")
	if err := os.Symlink(filepath.Join(home, "agents/r.md"), filepath.Join(home, "agents/link.md")); err != nil {
		t.Fatal(err)
	}
	files, skipped, err := Collect(home)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"CLAUDE.md", "agents/link.md", "agents/r.md", "skills/a/SKILL.md", "skills/a/scripts/run.sh"}
	if len(files) != len(want) {
		t.Fatalf("files %v", files)
	}
	for _, w := range want {
		if _, ok := files[w]; !ok {
			t.Errorf("missing %s", w)
		}
	}
	if len(skipped) != 1 || skipped[0] != "commands/bin" {
		t.Errorf("skipped %v", skipped)
	}

	// The mounted ConfigMap: one file for each key.
	src := t.TempDir()
	for k, v := range Data(files) {
		write(t, src, k, v)
	}
	dst := t.TempDir()
	write(t, dst, "projects/x.jsonl", "session data")
	n, err := Install(src, dst)
	if err != nil || n != len(want) {
		t.Fatalf("install: %d %v", n, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "skills/a/SKILL.md")); string(b) != "skill a" {
		t.Errorf("skill: %q", b)
	}

	// A file goes away from the ConfigMap: the next Install removes it; other files stay.
	delete(files, "agents/r.md")
	src2 := t.TempDir()
	for k, v := range Data(files) {
		write(t, src2, k, v)
	}
	write(t, dst, "agents/own.md", "made in the session")
	if _, err := Install(src2, dst); err != nil {
		t.Fatal(err)
	}
	for p, exists := range map[string]bool{"agents/r.md": false, "agents/own.md": true, "projects/x.jsonl": true,
		"CLAUDE.md": true} {
		if _, err := os.Stat(filepath.Join(dst, p)); (err == nil) != exists {
			t.Errorf("%s: exists %v, want %v", p, err == nil, exists)
		}
	}
	// No ConfigMap: the managed files go.
	if n, err := Install(filepath.Join(t.TempDir(), "none"), dst); err != nil || n != 0 {
		t.Fatalf("no ConfigMap: %d %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(dst, "CLAUDE.md")); err == nil {
		t.Error("CLAUDE.md stays without ConfigMap")
	}
}

func TestInstallRefusesBadPaths(t *testing.T) {
	for _, p := range []string{"../x", "/etc/passwd", "skills/../../x", "settings.json", "skills//a", ""} {
		src := t.TempDir()
		write(t, src, IndexKey, `{"f0":"`+p+`"}`)
		write(t, src, "f0", "x")
		if _, err := Install(src, t.TempDir()); err == nil || !strings.Contains(err.Error(), "bad path") {
			t.Errorf("%q: %v", p, err)
		}
	}
}
