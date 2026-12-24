package main

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type reviewTransport func(*http.Request) (*http.Response, error)

func (f reviewTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPublicRepoSourceReviewUsesPinnedSelectedEvidence(t *testing.T) {
	sha := strings.Repeat("b", 40)
	reply := func(s string) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(s))}, nil
	}
	client := &http.Client{Transport: reviewTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.github.com" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected GitHub request %s", r.URL.Host)
		}
		switch r.URL.Path {
		case "/repos/sample/project/commits":
			return reply(fmt.Sprintf("[{\"sha\":%q}]", sha))
		case "/repos/sample/project/git/trees/" + sha:
			return reply("{\"tree\":[{\"path\":\"README.md\",\"type\":\"blob\",\"mode\":\"100644\"},{\"path\":\"src/example/cli.py\",\"type\":\"blob\",\"mode\":\"100644\"},{\"path\":\".env\",\"type\":\"blob\",\"mode\":\"100644\"},{\"path\":\"Dockerfile\",\"type\":\"blob\",\"mode\":\"120000\"}]}")
		case "/repos/sample/project/contents/README.md", "/repos/sample/project/contents/src/example/cli.py":
			if r.URL.Query().Get("ref") != sha {
				t.Error("read was not pinned")
			}
			content := "read-only source evidence"
			if strings.HasSuffix(r.URL.Path, "README.md") {
				content += "\ntoken=do-not-send-that"
			}
			return reply(fmt.Sprintf("{\"type\":\"file\",\"encoding\":\"base64\",\"size\":%d,\"content\":%q}", len(content), base64.StdEncoding.EncodeToString([]byte(content))))
		}
		return nil, fmt.Errorf("file not allowed: %s", r.URL.Path)
	})}
	mux := http.NewServeMux()
	registerRepoSourceReview(mux, func(_ *http.Request, messages []chatTurn) (string, error) {
		if len(messages) != 2 || !strings.Contains(messages[0].Content, "untrusted evidence") || !strings.Contains(messages[0].Content, "Do not ask whether to serve the app publicly") || !strings.Contains(messages[1].Content, "src/example/cli.py") ||
			!strings.Contains(messages[1].Content, "read-only source evidence") || strings.Contains(messages[1].Content, "do-not-send-that") ||
			strings.Contains(messages[1].Content, ".env") || strings.Contains(messages[1].Content, "Dockerfile") {
			t.Errorf("unexpected prompt evidence")
		}
		return `{"stack":["This is a CLI."],"deployment":["Run locally first."],"confirm":["Confirm the Python version."]}`, nil
	}, client)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, localConversationRequest("/api/repo-review", "{\"url\":\"https://github.com/sample/project\",\"target\":\"local\"}"))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "This is a CLI.") || !strings.Contains(w.Body.String(), sha) {
		t.Fatalf("source review: %d %s", w.Code, w.Body.String())
	}
	missing := http.NewServeMux()
	registerRepoSourceReview(missing, func(_ *http.Request, _ []chatTurn) (string, error) {
		return "", errMuseNotConfigured
	}, client)
	w = httptest.NewRecorder()
	missing.ServeHTTP(w, localConversationRequest("/api/repo-review", "{\"url\":\"https://github.com/sample/project\"}"))
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "not configured") {
		t.Fatalf("missing model not distinguished: %d %s", w.Code, w.Body.String())
	}

}

func TestRepoReviewSummaryAndRuntimeEvidence(t *testing.T) {
	if _, ok := parseRepoReview("{\"stack\":[\"Django\"],\"deployment\":[\"Use a production WSGI server\"],\"confirm\":[\"Which database?\"]}"); !ok {
		t.Fatal("structured review rejected")
	}
	if _, ok := parseRepoReview("Deployment review without structured findings"); ok {
		t.Fatal("unstructured review accepted")
	}
	if reviewSourceRank("greatcart/wsgi.py") == 0 || reviewSourceRank("greatcart/settings.py") == 0 || reviewSourceRank(".env") != 0 {
		t.Fatal("unexpected source selection")
	}
	ex := repoExcerpt("greatcart/settings.py", []byte("unrelated\nDATABASES = {\n    'ENGINE': 'django.db.backends.sqlite3',\n    'PASSWORD': 'never-send-this',\n}\n"))
	if !strings.Contains(ex.Text, "django.db.backends.sqlite3") || strings.Contains(ex.Text, "never-send-this") || !ex.Excerpt {
		t.Fatalf("incorrect evidence %q", ex.Text)
	}
}

func TestSourceDiscoveryHandlesSingleFileAndNestedServices(t *testing.T) {
	for _, tc := range []struct {
		path string
		rank int
	}{
		{"resize_images.py", 10},
		{"services/payments/pom.xml", 9},
		{"API/API.csproj", 11},
		{"global.json", 11},
		{"services/payments/src/main/java/example/Payments.java", 10},
		{"worker/src/entry.gleam", 10},
		{".private/process.py", 0},
		{"secrets/loader.py", 0},
		{"services/target/generated.java", 0},
		{"frontend/node_modules/package.json", 0},
		{"test.env", 0},
	} {
		if rank := reviewSourceRank(tc.path); rank != tc.rank {
			t.Errorf("%s rank %d, want %d", tc.path, rank, tc.rank)
		}
	}
}

func TestRequestedPublicCommitNeverFallsBackToHead(t *testing.T) {
	pin := strings.Repeat("a", 40)
	client := &http.Client{Transport: reviewTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Path {
		case "/repos/sample/project/commits/" + pin:
			body = fmt.Sprintf("{\"sha\":%q}", pin)
		case "/repos/sample/project/git/trees/" + pin:
			body = `{"tree":[{"path":"README.md","type":"blob","mode":"100644"}]}`
		case "/repos/sample/project/contents/README.md":
			if r.URL.Query().Get("ref") != pin {
				t.Error("source did not use exact pin")
			}
			body = `{"type":"file","encoding":"base64","size":5,"content":"aGVsbG8="}`
		default:
			t.Errorf("unexpected lookup, possibly default branch: %s", r.URL.Path)
			return nil, fmt.Errorf("unexpected GitHub query")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	got, files, err := publicRepoExcerptsAt(httptest.NewRequest("GET", "http://127.0.0.1", nil), client, "sample/project", pin)
	if err != nil || got != pin || len(files) != 1 {
		t.Fatalf("%s %v %v", got, files, err)
	}
}
