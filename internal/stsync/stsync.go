// Package stsync drives the Syncthing of the daemon pod (plan 02, "Workspaces": sync with the laptop; ADR-0015). The
// container "sync" of the daemon pod runs Syncthing with the workspaces of the user. The user pairs a laptop and
// shares a workspace with `happiest-sync` in the terminal of the daemon pod. .git, .direnv and .w (the worktrees of
// the tasks of the work funnel) are not synced.
//
// The REST API of Syncthing listens only on 127.0.0.1 of the pod; its API key is in a file of the shared directory
// /run/happiest/sync (the session pods cannot reach the daemon pod on this port).
package stsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"
)

// FolderPrefix is the start of the folder ID of a workspace.
const FolderPrefix = "ws-"

// Ignores are the ignore patterns of each shared workspace.
var Ignores = []string{".git", ".direnv", ".w"}

// Client talks to the REST API of one Syncthing.
type Client struct {
	URL    string // http://127.0.0.1:8384
	APIKey string
	HTTP   *http.Client
}

// FromFiles makes a client with the API key of a file.
func FromFiles(url, keyFile string) (*Client, error) {
	b, err := os.ReadFile(keyFile)
	if err != nil {
		return nil, fmt.Errorf("the API key of Syncthing: %w (is the container sync running?)", err)
	}
	return &Client{URL: url, APIKey: strings.TrimSpace(string(b))}, nil
}

func (c *Client) do(ctx context.Context, method, p string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL+p, rd)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", c.APIKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("syncthing %s %s: HTTP %d: %s", method, p, resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

// ID gives the device ID of this Syncthing.
func (c *Client) ID(ctx context.Context) (string, error) {
	var st struct {
		MyID string `json:"myID"`
	}
	if err := c.do(ctx, http.MethodGet, "/rest/system/status", nil, &st); err != nil {
		return "", err
	}
	return st.MyID, nil
}

// WaitID waits until the API answers, and gives the device ID.
func (c *Client) WaitID(ctx context.Context) (string, error) {
	for {
		id, err := c.ID(ctx)
		if err == nil {
			return id, nil
		}
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("syncthing does not answer: %w", err)
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// Device is a paired device.
type Device struct {
	DeviceID  string   `json:"deviceID"`
	Name      string   `json:"name"`
	Addresses []string `json:"addresses"`
}

// Folder is a shared folder.
type Folder struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Path    string `json:"path"`
	Type    string `json:"type"`
	Devices []struct {
		DeviceID string `json:"deviceID"`
	} `json:"devices"`
	Paused bool `json:"paused"`
}

// Devices lists the devices (also this one).
func (c *Client) Devices(ctx context.Context) ([]Device, error) {
	var ds []Device
	return ds, c.do(ctx, http.MethodGet, "/rest/config/devices", nil, &ds)
}

// Folders lists the folders.
func (c *Client) Folders(ctx context.Context) ([]Folder, error) {
	var fs []Folder
	return fs, c.do(ctx, http.MethodGet, "/rest/config/folders", nil, &fs)
}

// Prepare sets the options of happiest: no usage reports, no crash reports, no default folder.
func (c *Client) Prepare(ctx context.Context) error {
	return c.do(ctx, http.MethodPatch, "/rest/config/options", map[string]any{
		"urAccepted": -1, "crashReportingEnabled": false, "autoUpgradeIntervalH": 0,
	}, nil)
}

// Pair adds (or changes) a device. addresses empty: "dynamic" (discovery and relays).
func (c *Client) Pair(ctx context.Context, id, name string, addresses []string) error {
	if len(addresses) == 0 {
		addresses = []string{"dynamic"}
	}
	return c.do(ctx, http.MethodPut, "/rest/config/devices/"+url.PathEscape(id), map[string]any{
		"deviceID": id, "name": name, "addresses": addresses,
		// A folder comes from this side only: the laptop cannot add a folder to the daemon.
		"autoAcceptFolders": false,
	}, nil)
}

// Unpair removes a device.
func (c *Client) Unpair(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/rest/config/devices/"+url.PathEscape(id), nil, nil)
}

// FolderID is the folder ID of the workspace name.
func FolderID(name string) string { return FolderPrefix + name }

// Share shares the workspace directory root/name with the devices (IDs). It sets the ignore patterns first.
func (c *Client) Share(ctx context.Context, root, name string, devices []string) error {
	if name == "" || strings.ContainsAny(name, "/\\") || name == "." || name == ".." {
		return fmt.Errorf("bad workspace name %q", name)
	}
	dir := path.Join(root, name)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return fmt.Errorf("no workspace %s", dir)
	}
	// The ignore file first, so that the first scan does not take .git.
	if err := os.WriteFile(path.Join(dir, ".stignore"), []byte(strings.Join(Ignores, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	devs := make([]map[string]any, 0, len(devices))
	for _, d := range devices {
		devs = append(devs, map[string]any{"deviceID": d})
	}
	return c.do(ctx, http.MethodPut, "/rest/config/folders/"+url.PathEscape(FolderID(name)), map[string]any{
		"id": FolderID(name), "label": name, "path": dir, "type": "sendreceive", "devices": devs,
		"fsWatcherEnabled": true, "rescanIntervalS": 3600,
	}, nil)
}

// Unshare stops the sync of the workspace (the files stay).
func (c *Client) Unshare(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, "/rest/config/folders/"+url.PathEscape(FolderID(name)), nil, nil)
}

// Connected gives the connection state of each paired device.
func (c *Client) Connected(ctx context.Context) (map[string]bool, error) {
	var st struct {
		Connections map[string]struct {
			Connected bool `json:"connected"`
		} `json:"connections"`
	}
	if err := c.do(ctx, http.MethodGet, "/rest/system/connections", nil, &st); err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for id, s := range st.Connections {
		out[id] = s.Connected
	}
	return out, nil
}

// ResolveDevice gives the device ID of a name or an ID of a paired device.
func ResolveDevice(devs []Device, nameOrID string) (string, error) {
	for _, d := range devs {
		if d.DeviceID == nameOrID || strings.EqualFold(d.Name, nameOrID) {
			return d.DeviceID, nil
		}
	}
	return "", errors.New("no paired device " + nameOrID + " (happiest-sync pair DEVICE-ID --name NAME)")
}
