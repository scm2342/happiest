// fake-anthropic stands in for api.anthropic.com in the VM tests (plan 03). By default it answers 200 only when the
// bearer token is the expected setup token, and it logs each request (path, whether the token matched). With
// --scripted it is a fake Messages API for the real Claude Code (scripted.go).
//
//	fake-anthropic --listen 127.0.0.1:48000 --expect-token sk-ant-oat01-…
//	fake-anthropic --listen 127.0.0.1:48001 --scripted --record /tmp/requests.jsonl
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
	script := flag.Bool("scripted", false, "answer as a scripted Messages API (scripted.go)")
	record := flag.String("record", "", "with --scripted: append each request as one JSON line to this file")
	flag.Parse()
	if *script {
		log.Fatal(http.ListenAndServe(*listen, scripted(*record)))
	}
	log.Fatal(http.ListenAndServe(*listen, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		match := r.Header.Get("Authorization") == "Bearer "+*expect && *expect != ""
		log.Printf("%s %s token-match=%v x-api-key=%q", r.Method, r.URL.Path, match, r.Header.Get("X-Api-Key"))
		w.Header().Set("Content-Type", "application/json")
		if !match {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"type": "error", "error": map[string]any{"type": "authentication_error"}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"type": "message", "fake": "setup-token-ok", "path": r.URL.Path,
			"model": "claude-opus-5-5", "usage": map[string]any{"input_tokens": 1000, "output_tokens": 500}})
	})))
}
