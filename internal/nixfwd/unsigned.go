package nixfwd

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strings"
)

// All workspaces of a user share the store of the builder. A result that the builder made itself has no signature. A
// build machine that takes all builds (plan 09) refuses it as an input, and Nix does not build it again, because it is
// in the store. DropUnsigned removes these results; the machine then builds them when a build needs them.

// Runner runs a Nix command with stdin and gives its stdout.
type Runner func(ctx context.Context, stdin string, args ...string) (string, error)

// RunNix is the Runner of the builder pod.
func RunNix(ctx context.Context, stdin string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Stdin = strings.NewReader(stdin)
	var stderr limitedBuffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s: %w: %s", strings.Join(args[:min(len(args), 3)], " "), err, stderr.String())
	}
	return string(out), nil
}

// queryBatch is the number of store paths in the arguments of one command.
const queryBatch = 1000

// DropUnsigned deletes the results that this store built itself and that have no signature, with the paths that refer
// to them. It keeps each path that a GC root needs (the image, the environments of direnv). Call it before the builder
// takes connections. It gives the number of deleted and of kept paths.
func DropUnsigned(ctx context.Context, run Runner) (dropped, kept int, err error) {
	// keep-outputs and keep-derivations would keep the build inputs of each environment, and Nix would refuse to
	// delete a result whose derivation is in the store.
	keep := []string{"--option", "keep-outputs", "false", "--option", "keep-derivations", "false"}

	out, err := run(ctx, "", "nix", "path-info", "--all", "--sigs")
	if err != nil {
		return 0, 0, err
	}
	unsigned := unsignedResults(out)
	if len(unsigned) == 0 {
		return 0, 0, nil
	}
	drop := map[string]bool{}
	for batch := range slices.Chunk(unsigned, queryBatch) {
		out, err := run(ctx, "", append([]string{"nix-store", "--query", "--referrers-closure"}, batch...)...)
		if err != nil {
			return 0, 0, err
		}
		for _, p := range strings.Fields(out) {
			drop[p] = true
		}
	}
	out, err = run(ctx, "", append([]string{"nix-store", "--gc", "--print-live"}, keep...)...)
	if err != nil {
		return 0, 0, err
	}
	for _, p := range strings.Fields(out) {
		if drop[p] {
			delete(drop, p)
			kept++
		}
	}
	if len(drop) == 0 {
		return 0, kept, nil
	}
	paths := make([]string, 0, len(drop))
	for p := range drop {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	// One command: Nix deletes a path only together with the paths that refer to it.
	args := append([]string{"nix", "store", "delete", "--stdin"}, keep...)
	if _, err := run(ctx, strings.Join(paths, "\n")+"\n", args...); err != nil {
		return 0, kept, err
	}
	return len(paths), kept, nil
}

// unsignedResults reads the output of `nix path-info --sigs`: the path, then "ultimate" for a path that this store
// built, "ca:…" for a content-addressed path (it needs no signature), and the signatures.
func unsignedResults(out string) []string {
	var paths []string
	for line := range strings.Lines(out) {
		if f := strings.Fields(line); len(f) == 2 && f[1] == "ultimate" && !strings.HasSuffix(f[0], ".drv") {
			paths = append(paths, f[0])
		}
	}
	return paths
}
