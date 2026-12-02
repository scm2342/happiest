// git-test-server is a git host for the VM test k3s (plan 03): git smart HTTP through `git http-backend`, with HTTP
// Basic. It takes the place of GitLab, GitHub or Gitea; the VM has no network.
//
//	git-test-server --listen :48010 --root /srv/git --user tester --token secret --git /path/to/git
package main

import (
	"crypto/subtle"
	"flag"
	"log"
	"net/http"
	"net/http/cgi"
)

func main() {
	listen := flag.String("listen", ":48010", "address")
	root := flag.String("root", "/srv/git", "the directory of the bare repositories")
	user := flag.String("user", "tester", "the HTTP Basic user")
	token := flag.String("token", "", "the HTTP Basic password (the token of the user)")
	git := flag.String("git", "git", "the git binary")
	flag.Parse()

	backend := &cgi.Handler{
		Path: *git,
		Args: []string{"http-backend"},
		// REMOTE_USER permits git-receive-pack (push).
		Env: []string{"GIT_PROJECT_ROOT=" + *root, "GIT_HTTP_EXPORT_ALL=1", "REMOTE_USER=" + *user},
	}
	http.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || subtle.ConstantTimeCompare([]byte(u), []byte(*user)) != 1 ||
			subtle.ConstantTimeCompare([]byte(p), []byte(*token)) != 1 {
			log.Printf("refused %s %s (user %q)", r.Method, r.URL.Path, u)
			w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		log.Printf("%s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
		backend.ServeHTTP(w, r)
	}))
	log.Printf("listening on %s", *listen)
	log.Fatal(http.ListenAndServe(*listen, nil))
}
