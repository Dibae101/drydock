package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func staticFixture(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, body := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(f, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestStaticPreviewArchiveAndLoopback(t *testing.T) {
	fixture := staticFixture(t, map[string]string{
		"project-main/index.html":      `<link rel="stylesheet" href="assets/site.css"><h1>Static preview</h1><script src="bad.js"></script>`,
		"project-main/assets/site.css": "h1 {color: blue}",
		"project-main/.env":            "not published",
		"project-main/bad.js":          "not published",
	})
	client := &http.Client{Transport: reviewTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://codeload.github.com/sample/project/zip/refs/heads/main" || r.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected request: %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(fixture))}, nil
	})}
	m := http.NewServeMux()
	registerStaticPreview(m, client)
	post := func(route, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		m.ServeHTTP(w, localConversationRequest(route, body))
		return w
	}
	w := post("/api/static-preview/start", `{"url":"https://github.com/sample/project","branch":"main"}`)
	var result staticPreviewResult
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Files != 2 || !strings.HasPrefix(result.URL, "http://127.0.0.1:") {
		t.Fatalf("preview response %d %s", w.Code, w.Body.String())
	}
	defer post("/api/static-preview/stop", `{"id":"`+result.ID+`"}`)
	httpClient := fixedClient(2 * time.Second)
	for name, bits := range map[string]string{"": "Static preview", "assets/site.css": "color: blue", ".env": "", "bad.js": ""} {
		res, err := httpClient.Get(result.URL + name)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if bits == "" {
			if res.StatusCode != 404 {
				t.Fatalf("unexpected asset %q", name)
			}
			continue
		}
		if res.StatusCode != 200 || !strings.Contains(string(data), bits) || !strings.Contains(res.Header.Get("Content-Security-Policy"), "default-src 'none'") {
			t.Fatalf("missing asset or sandbox for %q", name)
		}
	}
	post("/api/static-preview/stop", `{"id":"`+result.ID+`"}`)
	if res, err := httpClient.Get(result.URL); err == nil {
		res.Body.Close()
		t.Fatal("listener remained open after stop")
	}
}

func TestStaticPreviewRejectsTraversalAndBuildProjects(t *testing.T) {
	for _, extra := range []string{"project/../escaped.css", "project/package.json", "other/assets.css", "project/INDEX.HTML"} {
		_, err := staticArchiveFiles(staticFixture(t, map[string]string{"project/index.html": "<h1>test</h1>", extra: "bad"}))
		if err == nil {
			t.Fatalf("unexpected preview for %q", extra)
		}
	}
}
