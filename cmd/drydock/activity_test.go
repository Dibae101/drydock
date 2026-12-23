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

func TestDesktopActivityRoute(t *testing.T) {
	previous := desktopSecret
	t.Cleanup(func() { desktopSecret = previous })
	desktopSecret = strings.Repeat("s", 64)
	dir := t.TempDir()
	feed := `{"at":"2026-01-01T00:00:00Z","status":"done","message":"Fixture checked"}` + "\n" + `{"at":"2026-01-01T00:00:01Z","status":"done","message":"password: dummy-not-for-display"}`
	if err := os.WriteFile(filepath.Join(dir, "activity.jsonl"), []byte(feed), 0600); err != nil {
		t.Fatal(err)
	}
	app := webHandler(filepath.Join(dir, "runs"))
	request := func(key string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://127.0.0.1:8766/api/activity", nil)
		r.Header.Set("X-Drydock-Desktop", key)
		r.Header.Set("X-Drydock-Conversation", "1")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	if bad := request(""); bad.Code != 403 {
		t.Fatal("activity was not protected")
	}
	if good := request(desktopSecret); good.Code != 200 || !strings.Contains(good.Body.String(), "Fixture checked") || strings.Contains(good.Body.String(), "dummy-not-for-display") {
		t.Fatal("activity route did not return only the allowed summary")
	}
}
