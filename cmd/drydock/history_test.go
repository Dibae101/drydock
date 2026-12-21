package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSavedRunCanReopenWithOriginalFailure(t *testing.T) {
	dir := t.TempDir()
	first := webHandler(dir)
	forbidden := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/runs", strings.NewReader("{}"))
	forbidden.Header.Set("Content-Type", "application/json")
	forbidden.Header.Set("Origin", "https://example.invalid")
	rec := httptest.NewRecorder()
	first.ServeHTTP(rec, forbidden)
	if rec.Code != 400 {
		t.Fatal("cross-origin request accepted")
	}
	req := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/runs", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	first.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatal(rec.Code, rec.Body.String())
	}
	second := webHandler(dir)
	rec = httptest.NewRecorder()
	second.ServeHTTP(rec, httptest.NewRequest("GET", "/api/runs", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "\"stage\":\"failed\"") || !strings.Contains(rec.Body.String(), "\"stage\":\"verified\"") {
		t.Fatal("history not reconstructed", rec.Code, rec.Body.String())
	}
	rows, err := recentRuns(dir)
	if err != nil || len(rows) != 1 || rows[0].Result.Stages[0].Latest.Passed || !rows[0].Result.Stages[2].Latest.Passed {
		t.Fatal("saved evidence distorted", rows, err)
	}
}
