package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"drydock/internal/workflow"
)

func TestPreviewServesAssetsAndActualDemo(t *testing.T) {
	h := webHandler(t.TempDir())
	for path, expected := range map[string]string{"/": "No active project", "/app.js": "function selectWorkspaceTab", "/style.css": ":root"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), expected) {
			t.Fatalf("missing preview asset %s: %d", path, w.Code)
		}
		if path == "/" && (strings.Contains(w.Body.String(), "WORKSPACE EXPLORER") || strings.Contains(w.Body.String(), "Run Parcel check") || strings.Contains(w.Body.String(), "verified-rehearsal")) {
			t.Fatal("unexpected Explorer heading, demo, or rehearsal in the deployment workspace")
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/demo", nil))
	var out demoResult
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Stages) != 3 {
		t.Fatal("no fixture result", w.Code, w.Body.String())
	}
	if out.Stages[0].Stage != workflow.Failed || out.Stages[2].Stage != workflow.Verified || !out.Stages[2].Latest.Passed {
		t.Fatal("unexpected verification evidence", out)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/demo", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatal("mutation endpoint exposed", w.Code)
	}
}
