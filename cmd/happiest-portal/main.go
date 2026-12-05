// happiest-portal is the read-only web page of ADR-0014 (plan 02, "Portal"): behind Envoy Gateway with OIDC, it
// shows a user the Happier pairing links of the own daemon.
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

	"github.com/scm2342/happiest/internal/portal"
)

func main() {
	listen := flag.String("listen", ":8080", "address")
	issuer := flag.String("issuer", "", "the issuer of the realm, for example https://dc1.example.org/kc/realms/happiest")
	jwksURL := flag.String("jwks-url", "", "the JWKS of the realm (default: <issuer>/protocol/openid-connect/certs)")
	clientID := flag.String("client-id", "happiest-portal", "the client of the access tokens (azp); empty: no check")
	users := flag.String("users", "", "the happiest users, comma-separated (the Nix list)")
	prefix := flag.String("namespace-prefix", "happiest", "the namespace of a user is PREFIX-USER")
	port := flag.Int("daemon-port", 7003, "the pairing port of happiest-proxy")
	base := flag.String("base-path", "/happiest", "the path of the HTTPRoute")
	provisionURL := flag.String("provision-url", "", "happiest-provision (ADR-0019); empty: only the users of --users")
	flag.Parse()
	if *issuer == "" {
		fmt.Fprintln(os.Stderr, "happiest-portal: --issuer is necessary")
		os.Exit(2)
	}
	if *jwksURL == "" {
		*jwksURL = strings.TrimSuffix(*issuer, "/") + "/protocol/openid-connect/certs"
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil)).With("component", "happiest-portal")
	var list []string
	for _, u := range strings.Split(*users, ",") {
		if u = strings.TrimSpace(u); u != "" {
			list = append(list, u)
		}
	}
	p := &portal.Portal{
		Verifier: &portal.Verifier{Issuer: *issuer, ClientID: *clientID, JWKSURL: *jwksURL},
		Users:    list,
		DaemonURL: func(u string) string {
			return fmt.Sprintf("http://happier-daemon.%s-%s.svc.cluster.local:%d", *prefix, u, *port)
		},
		HTTP:         &http.Client{Timeout: 5 * time.Second},
		BasePath:     strings.TrimSuffix(*base, "/"),
		ProvisionURL: *provisionURL,
		Log:          log,
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	srv := &http.Server{Addr: *listen, Handler: p, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	log.Info("listening", "addr", *listen, "users", list)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Error("portal", "err", err)
		os.Exit(1)
	}
}
