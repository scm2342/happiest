package onboard

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// LogoutClaude deletes the Secret with the setup token and waits until happiest-proxy has no token.
func (t *Tool) LogoutClaude(ctx context.Context) error {
	t.defaults()
	if _, err := t.kubectl(ctx, "delete", "secret", "claude-oauth-"+t.User, "--ignore-not-found"); err != nil {
		return err
	}
	t.printf("Deleted the Secret claude-oauth-%s.\n", t.User)
	pod, err := t.pod(ctx)
	if err == nil && pod.Phase == "Running" {
		t.printf("Waiting until happiest-proxy has no token (the kubelet updates the file within about a minute) …\n")
		deadline := t.Now().Add(t.DaemonWait + time.Minute)
		for {
			c := t.claudeState(ctx)
			if c.Err == nil && !c.Loaded {
				t.printf("happiest-proxy has no Claude token now. Sessions get no model answers until the next login.\n")
				break
			}
			if t.Now().After(deadline) {
				return errors.New("happiest-proxy still has the token; check: happiest status")
			}
			if err := sleep(ctx, t.Poll); err != nil {
				return err
			}
		}
	}
	t.printf("The setup token itself stays valid at Anthropic until it expires (one year), unless you revoke it in\n" +
		"your Claude account.\n")
	return nil
}

// LogoutHappier logs the daemon pod out of Happier. The daemon stops; the container restarts and waits for a new
// login (happiest setup). The launchers end, and the reaper deletes the session pods.
func (t *Tool) LogoutHappier(ctx context.Context) error {
	t.defaults()
	pod, err := t.pod(ctx)
	if err != nil {
		return err
	}
	if pod.Name == "" || pod.Phase != "Running" {
		return fmt.Errorf("the daemon pod of user %s does not run", t.User)
	}
	h := t.happierState(ctx)
	if h.Err != nil {
		return h.Err
	}
	if !h.LoggedIn {
		t.printf("The daemon pod is not logged in to Happier.\n")
		return nil
	}
	account := h.Account
	// `happier auth logout` asks for a confirmation on stdin.
	if _, err := t.podExec(ctx, "daemon", "sh", "-c", "printf 'y\\n' | happier auth logout"); err != nil {
		return fmt.Errorf("happier auth logout in the pod: %w", err)
	}
	h = t.happierState(ctx)
	if h.LoggedIn {
		return errors.New("the daemon pod is still logged in to Happier")
	}
	t.printf("Logged the daemon pod out of Happier (account %s). The container restarts and waits for\n"+
		"happiest setup. The machine %s stays in your Happier account: remove it in the app.\n",
		orDash(account), orDash(pod.Name))
	return nil
}

// Remove deletes everything of the user in the cluster, also the data (question 21). The order with the removal of
// the user from the Nix list does not matter: Remove deletes what exists, also volumes whose PVC k3s deleted.
func (t *Tool) Remove(ctx context.Context, yes bool, in io.Reader) error {
	t.defaults()
	vs, err := t.volumes(ctx)
	if err != nil {
		return err
	}
	deploy, err := t.kubectl(ctx, "get", "deployment", "happier-daemon-"+t.User, "--ignore-not-found", "-o", "name")
	if err != nil {
		return err
	}
	objects, err := t.kubectl(ctx, "get", userKinds,
		"-l", "happiest.dev/user="+t.User, "-o", "name")
	if err != nil {
		return err
	}
	names := strings.Fields(string(objects))
	byProvisioner, err := t.madeByProvisioner(ctx)
	if err != nil {
		return err
	}
	if len(vs) == 0 && len(names) == 0 && strings.TrimSpace(string(deploy)) == "" {
		if byProvisioner {
			// A run before deleted the objects: the namespace of the provisioner still goes.
			if err := t.deleteNamespace(ctx); err != nil {
				return err
			}
		} else {
			t.printf("Nothing of user %s in namespace %s.\n", t.User, t.Namespace)
		}
		t.reminders(byProvisioner)
		return nil
	}

	t.printf("This deletes everything of user %s in namespace %s:\n", t.User, t.Namespace)
	for _, n := range names {
		t.printf("  %s\n", n)
	}
	for _, v := range vs {
		t.printf("  volume %s (%s, %s): THE DATA IS DELETED\n", v.Name, v.Claim, v.Phase)
	}
	pod, _ := t.pod(ctx)
	switch lines, ok := t.unpushed(ctx); {
	case pod.Phase != "Running" || !ok:
		t.printf("WARNING: cannot check /workspaces for work that is not pushed (no daemon pod).\n")
	case len(lines) > 0:
		t.printf("WARNING: work that is not pushed:\n")
		for _, l := range lines {
			t.printf("  /workspaces/%s\n", l)
		}
	default:
		t.printf("/workspaces: no changed files and no commits that are not pushed.\n")
	}
	if !yes {
		t.printf("Type the user name (%s) to delete all of this: ", t.User)
		line, _ := bufio.NewReader(in).ReadString('\n')
		if strings.TrimSpace(line) != t.User {
			return errors.New("not confirmed; nothing deleted")
		}
	}

	// The Deployments first (the daemon, the Nix builder): then no launcher makes new session pods, and no pod uses
	// the volumes. Foreground: the ReplicaSets are gone before the pods are deleted, else they make new pods.
	if _, err := t.kubectl(ctx, "delete", "deployment", "-l", "happiest.dev/user="+t.User, "--ignore-not-found",
		"--cascade=foreground", "--timeout=2m"); err != nil {
		return err
	}
	if _, err := t.kubectl(ctx, "delete", "pod", "-l", "happiest.dev/user="+t.User, "--ignore-not-found", "--wait=false"); err != nil {
		return err
	}
	if err := t.waitGone(ctx, "pod", "-l", "happiest.dev/user="+t.User); err != nil {
		return err
	}
	// The data: Delete as reclaim policy, then the PVCs; a PV without PVC (Released) is deleted by its policy.
	for _, v := range vs {
		if err := t.setReclaim(ctx, v.Name, "Delete"); err != nil {
			return err
		}
	}
	if _, err := t.kubectl(ctx, append(append([]string{"delete", "pvc", "--ignore-not-found", "--wait=false"}, Claims(t.User)...),
		OptionalClaims(t.User)...)...); err != nil {
		return err
	}
	if _, err := t.kubectl(ctx, "delete", "service,serviceaccount,role,rolebinding,networkpolicy,resourcequota,secret,pvc",
		"-l", "happiest.dev/user="+t.User, "--ignore-not-found", "--wait=false"); err != nil {
		return err
	}
	if _, err := t.kubectl(ctx, "delete", "secret", "claude-oauth-"+t.User, "git-"+t.User, "--ignore-not-found"); err != nil {
		return err
	}
	var left []string
	for _, v := range vs {
		if err := t.waitPVGone(ctx, v.Name); err != nil {
			left = append(left, v.Name)
		}
	}
	if len(left) > 0 {
		t.printf("WARNING: these volumes still exist: %s (kubectl get pv)\n", strings.Join(left, ", "))
	}
	if byProvisioner {
		if err := t.deleteNamespace(ctx); err != nil {
			return err
		}
	}
	t.printf("Deleted everything of user %s.\n", t.User)
	t.reminders(byProvisioner)
	return nil
}

// madeByProvisioner says if the provisioner made the namespace of the user (the annotation happiest.dev/provisioned,
// ADR-0019). No manifest owns such a namespace: remove deletes it, else the provisioner sees it at the next login
// and makes nothing. A namespace without the annotation belongs to the Nix list of an addon (k3s deletes it).
func (t *Tool) madeByProvisioner(ctx context.Context) (bool, error) {
	out, err := t.kubectl(ctx, "get", "namespace", t.Namespace, "--ignore-not-found",
		"-o", `jsonpath={.metadata.name}/{.metadata.annotations.happiest\.dev/provisioned}`)
	if err != nil {
		return false, err
	}
	_, mark, _ := strings.Cut(strings.TrimSpace(string(out)), "/")
	return mark != "", nil
}

func (t *Tool) deleteNamespace(ctx context.Context) error {
	if _, err := t.kubectl(ctx, "delete", "namespace", t.Namespace, "--ignore-not-found", "--timeout=2m"); err != nil {
		return err
	}
	t.printf("Deleted the namespace %s (made by the provisioner).\n", t.Namespace)
	return nil
}

// userKinds are the kinds of the objects of a user in the namespace (nix/k8s.nix), with the label happiest.dev/user.
const userKinds = "deployment,pod,service,serviceaccount,role,rolebinding,networkpolicy,resourcequota,secret,pvc"

func (t *Tool) reminders(byProvisioner bool) {
	t.printf("Also:\n")
	if byProvisioner {
		t.printf(`  - The user is still in the Keycloak group: at the next login to the portal, the provisioner makes a new
    daemon (no data). To stop this, remove the user from the group in Keycloak. The user can log in to the portal
    again for a new start.
`)
	} else {
		t.printf(`  - Remove %[1]s from "users" of this instance in the configuration of the cluster and deploy. Then k3s deletes
    the namespace %[2]s. Until then, k3s makes the objects again (without data) at the next change of the
    manifest or a restart of k3s.
`, t.User, t.Namespace)
	}
	t.printf(`  - The Happier machine of the daemon pod stays in your Happier account: remove it in the app.
  - The Claude setup token stays valid at Anthropic until it expires, unless you revoke it in your Claude account.
`)
}

// waitGone waits until `kubectl get <kind> <args>` gives nothing.
func (t *Tool) waitGone(ctx context.Context, kind string, args ...string) error {
	deadline := t.Now().Add(t.DaemonWait)
	for {
		out, err := t.kubectl(ctx, append([]string{"get", kind, "-o", "name"}, args...)...)
		if err == nil && strings.TrimSpace(string(out)) == "" {
			return nil
		}
		if t.Now().After(deadline) {
			return fmt.Errorf("%s %s still exist after %s", kind, strings.Join(args, " "), t.DaemonWait)
		}
		if err := sleep(ctx, t.Poll); err != nil {
			return err
		}
	}
}

func (t *Tool) waitPVGone(ctx context.Context, pv string) error {
	deadline := t.Now().Add(t.DaemonWait)
	for {
		out, err := t.Run(ctx, t.Kubectl, "get", "pv", pv, "--ignore-not-found", "-o", "name")
		if err == nil && strings.TrimSpace(string(out)) == "" {
			return nil
		}
		if t.Now().After(deadline) {
			return fmt.Errorf("pv %s still exists", pv)
		}
		if err := sleep(ctx, t.Poll); err != nil {
			return err
		}
	}
}
