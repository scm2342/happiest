// happiest-funnel-hook is the hook command of Claude Code in the session image (plan 06, "Hooks: no \"please
// continue\""; step F4). The managed settings (/etc/claude-code/managed-settings.json) call it:
//
//	happiest-funnel-hook <event>
//
// It sends the hook input (stdin) to $HAPPIEST_PROXY_URL/funnel/hook/<event> with the session token
// ($HAPPIEST_SESSION_TOKEN, header X-Happiest-Session), and prints the answer (a JSON object) on stdout. The pod
// gets no new secret: the launcher already sets both variables.
//
// Exit codes: 0, or 1 on each error, with one line on stderr. Then the session continues as without the hook: no
// context, and the stop is permitted (fail open). The program never exits with code 2: code 2 blocks the stop
// (spike F0-1).
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

const (
	maxInput  = 4 << 20
	maxAnswer = 1 << 20
	// timeout is less than the timeout of the hook in the managed settings.
	timeout = 10 * time.Second
)

var eventName = regexp.MustCompile(`^[A-Za-z]{1,40}$`)

func main() {
	code := 1
	defer func() {
		// A panic of Go exits with code 2, which blocks the stop.
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "happiest-funnel-hook: internal error: %v\n", r)
			code = 1
		}
		os.Exit(code)
	}()
	code = run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, os.Getenv, timeout)
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string, limit time.Duration) int {
	fail := func(format string, a ...any) int {
		msg := strings.ReplaceAll(fmt.Sprintf(format, a...), "\n", " ")
		fmt.Fprintf(stderr, "happiest-funnel-hook: %s\n", msg)
		return 1
	}
	if len(args) != 1 || !eventName.MatchString(args[0]) {
		return fail("usage: happiest-funnel-hook <event>")
	}
	event := args[0]
	base, token := strings.TrimRight(getenv("HAPPIEST_PROXY_URL"), "/"), getenv("HAPPIEST_SESSION_TOKEN")
	if base == "" || token == "" {
		return fail("HAPPIEST_PROXY_URL or HAPPIEST_SESSION_TOKEN is not set (not a session of happiest)")
	}
	input, err := io.ReadAll(io.LimitReader(stdin, maxInput+1))
	if err != nil || len(input) > maxInput {
		return fail("cannot read the hook input of %s", event)
	}
	req, err := http.NewRequest(http.MethodPost, base+"/funnel/hook/"+event, bytes.NewReader(input))
	if err != nil {
		return fail("%s: %v", event, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Happiest-Session", token)
	resp, err := (&http.Client{Timeout: limit}).Do(req)
	if err != nil {
		return fail("%s: the proxy does not answer: %v", event, err)
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil || len(answer) > maxAnswer {
		return fail("%s: cannot read the answer of the proxy", event)
	}
	if resp.StatusCode != http.StatusOK {
		return fail("%s: the proxy answered HTTP %d", event, resp.StatusCode)
	}
	// Claude Code adds plain text of SessionStart to the context: only a JSON object goes through.
	var obj map[string]any
	if json.Unmarshal(answer, &obj) != nil || obj == nil {
		return fail("%s: the answer of the proxy is not a JSON object", event)
	}
	if _, err := stdout.Write(answer); err != nil {
		return fail("%s: %v", event, err)
	}
	return 0
}
