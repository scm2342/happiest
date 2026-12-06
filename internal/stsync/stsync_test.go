package stsync

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShareAndPair(t *testing.T) {
	var calls []string
	bodies := map[string]map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "k" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		calls = append(calls, r.Method+" "+r.URL.Path)
		b, _ := io.ReadAll(r.Body)
		if len(b) > 0 {
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			bodies[r.Method+" "+r.URL.Path] = m
		}
		if r.URL.Path == "/rest/system/status" {
			_, _ = io.WriteString(w, `{"myID":"DAEMON"}`)
		}
	}))
	defer srv.Close()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "w1"), 0o755); err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(t.TempDir(), "key")
	_ = os.WriteFile(keyFile, []byte("k\n"), 0o600)
	c, err := FromFiles(srv.URL, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if id, err := c.ID(ctx); err != nil || id != "DAEMON" {
		t.Fatalf("id %q %v", id, err)
	}
	if err := c.Pair(ctx, "LAPTOP", "laptop", nil); err != nil {
		t.Fatal(err)
	}
	d := bodies["PUT /rest/config/devices/LAPTOP"]
	if d["autoAcceptFolders"] != false || d["addresses"].([]any)[0] != "dynamic" {
		t.Errorf("device %v", d)
	}
	if err := c.Share(ctx, root, "w1", []string{"LAPTOP"}); err != nil {
		t.Fatal(err)
	}
	f := bodies["PUT /rest/config/folders/ws-w1"]
	if f["path"] != filepath.Join(root, "w1") || f["type"] != "sendreceive" {
		t.Errorf("folder %v", f)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "w1", ".stignore")); !strings.Contains(string(b), ".git\n") || !strings.Contains(string(b), ".w\n") {
		t.Errorf(".stignore %q", b)
	}
	for _, bad := range []string{"../x", "", "none", "a/b"} {
		if err := c.Share(ctx, root, bad, nil); err == nil {
			t.Errorf("share %q accepted", bad)
		}
	}
	if id, err := ResolveDevice([]Device{{DeviceID: "LAPTOP", Name: "Laptop"}}, "laptop"); err != nil || id != "LAPTOP" {
		t.Errorf("resolve %q %v", id, err)
	}
	if _, err := ResolveDevice(nil, "x"); err == nil {
		t.Error("resolve of an unknown device")
	}
}
