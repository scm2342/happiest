package login

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const tok = "sk-ant-oat01-ABCDEFGHIJKLMNOPQRSTUVWXYZ_0123456789-abcdef"

func TestMaskerWholeAndSplit(t *testing.T) {
	for _, chunks := range [][]string{
		{"Your token:\n" + tok + "\nStore it safely.\n"},
		{"Your token:\nsk-a", "nt-oat01-ABCDEFGHIJ", "KLMNOPQRSTUVWXYZ_0123456789-abcdef\nStore it safely.\n"},
		{"Your token:\n" + tok[:30], tok[30:], "\n"},
	} {
		var out bytes.Buffer
		m := &Masker{Out: &out}
		for _, c := range chunks {
			_, _ = m.Write([]byte(c))
		}
		_ = m.Flush()
		if m.Last != tok {
			t.Errorf("chunks %q: Last = %q", chunks, m.Last)
		}
		if strings.Contains(out.String(), "ABCDEFGHIJ") || !strings.Contains(out.String(), "Your token:") {
			t.Errorf("chunks %q: output %q", chunks, out.String())
		}
	}
}

func TestMaskerPassesOtherText(t *testing.T) {
	var out bytes.Buffer
	m := &Masker{Out: &out}
	_, _ = m.Write([]byte("open https://claude.ai/oauth?x=sk-\nnothing here sk"))
	_ = m.Flush()
	if out.String() != "open https://claude.ai/oauth?x=sk-\nnothing here sk" || m.Last != "" {
		t.Fatalf("output %q last %q", out.String(), m.Last)
	}
}

func TestSetupTokenInPTY(t *testing.T) {
	if f, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0); err != nil {
		t.Skipf("no pseudo-terminal here (%v); the Nix check runs this test", err)
	} else {
		f.Close()
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "claude")
	// Writes to its terminal, as Claude Code does; checks that stdout is a terminal.
	script := "#!/bin/sh\n[ -t 1 ] || { echo 'no tty'; exit 3; }\necho 'Open the browser...'\necho '" + tok + "'\necho 'Done.'\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	devnull, _ := os.Open(os.DevNull)
	defer devnull.Close()
	var out bytes.Buffer
	got, err := runSetupToken(context.Background(), Options{Claude: fake, Stdin: devnull, Stdout: &out})
	if err != nil {
		t.Fatal(err)
	}
	if got != tok {
		t.Fatalf("token %q, output %q", got, out.String())
	}
	if strings.Contains(out.String(), "ABCDEFGHIJ") || !strings.Contains(out.String(), "Open the browser") {
		t.Fatalf("output %q", out.String())
	}
}

func TestWriteSecretUsesStdin(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "kubectl")
	script := "#!/bin/sh\necho \"$@\" > " + dir + "/args\ncat > " + dir + "/stdin\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WriteSecret(context.Background(), fake, "happiest", "sven", tok, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(dir + "/args")
	stdin, _ := os.ReadFile(dir + "/stdin")
	if strings.TrimSpace(string(args)) != "apply -f -" || strings.Contains(string(args), tok) {
		t.Fatalf("args %q", args)
	}
	for _, want := range []string{`"name":"claude-oauth-sven"`, `"namespace":"happiest"`, `"token":"` + tok + `"`, `"happiest.dev/created":"2026-12-01T00:00:00Z"`} {
		if !strings.Contains(string(stdin), want) {
			t.Fatalf("stdin has no %s: %s", want, stdin)
		}
	}
}
