package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestActivityOnlyReadsCuratedFeed(t *testing.T) {
	dir := t.TempDir()
	feed := filepath.Join(dir, "activity.jsonl")
	good := "{\"at\":\"2026-01-01T00:00:00Z\",\"status\":\"done\",\"message\":\"Fixture checked\"}\n"
	if err := os.WriteFile(feed, []byte("not a published event\n"+good), 0600); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	activityHandler(feed).ServeHTTP(rec, httptest.NewRequest("GET", "/api/activity?file=unrelated", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Fixture checked") || strings.Contains(rec.Body.String(), "not a published event") {
		t.Fatal(rec.Code, rec.Body.String())
	}
}
