package main

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

const workspaceToolsPath = ".drydock/tool-catalog.json"
const workspaceToolLimit = 1000
const workspaceToolFileLimit = 2 << 20

type workspaceTool struct {
	ID, Label, Category, Guide, Summary, Executable, Documentation string
}

var workspaceToolID = regexp.MustCompile("^[a-z][a-z0-9-]{2,39}$")
var workspaceExecutable = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9.+_-]{0,63}$")

func validateWorkspaceTool(entry workspaceTool) bool {
	link, err := url.Parse(entry.Guide)
	if err != nil || len(entry.Guide) > 512 || link.Scheme != "https" || link.User != nil || link.Host == "" ||
		link.Port() != "" || link.RawQuery != "" || link.Fragment != "" || net.ParseIP(link.Hostname()) != nil ||
		!validSSHAddress(link.Hostname()) || !strings.Contains(link.Hostname(), ".") ||
		strings.HasSuffix(strings.ToLower(strings.TrimSuffix(link.Hostname(), ".")), ".local") {
		return false
	}
	title := func(s string, n int) bool {
		return strings.TrimSpace(s) == s && !strings.ContainsAny(s, "\r\n\t<>") && safeAgentText(s, n)
	}
	return workspaceToolID.MatchString(entry.ID) && title(entry.Label, 80) && title(entry.Category, 60) && title(entry.Summary, 240) &&
		(entry.Executable == "" || workspaceExecutable.MatchString(entry.Executable)) &&
		(entry.Documentation == "" || (len(entry.Documentation) >= 80 && safeAgentText(entry.Documentation, 1900)))
}
func readWorkspaceToolsAt(name string) ([]workspaceTool, error) {
	info, err := os.Lstat(name)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > workspaceToolFileLimit {
		return nil, errors.New("the workspace tool catalog must be a private regular file")
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, workspaceToolFileLimit+1))
	d.DisallowUnknownFields()
	var entries []workspaceTool
	if d.Decode(&entries) != nil || d.Decode(new(any)) != io.EOF || len(entries) > workspaceToolLimit {
		return nil, errors.New("the workspace tool catalog is invalid or oversized")
	}
	ids, labels := map[string]bool{}, map[string]bool{}
	for _, t := range integrations {
		ids[strings.ToLower(t.ID)] = true
		labels[strings.ToLower(t.Label)] = true
	}
	for _, t := range entries {
		label := strings.ToLower(t.Label)
		if !validateWorkspaceTool(t) || ids[t.ID] || labels[label] {
			return nil, errors.New("the workspace tool catalog contains an invalid or duplicate tool")
		}
		ids[t.ID] = true
		labels[label] = true
	}
	return entries, nil
}
func (t workspaceTool) integration() integration {
	return integration{ID: t.ID, Label: t.Label, Category: t.Category, Mode: "guided", Guide: t.Guide, Summary: t.Summary, executable: t.Executable}
}
func workspaceIntegrations() ([]integration, error) {
	entries, err := readWorkspaceToolsAt(workspaceToolsPath)
	out := append([]integration(nil), integrations...)
	for _, entry := range entries {
		out = append(out, entry.integration())
	}
	return out, err
}
func lookupWorkspaceTool(id string) (workspaceTool, bool) {
	entries, err := readWorkspaceToolsAt(workspaceToolsPath)
	if err != nil {
		return workspaceTool{}, false
	}
	for _, entry := range entries {
		if entry.ID == id {
			return entry, true
		}
	}
	return workspaceTool{}, false
}

func addWorkspaceToolAt(path string, entry workspaceTool) error {
	if !validateWorkspaceTool(entry) {
		return errors.New("Use a unique tool name and ID, an HTTPS documentation URL, and plain text without credentials.")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errors.New("Could not open the private tool catalog directory.")
	}
	d, err := os.Lstat(dir)
	if err != nil || !d.IsDir() || d.Mode().Perm()&0077 != 0 {
		return errors.New("The tool catalog directory must be private.")
	}
	if info, err := os.Lstat(path); err == nil && (!info.Mode().IsRegular() || info.Size() > workspaceToolFileLimit) {
		return errors.New("The tool catalog is not a valid private file.")
	}
	entries, err := readWorkspaceToolsAt(path)
	if err != nil {
		return err
	}
	if len(entries) >= workspaceToolLimit {
		return errors.New("The workspace already has the maximum number of registered tools.")
	}
	for _, t := range integrations {
		if strings.EqualFold(t.ID, entry.ID) || strings.EqualFold(t.Label, entry.Label) {
			return errors.New("That ID or name already belongs to a built-in tool.")
		}
	}
	for _, t := range entries {
		if t.ID == entry.ID || strings.EqualFold(t.Label, entry.Label) {
			return errors.New("That ID or name is already registered.")
		}
	}
	data, err := json.Marshal(append(entries, entry))
	if err != nil || len(data) > workspaceToolFileLimit {
		return errors.New("The catalog would exceed its size limit.")
	}
	f, err := os.CreateTemp(dir, ".tool-catalog-")
	if err != nil {
		return errors.New("Could not write the private tool catalog.")
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil || os.Rename(f.Name(), path) != nil {
		return errors.New("Could not save the new tool. The catalog was not updated.")
	}
	return nil
}

func registerWorkspaceTools(mux *http.ServeMux) {
	registerWorkspaceToolsAt(mux, workspaceToolsPath)
}
func registerWorkspaceToolsAt(mux *http.ServeMux, path string) {
	var lock sync.Mutex
	mux.HandleFunc("POST /api/integrations/workspace-tool", func(w http.ResponseWriter, r *http.Request) {
		if !dockerLocalOrigin(r) {
			http.Error(w, "Open the local workspace.", 403)
			return
		}
		var t workspaceTool
		if !decodeLocalJSON(w, r, &t) {
			return
		}
		lock.Lock()
		defer lock.Unlock()
		if err := addWorkspaceToolAt(path, t); err != nil {
			http.Error(w, err.Error(), 409)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusCreated)
		conversationJSON(w, t.integration())
	})
}
