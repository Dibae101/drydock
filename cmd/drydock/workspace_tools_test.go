package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func catalogFixture() workspaceTool {
	return workspaceTool{ID: "fixture-ci", Label: "Fixture CI", Category: "CI/CD", Guide: "https://docs.example.com/fixture/guide", Summary: "Runs repeatable build checks.", Executable: "fixture-ci", Documentation: "The demonstration manual explains how the runner reports build artifacts and separates inspection, planning and release approval."}
}

func TestWorkspaceToolRegistrationIsPrivateAndDataOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".drydock", "tool-catalog.json")
	mux := http.NewServeMux()
	registerWorkspaceToolsAt(mux, path)
	post := func(raw string, origin string) *httptest.ResponseRecorder {
		t.Helper()
		r := localConversationRequest("/api/integrations/workspace-tool", raw)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	t1 := catalogFixture()
	b, _ := json.Marshal(t1)
	if w := post(string(b), "http://untrusted.example"); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("untrusted request wrote a catalog")
	}
	origin := "http://127.0.0.1:8765"
	if w := post(strings.TrimSuffix(string(b), "}")+`,"Script":"sh -c id"}`, origin); w.Code != 400 {
		t.Fatal("script field admitted", w.Code)
	}
	response := post(string(b), origin)
	if response.Code != 201 {
		t.Fatal(response.Code, response.Body.String())
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("catalog is not private", err)
	}
	rows, err := readWorkspaceToolsAt(path)
	if err != nil || len(rows) != 1 || rows[0] != t1 {
		t.Fatal(rows, err)
	}
	tool := rows[0].integration()
	if tool.Mode != "guided" || tool.pkg != "" || tool.executable != "fixture-ci" {
		t.Fatal("registration gained install or apply access")
	}
	if w := post(string(b), origin); w.Code != 409 {
		t.Fatal("duplicate accepted", w.Code)
	}
}
func TestWorkspaceToolCatalogValidatesLargeSetsAndRejectsUnsafeMetadata(t *testing.T) {
	for _, mutate := range []func(*workspaceTool){
		func(t *workspaceTool) { t.Executable = "x'; arbitrary" },
		func(t *workspaceTool) { t.Guide = "http://example.com" },
		func(t *workspaceTool) { t.Guide = "https://localhost/admin" },
		func(t *workspaceTool) { t.Guide = "https://127.0.0.1/docs" },
		func(t *workspaceTool) { t.Guide = "https://user:password@example.com/" },
		func(t *workspaceTool) { t.Guide = "https://example.com/docs?token=never" },
		func(t *workspaceTool) { t.Label = "<b>inject</b>" },
	} {
		x := catalogFixture()
		mutate(&x)
		if validateWorkspaceTool(x) {
			t.Fatal("unsafe tool accepted", x)
		}
	}
	path := filepath.Join(t.TempDir(), "tools.json")
	var entries []workspaceTool
	for i := 0; i < workspaceToolLimit; i++ {
		x := catalogFixture()
		x.ID = fmt.Sprintf("fixture-ci-%d", i)
		x.Label = fmt.Sprintf("Fixture CI %d", i)
		entries = append(entries, x)
	}
	raw, _ := json.Marshal(entries)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	rows, err := readWorkspaceToolsAt(path)
	if err != nil || len(rows) != workspaceToolLimit {
		t.Fatal("large catalog failed", len(rows), err)
	}
	entries[0].ID = "terraform"
	raw, _ = json.Marshal(entries)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readWorkspaceToolsAt(path); err == nil {
		t.Fatal("custom registration shadowed a known tool")
	}
}
