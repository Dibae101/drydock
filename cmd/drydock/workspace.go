package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type workspaceFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Status  string `json:"status"`
}

func workspaceHandler(path string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// This is a fixed, prepared project preview, not an arbitrary file browser.
		if r.Header.Get("X-Drydock-Workspace") != "tree" {
			http.Error(w, "workspace view required", 403)
			return
		}
		f, err := os.Open(path)
		if err != nil {
			http.Error(w, "workspace preview not prepared", 404)
			return
		}
		defer f.Close()
		var files []workspaceFile
		if json.NewDecoder(io.LimitReader(f, 512<<10)).Decode(&files) != nil || len(files) > 120 {
			http.Error(w, "workspace preview invalid", 500)
			return
		}
		allowed := map[string]string{
			"deploy/target.example.yaml":        "Example configuration",
			"deploy/ansible/docker-runner.yaml": "Draft; not applied",
			"deploy/checks/docker-readiness.sh": "Saved check; prior equivalent AWS checks passed",
		}
		visible := make([]workspaceFile, 0, len(allowed))
		seen := map[string]bool{}
		for _, file := range files {
			if status, ok := allowed[file.Path]; ok && !seen[file.Path] {
				file.Status = status
				visible = append(visible, file)
				seen[file.Path] = true
			}
		}
		jsonReply(w, visible)
	}
}

// Return opaque IDs for configured destinations, without reading keys or contacting a server.
func workspaceProfiles(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Drydock-Workspace") != "profiles" || (r.Host != "localhost:8765" && r.Host != "127.0.0.1:8765") {
		http.Error(w, "local workspace view required", http.StatusForbidden)
		return
	}
	profiles := map[string]string{"local": "local"}
	for _, target := range []string{"aws", "azure"} {
		if _, ok, err := sshProfileArgs(target); !ok || err != nil {
			continue
		}
		prefix := "DRYDOCK_" + strings.ToUpper(target) + "_SSH_"
		host := strings.ToLower(os.Getenv(prefix + "HOST"))
		user := os.Getenv(prefix + "USER")
		profiles[target] = digestString(target + "\x00" + host + "\x00" + user)
	}
	w.Header().Set("Cache-Control", "no-store")
	jsonReply(w, profiles)
}
func registerWorkspace(mux *http.ServeMux, historyDir string) {
	mux.HandleFunc("GET /api/workspace/profiles", workspaceProfiles)
	mux.HandleFunc("GET /api/workspace", workspaceHandler(filepath.Join(filepath.Dir(historyDir), "workspace-preview.json")))
}
