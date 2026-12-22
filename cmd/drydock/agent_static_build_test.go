package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestStaticBuildInspectOnlyReadsReviewedIndexRevision(t *testing.T) {
	const repo = "fixture/static-site"
	rev := strings.Repeat("a", 40)
	evidence := &agentEvidenceStore{}
	evidence.remember(repo, rev, []repoReviewExcerpt{{Path: "index.html", Text: "<p>healthy</p>"}})
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	f, err := z.Create("static-site-pin/index.html")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(f, "<p>healthy</p>")
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	calls := 0
	client := &http.Client{Transport: agentDocTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.String() != "https://codeload.github.com/"+repo+"/zip/"+rev || r.Header.Get("Authorization") != "" {
			t.Fatal("invalid public archive request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(archive.Bytes()))}, nil
	})}
	mux := http.NewServeMux()
	registerAgentStaticBuild(mux, evidence, client)
	check := func(revision, origin string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(agentStaticBuildRequest{repo, revision})
		r := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/agent/static-build/inspect", bytes.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Drydock-Conversation", "1")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	const local = "http://127.0.0.1:8765"
	if w := check(rev, "https://foreign.example"); w.Code != 403 || calls != 0 {
		t.Fatalf("foreign origin %d", w.Code)
	}
	if w := check(strings.Repeat("b", 40), local); w.Code != 409 || calls != 0 {
		t.Fatalf("unreviewed commit %d", w.Code)
	}
	w := check(rev, local)
	if w.Code != 200 || calls != 1 || !strings.Contains(w.Body.String(), "index.html") || strings.Contains(w.Body.String(), "<p>") {
		t.Fatalf("inspection %d %s", w.Code, w.Body.String())
	}
}

func TestStaticBuildInspectLive(t *testing.T) {
	if os.Getenv("DRYDOCK_STATIC_INSPECT_LIVE") != "1" {
		t.Skip("opt-in public source fixture")
	}
	const repo = "octocat/Spoon-Knife"
	const rev = "d0dd1f61b33d64e29d8bc1372a94ef6a2fee76a9"
	request := httptest.NewRequest("GET", "http://127.0.0.1:8765", nil)
	actual, files, err := publicRepoExcerpts(request, fixedClient(6*time.Second), repo)
	if err != nil || actual != rev {
		t.Fatalf("unexpected source: %s %v", actual, err)
	}
	cache := &agentEvidenceStore{}
	cache.remember(repo, rev, files)
	mux := http.NewServeMux()
	registerAgentStaticBuild(mux, cache, fixedClient(18*time.Second))
	data, _ := json.Marshal(agentStaticBuildRequest{repo, rev})
	request = httptest.NewRequest("POST", "http://127.0.0.1:8765/api/agent/static-build/inspect", bytes.NewReader(data))
	request.Header.Set("Origin", "http://127.0.0.1:8765")
	request.Header.Set("X-Drydock-Conversation", "1")
	request.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, request)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "62d896ff4a3dbbb41d9376a5321374906dd55279a56f1ef72e416881f580a683") {
		t.Fatalf("live fixture %d %s", w.Code, w.Body.String())
	}
	t.Log("live public archive matched the locally assembled bundle")
}
