package onboard

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	claimSecret   = "CLAIM-SECRET-xyz"
	pairingSecret = "PAIRING-SECRET-abc"
	machineToken  = "MACHINE-TOKEN-123"
)

// fake is a cluster with one daemon pod, and optionally a Happier CLI on the laptop.
type fake struct {
	podRunning     bool
	loggedIn       bool // the Happier login of the pod
	daemonAfter    int  // the number of auth status calls after the login until the daemon runs
	claudeLoaded   bool
	laptopLoggedIn bool
	laptopApprove  error
	approved       bool
	calls          []string

	pvs        []*fakePV
	funnelPVC  bool // the PVC of the work funnel exists (plan 06)
	deployment bool
	unpushed   string // output of the check of /workspaces; "ERR" fails it
	// provisioned is the annotation happiest.dev/provisioned of the namespace (ADR-0019); "" with nsExists is a
	// namespace of the Nix list.
	provisioned string
	nsExists    bool
}

type fakePV struct {
	name, claim, reclaim string
	claimExists, gone    bool
}

func (f *fake) pvJSON() []byte {
	var items []string
	for _, v := range f.pvs {
		if v.gone {
			continue
		}
		phase := "Bound"
		if !v.claimExists {
			phase = "Released"
		}
		items = append(items, `{"metadata":{"name":"`+v.name+`"},"spec":{"persistentVolumeReclaimPolicy":"`+v.reclaim+
			`","claimRef":{"namespace":"happiest","name":"`+v.claim+`"}},"status":{"phase":"`+phase+`"}}`)
	}
	// A PV of another namespace with the same claim name must not count.
	items = append(items, `{"metadata":{"name":"pv-other"},"spec":{"persistentVolumeReclaimPolicy":"Delete",`+
		`"claimRef":{"namespace":"other","name":"happier-home-u"}},"status":{"phase":"Bound"}}`)
	return []byte(`{"items":[` + strings.Join(items, ",") + `]}`)
}

// reclaim deletes PVs without a claim whose policy is Delete (the PV controller and the provisioner).
func (f *fake) reclaim() {
	for _, v := range f.pvs {
		if !v.claimExists && v.reclaim == "Delete" {
			v.gone = true
		}
	}
}

func (f *fake) pv(name string) *fakePV {
	for _, v := range f.pvs {
		if v.name == name {
			return v
		}
	}
	return nil
}

func volumesOf(reclaim string) []*fakePV {
	var vs []*fakePV
	for i, c := range append(Claims("u"), WorkspaceClaimPrefix("u")+"w1") {
		vs = append(vs, &fakePV{name: "pv-" + strconv.Itoa(i), claim: c, reclaim: reclaim, claimExists: true})
	}
	return vs
}

func (f *fake) run(_ context.Context, name string, args ...string) ([]byte, error) {
	line := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, line)
	switch {
	case line == "kubectl get pv -o json":
		return f.pvJSON(), nil
	case strings.HasPrefix(line, "kubectl -n happiest get namespace happiest --ignore-not-found"):
		if !f.nsExists {
			return nil, nil
		}
		return []byte("happiest/" + f.provisioned), nil
	case strings.HasPrefix(line, "kubectl -n happiest delete namespace happiest"):
		f.nsExists = false
		return nil, nil
	case strings.HasPrefix(line, "kubectl -n happiest get pvc happiest-funnel-u"):
		if f.funnelPVC {
			return []byte("persistentvolumeclaim/happiest-funnel-u\n"), nil
		}
		return nil, nil
	case strings.HasPrefix(line, "kubectl patch pv "):
		v := f.pv(args[2])
		if v == nil {
			return nil, errors.New("no pv " + args[2])
		}
		v.reclaim = "Retain"
		if strings.Contains(line, `"Delete"`) {
			v.reclaim = "Delete"
		}
		f.reclaim()
		return nil, nil
	case strings.HasPrefix(line, "kubectl get pv pv-"):
		if v := f.pv(args[2]); v != nil && !v.gone {
			return []byte("persistentvolume/" + v.name), nil
		}
		return nil, nil
	case strings.Contains(line, "get deployment happier-daemon-u --ignore-not-found"):
		if f.deployment {
			return []byte("deployment.apps/happier-daemon-u\n"), nil
		}
		return nil, nil
	case strings.Contains(line, "get "+userKinds+" -l happiest.dev/user=u"):
		var objs []string
		if f.deployment {
			objs = append(objs, "deployment.apps/happier-daemon-u", "serviceaccount/happier-daemon-u")
		}
		if f.podRunning {
			objs = append(objs, "pod/happier-daemon-u-1")
		}
		for _, v := range f.pvs {
			if v.claimExists {
				objs = append(objs, "persistentvolumeclaim/"+v.claim)
			}
		}
		if f.claudeLoaded {
			objs = append(objs, "secret/claude-oauth-u")
		}
		return []byte(strings.Join(objs, "\n")), nil
	case strings.Contains(line, "delete deployment -l happiest.dev/user=u"):
		f.deployment, f.podRunning = false, false
		return nil, nil
	case strings.Contains(line, "delete pod -l happiest.dev/user=u"):
		return nil, nil
	case strings.Contains(line, "get pod -o name -l happiest.dev/user=u"):
		if f.podRunning {
			return []byte("pod/happier-daemon-u-1"), nil
		}
		return nil, nil
	case strings.Contains(line, "delete pvc --ignore-not-found --wait=false happiest-workspaces-u"):
		for _, v := range f.pvs {
			v.claimExists = false
		}
		f.reclaim()
		return nil, nil
	case strings.Contains(line, "delete service,serviceaccount,role,rolebinding,networkpolicy,resourcequota,secret,pvc -l happiest.dev/user=u"):
		return nil, nil
	case strings.Contains(line, "delete secret claude-oauth-u"):
		f.claudeLoaded = false
		return nil, nil
	case strings.Contains(line, "-c daemon -- sh -c cd /workspaces"):
		if f.unpushed == "ERR" {
			return nil, errors.New("no git")
		}
		return []byte(f.unpushed), nil
	case strings.Contains(line, "-c daemon -- sh -c printf 'y\\n' | happier auth logout"):
		f.loggedIn = false
		return nil, nil
	case name == "happier" && strings.Contains(line, "auth status"):
		if !f.laptopLoggedIn {
			return []byte(`{"ok":false,"kind":"auth_status","error":{"code":"not_authenticated"}}`), nil
		}
		return []byte(`{"ok":true,"data":{"authenticated":true,"accountLabel":"me@laptop"}}`), nil
	case name == "happier" && strings.Contains(line, "auth approve --public-key PK"):
		if f.laptopApprove != nil {
			return nil, f.laptopApprove
		}
		f.approved = true
		return []byte(`{"success":true}`), nil
	case strings.Contains(line, "get pods -l app.kubernetes.io/name=happiest,app.kubernetes.io/component=daemon"):
		if !f.podRunning {
			return []byte(`{"items":[]}`), nil
		}
		return []byte(`{"items":[{"metadata":{"name":"happier-daemon-u-1"},"status":{"phase":"Running",` +
			`"containerStatuses":[{"ready":true,"restartCount":1},{"ready":true,"restartCount":0}]}}]}`), nil
	case strings.Contains(line, "component=session"):
		return []byte("pod/hl-u-a\npod/hl-u-b\n"), nil
	case strings.Contains(line, "-c daemon -- happier auth status --json"):
		if !f.loggedIn {
			// As Happier 0.2.28: the JSON, and the exit status 1.
			return []byte(`{"v":1,"ok":false,"kind":"auth_status","error":{"code":"not_authenticated","serverId":"cloud"}}`),
				errors.New("command terminated with exit code 1")
		}
		running := f.daemonAfter <= 0
		f.daemonAfter--
		if running {
			return []byte(`{"ok":true,"data":{"authenticated":true,"accountLabel":"me","machineId":"m1","daemonRunning":true}}`), nil
		}
		return []byte(`{"ok":true,"data":{"authenticated":true,"accountLabel":"me","machineId":"m1","daemonRunning":false}}`), nil
	case strings.Contains(line, "-c daemon -- happier auth request --json"):
		return []byte(`{"publicKey":"PK","claimSecret":"` + claimSecret + `","pairing":{"secretB64Url":"` + pairingSecret +
			`"},"serverUrl":"https://api.happier.dev","links":{"webUrl":"https://app.happier.dev/terminal#k","mobileUrl":"happier://terminal#k"}}`), nil
	case strings.Contains(line, "-c daemon -- happier auth wait --public-key PK --json"):
		f.loggedIn = true // approved, on the laptop or in the app
		return []byte(`{"success":true,"token":"` + machineToken + `","machineId":"m1"}`), nil
	case strings.Contains(line, "-c proxy -- /bin/happiest-proxy --status"):
		if f.claudeLoaded {
			return []byte(`{"claudeToken":true,"tokenFileModified":"2026-12-01T10:00:00Z"}` + "\n"), nil
		}
		return []byte(`{"claudeToken":false,"error":"no token"}` + "\n"), nil
	case strings.Contains(line, "get secret claude-oauth-u"):
		if f.claudeLoaded {
			return []byte("2026-01-10T10:00:00Z"), nil
		}
		return nil, nil
	}
	return nil, errors.New("unexpected command: " + line)
}

func tool(f *fake, out *bytes.Buffer) *Tool {
	return &Tool{User: "u", Namespace: "happiest", Kubectl: "kubectl", Happier: "happier", Run: f.run, Out: out,
		Poll: time.Millisecond, DaemonWait: time.Second, ApprovalWait: time.Second,
		Now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) },
		ClaudeLogin: func(context.Context) error {
			f.claudeLoaded = true
			return nil
		}}
}

func noSecrets(t *testing.T, out string) {
	t.Helper()
	for _, s := range []string{claimSecret, pairingSecret, machineToken} {
		if strings.Contains(out, s) {
			t.Fatalf("output has the secret %q:\n%s", s, out)
		}
	}
}

func TestStatusAllDone(t *testing.T) {
	f := &fake{podRunning: true, loggedIn: true, claudeLoaded: true, pvs: volumesOf("Retain")}
	var out bytes.Buffer
	tl := tool(f, &out)
	st, err := tl.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !st.Done() || st.Pod.Restarts != 1 || st.Sessions != 2 || st.Happier.Account != "me" {
		t.Fatalf("status %+v", st)
	}
	tl.Print(st)
	// Created 2026-01-10: valid until about 2027-01-10, 40 days after "now": no warning yet.
	if strings.Contains(out.String(), "MISSING") || !strings.Contains(out.String(), "valid until about 2027-01-10") {
		t.Fatalf("print:\n%s", out.String())
	}
	if strings.Contains(out.String(), "renew soon") {
		t.Fatalf("warning too early:\n%s", out.String())
	}
}

func TestStatusWarnsBeforeExpiry(t *testing.T) {
	f := &fake{podRunning: true, loggedIn: true, claudeLoaded: true, pvs: volumesOf("Retain")}
	var out bytes.Buffer
	tl := tool(f, &out)
	tl.Now = func() time.Time { return time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC) }
	st, _ := tl.Status(context.Background())
	tl.Print(st)
	if !strings.Contains(out.String(), "renew soon") {
		t.Fatalf("no warning:\n%s", out.String())
	}
}

func TestSetupApprovesWithLaptop(t *testing.T) {
	f := &fake{podRunning: true, laptopLoggedIn: true, daemonAfter: 2, pvs: volumesOf("Delete")}
	var out bytes.Buffer
	if err := tool(f, &out).Setup(context.Background()); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !f.approved || !f.claudeLoaded {
		t.Fatalf("approved %v, claude %v", f.approved, f.claudeLoaded)
	}
	for _, v := range f.pvs {
		if v.reclaim != "Retain" {
			t.Fatalf("volume %s not protected: %s", v.name, v.reclaim)
		}
	}
	s := out.String()
	noSecrets(t, s)
	if strings.Contains(s, "app.happier.dev/terminal") || !strings.Contains(s, "me@laptop") ||
		!strings.Contains(s, "/bin/happiest-launch") || strings.Contains(s, "MISSING") {
		t.Fatalf("output:\n%s", s)
	}
}

func TestSetupFallsBackToLink(t *testing.T) {
	for name, f := range map[string]*fake{
		"laptop not logged in": {podRunning: true, pvs: volumesOf("Delete")},
		"approval fails": {podRunning: true, laptopLoggedIn: true, laptopApprove: errors.New("account key"),
			pvs: volumesOf("Delete")},
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			if err := tool(f, &out).Setup(context.Background()); err != nil {
				t.Fatalf("%v\n%s", err, out.String())
			}
			s := out.String()
			noSecrets(t, s)
			if f.approved || !strings.Contains(s, "https://app.happier.dev/terminal#k") {
				t.Fatalf("output:\n%s", s)
			}
		})
	}
}

func TestSetupSkipsDoneSteps(t *testing.T) {
	f := &fake{podRunning: true, loggedIn: true, claudeLoaded: true, pvs: volumesOf("Retain")}
	var out bytes.Buffer
	tl := tool(f, &out)
	tl.ClaudeLogin = func(context.Context) error { t.Fatal("Claude login again"); return nil }
	if err := tl.Setup(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, c := range f.calls {
		if strings.Contains(c, "auth request") || strings.Contains(c, "auth approve") {
			t.Fatalf("login again: %s", c)
		}
	}
}

func TestSetupWithoutPod(t *testing.T) {
	f := &fake{}
	var out bytes.Buffer
	err := tool(f, &out).Setup(context.Background())
	if err == nil || !strings.Contains(err.Error(), "deploy") {
		t.Fatalf("err %v", err)
	}
}

func TestSetupDaemonDoesNotStart(t *testing.T) {
	f := &fake{podRunning: true, laptopLoggedIn: true, daemonAfter: 1 << 30}
	var out bytes.Buffer
	tl := tool(f, &out)
	start := time.Now()
	tl.Now = time.Now
	tl.DaemonWait = 20 * time.Millisecond
	err := tl.Setup(context.Background())
	if err == nil || !strings.Contains(err.Error(), "does not run") || time.Since(start) > 5*time.Second {
		t.Fatalf("err %v", err)
	}
}

func TestLogoutBoth(t *testing.T) {
	f := &fake{podRunning: true, loggedIn: true, claudeLoaded: true, pvs: volumesOf("Retain")}
	var out bytes.Buffer
	tl := tool(f, &out)
	if err := tl.LogoutClaude(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := tl.LogoutHappier(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.claudeLoaded || f.loggedIn {
		t.Fatalf("claude %v, happier %v", f.claudeLoaded, f.loggedIn)
	}
	for _, v := range f.pvs {
		if v.gone || !v.claimExists {
			t.Fatal("logout touched the data")
		}
	}
	s := out.String()
	if !strings.Contains(s, "account me") || !strings.Contains(s, "remove it in the app") || !strings.Contains(s, "revoke") {
		t.Fatalf("output:\n%s", s)
	}
}

func deletes(f *fake) []string {
	var d []string
	for _, c := range f.calls {
		if strings.Contains(c, " delete ") || strings.Contains(c, `"Delete"`) {
			d = append(d, c)
		}
	}
	return d
}

func TestRemoveNeedsTheUserName(t *testing.T) {
	f := &fake{podRunning: true, deployment: true, loggedIn: true, claudeLoaded: true, pvs: volumesOf("Retain")}
	var out bytes.Buffer
	err := tool(f, &out).Remove(context.Background(), false, strings.NewReader("yes\n"))
	if err == nil || len(deletes(f)) > 0 {
		t.Fatalf("err %v, deletes %v", err, deletes(f))
	}
}

func TestRemoveDeletesAll(t *testing.T) {
	f := &fake{podRunning: true, deployment: true, loggedIn: true, claudeLoaded: true, pvs: volumesOf("Retain"),
		unpushed: "proj: 2 changed files, 1 commits not pushed\n"}
	var out bytes.Buffer
	if err := tool(f, &out).Remove(context.Background(), false, strings.NewReader("u\n")); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	for _, v := range f.pvs {
		if !v.gone {
			t.Fatalf("volume %s not deleted", v.name)
		}
	}
	if f.deployment || f.claudeLoaded {
		t.Fatal("deployment or secret left")
	}
	// The daemon goes before the PVCs; the policy becomes Delete before the PVCs go.
	order := strings.Join(deletes(f), "\n")
	iDeploy, iPatch, iPVC := strings.Index(order, "delete deployment"), strings.Index(order, `"Delete"`), strings.Index(order, "delete pvc")
	if iDeploy < 0 || iPatch < iDeploy || iPVC < iPatch {
		t.Fatalf("order:\n%s", order)
	}
	if strings.Contains(order, "pv-other") {
		t.Fatal("a volume of another namespace was touched")
	}
	s := out.String()
	if !strings.Contains(s, "/workspaces/proj: 2 changed files, 1 commits not pushed") || !strings.Contains(s, "THE DATA IS DELETED") ||
		!strings.Contains(s, `from "users"`) {
		t.Fatalf("output:\n%s", s)
	}
}

// The user went away from the Nix list first: k3s deleted the deployment and the PVCs; the volumes stay (Retain).
func TestRemoveAfterTheNixRemoval(t *testing.T) {
	vs := volumesOf("Retain")
	for _, v := range vs {
		v.claimExists = false
	}
	f := &fake{claudeLoaded: true, pvs: vs}
	var out bytes.Buffer
	if err := tool(f, &out).Remove(context.Background(), true, nil); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	for _, v := range f.pvs {
		if !v.gone {
			t.Fatalf("volume %s not deleted", v.name)
		}
	}
	if f.claudeLoaded || !strings.Contains(out.String(), "cannot check /workspaces") {
		t.Fatalf("secret %v, output:\n%s", f.claudeLoaded, out.String())
	}
}

func TestRemoveNothing(t *testing.T) {
	f := &fake{}
	var out bytes.Buffer
	if err := tool(f, &out).Remove(context.Background(), true, nil); err != nil {
		t.Fatal(err)
	}
	if len(deletes(f)) > 0 || !strings.Contains(out.String(), "Nothing of user u") {
		t.Fatalf("deletes %v, output:\n%s", deletes(f), out.String())
	}
}

// A user of the provisioner (ADR-0019): no manifest owns the namespace, thus remove deletes it too. Else the
// provisioner finds the empty namespace (marked complete) at the next login and makes no daemon.
func TestRemoveDeletesTheNamespaceOfTheProvisioner(t *testing.T) {
	f := &fake{podRunning: true, deployment: true, loggedIn: true, pvs: volumesOf("Retain"), nsExists: true,
		provisioned: "complete"}
	var out bytes.Buffer
	if err := tool(f, &out).Remove(context.Background(), true, nil); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if f.nsExists {
		t.Fatalf("the namespace of the provisioner is left; output:\n%s", out.String())
	}
	if s := out.String(); strings.Contains(s, `from "users"`) || !strings.Contains(s, "log in to the portal") {
		t.Fatalf("reminders:\n%s", s)
	}
}

// A second run, after the objects are gone: the namespace of the provisioner still goes.
func TestRemoveDeletesALeftNamespaceOfTheProvisioner(t *testing.T) {
	f := &fake{nsExists: true, provisioned: "complete"}
	var out bytes.Buffer
	if err := tool(f, &out).Remove(context.Background(), true, nil); err != nil {
		t.Fatal(err)
	}
	if f.nsExists {
		t.Fatalf("the namespace is left; output:\n%s", out.String())
	}
}

// A user of the Nix list: k3s owns the namespace; remove does not delete it.
func TestRemoveKeepsTheNamespaceOfTheNixList(t *testing.T) {
	f := &fake{podRunning: true, deployment: true, loggedIn: true, pvs: volumesOf("Retain"), nsExists: true}
	var out bytes.Buffer
	if err := tool(f, &out).Remove(context.Background(), true, nil); err != nil {
		t.Fatal(err)
	}
	if !f.nsExists || !strings.Contains(out.String(), `from "users"`) {
		t.Fatalf("namespace %v, output:\n%s", f.nsExists, out.String())
	}
}

func TestUsers(t *testing.T) {
	run := func(_ context.Context, name string, args ...string) ([]byte, error) {
		line := name + " " + strings.Join(args, " ")
		if !strings.Contains(line, "get namespaces -l app.kubernetes.io/name=happiest,app.kubernetes.io/component=namespace") {
			return nil, errors.New("unexpected: " + line)
		}
		return []byte("sven\nalice\n"), nil
	}
	got, err := Users(context.Background(), run, "kubectl", "happiest")
	if err != nil || strings.Join(got, ",") != "sven,alice" {
		t.Fatalf("%v %v", got, err)
	}
}

// A second instance on the same cluster (plan 02, "Delivery"): the namespaces of an instance have the label
// app.kubernetes.io/name=<instance>; the users of one instance are not the users of the other.
func TestUsersOfAnInstance(t *testing.T) {
	run := func(_ context.Context, name string, args ...string) ([]byte, error) {
		line := name + " " + strings.Join(args, " ")
		if !strings.Contains(line, "get namespaces -l app.kubernetes.io/name=happiest-next,app.kubernetes.io/component=namespace") {
			return nil, errors.New("unexpected: " + line)
		}
		return []byte("sven\n"), nil
	}
	got, err := Users(context.Background(), run, "kubectl", "happiest-next")
	if err != nil || strings.Join(got, ",") != "sven" {
		t.Fatalf("%v %v", got, err)
	}
}

// The PVC of the work funnel (plan 06) is a volume of the user: happiest remove must find and delete it.
func TestFunnelClaimIsAClaim(t *testing.T) {
	if !isClaim("u", "happiest-funnel-u") {
		t.Fatal("the PVC happiest-funnel-u is not a claim of the user")
	}
	if isClaim("u", "happiest-funnel-v") {
		t.Fatal("the PVC of another user is a claim of u")
	}
}

// The PVC of the work funnel (plan 06) counts for the step "data protection" of happiest status when it exists.
func TestStatusCountsTheFunnelVolume(t *testing.T) {
	f := &fake{podRunning: true, loggedIn: true, claudeLoaded: true, pvs: volumesOf("Retain"), funnelPVC: true}
	var out bytes.Buffer
	tl := tool(f, &out)
	st, err := tl.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// The PVC exists, but no volume is bound to it yet: not protected.
	if st.Done() || st.Data.Expected != len(Claims("u"))+1 {
		t.Fatalf("status %+v", st.Data)
	}
	f.pvs = append(f.pvs, &fakePV{name: "pv-funnel", claim: "happiest-funnel-u", reclaim: "Delete", claimExists: true})
	st, _ = tl.Status(context.Background())
	if st.Done() {
		t.Fatalf("a funnel volume without Retain is protected: %+v", st.Data)
	}
	f.pvs[len(f.pvs)-1].reclaim = "Retain"
	st, _ = tl.Status(context.Background())
	if !st.Done() {
		t.Fatalf("not done: %+v", st.Data)
	}
}
