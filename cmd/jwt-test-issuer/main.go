// jwt-test-issuer is a test tool (the VM test k3s): it makes RS256 keys, serves their JWKS, and signs access
// tokens as Keycloak would, so that the portal and the provisioner can be tested without Keycloak.
//
//	jwt-test-issuer keygen --kid K FILE
//	jwt-test-issuer serve --listen ADDR FILE…           GET /jwks: the public keys of the files
//	jwt-test-issuer mint --key FILE --issuer I --user U [--group G]… [--client C] [--ttl 1h]
package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/scm2342/happiest/internal/jwttest"
)

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "jwt-test-issuer:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: jwt-test-issuer keygen|serve|mint …")
	}
	fs := flag.NewFlagSet(args[0], flag.ExitOnError)
	switch args[0] {
	case "keygen":
		kid := fs.String("kid", "test", "the key ID")
		_ = fs.Parse(args[1:])
		k, err := jwttest.NewKey(*kid)
		if err != nil {
			return err
		}
		b, err := k.MarshalPEM()
		if err != nil {
			return err
		}
		return os.WriteFile(fs.Arg(0), b, 0o600)
	case "serve":
		listen := fs.String("listen", ":48020", "address")
		_ = fs.Parse(args[1:])
		var keys []jwttest.Key
		for _, f := range fs.Args() {
			k, err := load(f)
			if err != nil {
				return err
			}
			keys = append(keys, k)
		}
		set, err := jwttest.JWKS(keys...)
		if err != nil {
			return err
		}
		http.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(set)
		})
		srv := &http.Server{Addr: *listen, ReadHeaderTimeout: 10 * time.Second}
		return srv.ListenAndServe()
	case "mint":
		keyFile := fs.String("key", "", "the key file")
		issuer := fs.String("issuer", "", "iss")
		user := fs.String("user", "", "preferred_username")
		client := fs.String("client", "", "azp")
		ttl := fs.Duration("ttl", time.Hour, "the time until exp (negative: expired)")
		var groups multi
		fs.Var(&groups, "group", "a group (more than once)")
		_ = fs.Parse(args[1:])
		k, err := load(*keyFile)
		if err != nil {
			return err
		}
		g := []string(groups)
		if g == nil {
			g = []string{}
		}
		tok, err := k.Sign(map[string]any{"iss": *issuer, "exp": time.Now().Add(*ttl).Unix(), "azp": *client,
			"preferred_username": *user, "groups": g})
		if err != nil {
			return err
		}
		fmt.Println(tok)
		return nil
	}
	return fmt.Errorf("unknown command %q", args[0])
}

func load(f string) (jwttest.Key, error) {
	b, err := os.ReadFile(f)
	if err != nil {
		return jwttest.Key{}, err
	}
	return jwttest.ParsePEM(b)
}
