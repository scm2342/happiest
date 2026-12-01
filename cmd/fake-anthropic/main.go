// fake-anthropic stands in for api.anthropic.com in the VM test (plan 03): it answers 200 only when the bearer
// token is the expected setup token, and it logs each request (path, whether the token matched).
//
//	fake-anthropic --listen 127.0.0.1:48000 --expect-token sk-ant-oat01-…
package main

import (
	"encoding/json"
	"flag"
	"log"
	"net/http"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:48000", "address")
	expect := flag.String("expect-token", "", "the setup token that happiest-proxy must send")
	flag.Parse()
	log.Fatal(http.ListenAndServe(*listen, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		match := r.Header.Get("Authorization") == "Bearer "+*expect && *expect != ""
		log.Printf("%s %s token-match=%v x-api-key=%q", r.Method, r.URL.Path, match, r.Header.Get("X-Api-Key"))
		w.Header().Set("Content-Type", "application/json")
		if !match {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"type": "error", "error": map[string]any{"type": "authentication_error"}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"type": "message", "fake": "setup-token-ok", "path": r.URL.Path})
	})))
}
