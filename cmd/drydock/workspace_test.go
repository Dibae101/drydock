package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceSeesOnlyPlannedDeploymentArtifacts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prepared.json")
	fixture := `[{"path":"cmd/drydock/main.go","content":"application-only"},{"path":"deploy/target.example.yaml","content":"example"}]`
	if err := os.WriteFile(path, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("GET", "/api/workspace", nil)
	request.Header.Set("X-Drydock-Workspace", "tree")
	rec := httptest.NewRecorder()
	workspaceHandler(path).ServeHTTP(rec, request)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "deploy/target.example.yaml") || strings.Contains(rec.Body.String(), "application-only") {
		t.Fatal(rec.Code, rec.Body.String())
	}
}
