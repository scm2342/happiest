package session

import (
	"strings"
	"testing"
)

func TestKeyKeepsValidIDs(t *testing.T) {
	s := Session{ID: "abc-123", User: "sven"}
	if got := s.Key(); got != "abc-123" {
		t.Fatalf("Key() = %q, want abc-123", got)
	}
	if got := s.PodName(); got != "hl-sven-abc-123" {
		t.Fatalf("PodName() = %q", got)
	}
}

func TestKeyCleansAndDisambiguates(t *testing.T) {
	a := Session{ID: "Abc_1", User: "u"}.Key()
	b := Session{ID: "abc-1", User: "u"}.Key()
	c := Session{ID: "ABC.1", User: "u"}.Key()
	if !isLabel(a) || !isLabel(c) {
		t.Fatalf("not labels: %q %q", a, c)
	}
	if a == b || a == c {
		t.Fatalf("collision: %q %q %q", a, b, c)
	}
	if !strings.HasPrefix(a, "abc-1-") {
		t.Fatalf("Key() = %q, want prefix abc-1-", a)
	}
}

func TestLongIDsFit(t *testing.T) {
	id := strings.Repeat("x", 200)
	s := Session{ID: id, User: strings.Repeat("u", 40)}
	if k := s.Key(); len(k) > 63 || !isLabel(k) {
		t.Fatalf("Key() = %q (%d)", k, len(k))
	}
	if n := s.PodName(); len(n) > 63 || !isLabel(n) {
		t.Fatalf("PodName() = %q (%d)", n, len(n))
	}
	other := Session{ID: id + "y", User: s.User}
	if s.Key() == other.Key() {
		t.Fatal("two long IDs with the same prefix collide")
	}
}

func TestOnlySymbols(t *testing.T) {
	if k := (Session{ID: "___"}).Key(); !isLabel(k) {
		t.Fatalf("Key() = %q", k)
	}
}

func TestProbe(t *testing.T) {
	p := Session{Probe: true, ID: "1234", User: "u"}
	if !strings.HasPrefix(p.Key(), "probe-") || p.ConfigSubPath() != "" {
		t.Fatalf("probe: key %q subpath %q", p.Key(), p.ConfigSubPath())
	}
}
