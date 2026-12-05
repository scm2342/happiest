package onboard

import (
	"context"
	"fmt"
	"strings"
)

// Claims gives the names of the PVCs of a user (nix/k8s.nix).
func Claims(user string) []string {
	return []string{"happiest-workspaces-" + user, "happiest-claude-" + user, "happier-home-" + user, "happiest-nix-" + user}
}

// OptionalClaims are PVCs of a user that only some manifests have: the state of the work funnel (plan 06). They
// count for `happiest remove`, and for the step "data protection" of `happiest status` when they exist.
func OptionalClaims(user string) []string {
	return []string{"happiest-funnel-" + user}
}

// WorkspaceClaimPrefix is the start of the names of the workspace PVCs of a user (internal/workspace, ADR-0015).
func WorkspaceClaimPrefix(user string) string { return "happiest-ws-" + user + "-" }

// isClaim is true for a PVC of the user: the PVCs of the manifest and the workspaces.
func isClaim(user, name string) bool {
	for _, c := range append(Claims(user), OptionalClaims(user)...) {
		if c == name {
			return true
		}
	}
	return strings.HasPrefix(name, WorkspaceClaimPrefix(user))
}

// Volume is a PV that a PVC of the user has (or had).
type Volume struct {
	Name, Claim, Phase, Reclaim string
}

// volumes finds the PVs of the claims of the user by their claimRef. A PV stays after its PVC is deleted when its
// reclaim policy is Retain (for example after k3s removed the PVC from the manifest); it is found here too.
func (t *Tool) volumes(ctx context.Context) ([]Volume, error) {
	out, err := t.Run(ctx, t.Kubectl, "get", "pv", "-o", "json")
	if err != nil {
		return nil, err
	}
	var list struct {
		Items []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
			Spec struct {
				Reclaim  string `json:"persistentVolumeReclaimPolicy"`
				ClaimRef *struct {
					Namespace string `json:"namespace"`
					Name      string `json:"name"`
				} `json:"claimRef"`
			} `json:"spec"`
			Status struct {
				Phase string `json:"phase"`
			} `json:"status"`
		} `json:"items"`
	}
	if err := jsonObject(out, &list); err != nil {
		return nil, fmt.Errorf("kubectl get pv: %w", err)
	}
	var vs []Volume
	for _, it := range list.Items {
		ref := it.Spec.ClaimRef
		if ref == nil || ref.Namespace != t.Namespace || !isClaim(t.User, ref.Name) {
			continue
		}
		vs = append(vs, Volume{Name: it.Metadata.Name, Claim: ref.Name, Phase: it.Status.Phase, Reclaim: it.Spec.Reclaim})
	}
	return vs, nil
}

func (t *Tool) setReclaim(ctx context.Context, pv, policy string) error {
	_, err := t.Run(ctx, t.Kubectl, "patch", "pv", pv, "--type", "merge",
		"-p", `{"spec":{"persistentVolumeReclaimPolicy":"`+policy+`"}}`)
	return err
}

// ProtectData sets the reclaim policy of the volumes of the user to Retain. Then the deletion of a PVC (by k3s,
// when the user goes away from the Nix list, or by hand) does not delete the data; only `happiest remove` does
// (plan 02, "Onboarding"). It reports the number of protected volumes.
func (t *Tool) ProtectData(ctx context.Context) (int, error) {
	t.defaults()
	vs, err := t.volumes(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, v := range vs {
		if v.Reclaim != "Retain" {
			if err := t.setReclaim(ctx, v.Name, "Retain"); err != nil {
				return n, err
			}
			t.printf("volume %s (%s): reclaim policy Retain\n", v.Name, v.Claim)
		}
		n++
	}
	return n, nil
}

// dataState is for the status: the number of volumes with Retain, of all volumes, and the expected claims that
// have no volume. The expected claims are the PVCs of each manifest, and the optional PVCs that exist (the state of
// the work funnel).
func (t *Tool) dataState(ctx context.Context) (DataState, error) {
	var d DataState
	vs, err := t.volumes(ctx)
	if err != nil {
		return d, err
	}
	have := map[string]bool{}
	for _, v := range vs {
		have[v.Claim] = true
		if v.Reclaim == "Retain" {
			d.Retained++
		}
	}
	d.All = len(vs)
	expected := Claims(t.User)
	for _, c := range OptionalClaims(t.User) {
		out, err := t.kubectl(ctx, "get", "pvc", c, "--ignore-not-found", "-o", "name")
		if err != nil {
			return d, err
		}
		if strings.TrimSpace(string(out)) != "" {
			expected = append(expected, c)
		}
	}
	d.Expected = len(expected)
	for _, c := range expected {
		if !have[c] {
			d.Missing = append(d.Missing, c)
		}
	}
	return d, nil
}

// unpushedScript lists the projects in /workspaces with changed files or commits that no remote has.
const unpushedScript = `cd /workspaces 2>/dev/null || exit 0
for d in */; do
  d=${d%/}
  [ -d "$d" ] || continue
  if ! git -C "$d" rev-parse --git-dir >/dev/null 2>&1; then echo "$d: not a git repository"; continue; fi
  c=$(git -C "$d" status --porcelain 2>/dev/null | wc -l)
  u=$(git -C "$d" log --branches --not --remotes --oneline 2>/dev/null | wc -l)
  if [ "$c" -gt 0 ] || [ "$u" -gt 0 ]; then echo "$d: $c changed files, $u commits not pushed"; fi
done`

// unpushed runs unpushedScript in the daemon pod. ok is false when the check was not possible.
func (t *Tool) unpushed(ctx context.Context) (lines []string, ok bool) {
	out, err := t.podExec(ctx, "daemon", "sh", "-c", unpushedScript)
	if err != nil {
		return nil, false
	}
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if l != "" {
			lines = append(lines, l)
		}
	}
	return lines, true
}
