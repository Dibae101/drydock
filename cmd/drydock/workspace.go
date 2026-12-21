package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

type workspaceFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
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
		jsonReply(w, files)
	}
}
func registerWorkspace(mux *http.ServeMux, historyDir string) {
	mux.HandleFunc("GET /api/workspace", workspaceHandler(filepath.Join(filepath.Dir(historyDir), "workspace-preview.json")))
}
