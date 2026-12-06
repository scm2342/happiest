// happiest-provision makes the parts of a user at the first login in the portal (ADR-0019; plan 02,
// "Provisioning at the first login"). Only the portal of its instance reaches it (a NetworkPolicy).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/scm2342/happiest/internal/kube"
	"github.com/scm2342/happiest/internal/portal"
	"github.com/scm2342/happiest/internal/provision"
)

func main() {
	listen := flag.String("listen", ":8080", "address")
	issuer := flag.String("issuer", "", "the issuer of the realm, for example https://dc1.example.org/kc/realms/happiest")
	jwksURL := flag.String("jwks-url", "", "the JWKS of the realm (default: <issuer>/protocol/openid-connect/certs)")
	clientID := flag.String("client-id", "", "the client of the access tokens (azp; the portal of the instance); empty: no check")
	group := flag.String("group", portal.GroupUsers, "only members get the parts of happiest")
	prefix := flag.String("namespace-prefix", "happiest", "the namespace of a user is PREFIX-USER")
	tmplPath := flag.String("template", "/etc/happiest-provision/template.json", "the objects of a user, from mkK3sManifest")
	placeholder := flag.String("placeholder", "zzuserzz", "the user name in the template")
	flag.Parse()
	if *issuer == "" {
		fmt.Fprintln(os.Stderr, "happiest-provision: --issuer is necessary")
		os.Exit(2)
	}
	if *jwksURL == "" {
		*jwksURL = strings.TrimSuffix(*issuer, "/") + "/protocol/openid-connect/certs"
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil)).With("component", "happiest-provision")
	tmpl, err := os.ReadFile(*tmplPath)
	if err != nil {
		log.Error("template", "err", err)
		os.Exit(1)
	}
	kc, err := kube.InCluster()
	if err != nil {
		log.Error("kube", "err", err)
		os.Exit(1)
	}
	p := &provision.Provisioner{
		Verifier:    &portal.Verifier{Issuer: *issuer, ClientID: *clientID, JWKSURL: *jwksURL},
		Kube:        kc,
		Template:    tmpl,
		Placeholder: *placeholder,
		Prefix:      *prefix,
		Group:       *group,
		Log:         log,
	}
	if _, err := p.Render("probe"); err != nil {
		log.Error("template", "err", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	// The update of the provisioned users: the template of this start for each namespace that the provisioner made
	// (a deploy with a new template restarts the provisioner). In the background: the portal can provision meanwhile.
	go func() {
		n, err := p.Reapply(ctx)
		if err != nil {
			log.Warn("update of the provisioned users", "updated", n, "err", err)
			return
		}
		log.Info("update of the provisioned users", "updated", n)
	}()
	srv := &http.Server{Addr: *listen, Handler: p, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	log.Info("listening", "addr", *listen, "prefix", *prefix, "group", *group)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Error("provision", "err", err)
		os.Exit(1)
	}
}
