package nixfwd

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestDropUnsigned(t *testing.T) {
	const info = "/nix/store/a-local\tultimate\n" +
		"/nix/store/b-rooted   \tultimate\n" +
		"/nix/store/c-signed\tultimate host-1:abc\n" +
		"/nix/store/d-fetched\tcache.nixos.org-1:abc\n" +
		"/nix/store/e-source\tultimate ca:fixed:r:sha256:abc\n" +
		"/nix/store/f.drv\tultimate\n" +
		"/nix/store/g-image\n"
	var deleted []string
	run := func(_ context.Context, stdin string, args ...string) (string, error) {
		switch strings.Join(args[:3], " ") {
		case "nix path-info --all":
			return info, nil
		case "nix-store --query --referrers-closure":
			if !slices.Equal(args[3:], []string{"/nix/store/a-local", "/nix/store/b-rooted"}) {
				t.Errorf("query: %v", args)
			}
			return "/nix/store/a-local\n/nix/store/b-rooted\n/nix/store/h-user-of-a\n", nil
		case "nix-store --gc --print-live":
			return "/nix/store/b-rooted\n/nix/store/g-image\n", nil
		case "nix store delete":
			deleted = strings.Fields(stdin)
			return "", nil
		}
		return "", errors.New("unexpected: " + strings.Join(args, " "))
	}
	dropped, kept, err := DropUnsigned(context.Background(), run)
	if err != nil || dropped != 2 || kept != 1 {
		t.Fatalf("dropped %d, kept %d, %v", dropped, kept, err)
	}
	if !slices.Equal(deleted, []string{"/nix/store/a-local", "/nix/store/h-user-of-a"}) {
		t.Fatalf("deleted %v", deleted)
	}
}

// A store without such results: no deletion, and no search for GC roots.
func TestDropUnsignedNothing(t *testing.T) {
	calls := 0
	run := func(context.Context, string, ...string) (string, error) {
		calls++
		return "/nix/store/c-signed\tultimate host-1:abc\n", nil
	}
	if dropped, kept, err := DropUnsigned(context.Background(), run); dropped != 0 || kept != 0 || err != nil || calls != 1 {
		t.Fatalf("dropped %d, kept %d, %v, %d calls", dropped, kept, err, calls)
	}
}
