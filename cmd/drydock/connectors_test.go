package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

type connectorTransport func(*http.Request) (*http.Response, error)

func (f connectorTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestConnectorsDesktopFixture(t *testing.T) {
	const token = "dummy-connector-value-57"
	var calls []string
	var modelCalls int
	client := fixedClient(time.Second)
	client.Transport = connectorTransport(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.String())
		status, body := 200, ""
		switch r.URL.String() {
		case "https://api.github.com/user":
			if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+token {
				t.Fatal("invalid GitHub check")
			}
			body = `{"login":"fixture"}`
		case "https://jenkins.example/ci/whoAmI/api/json":
			u, p, ok := r.BasicAuth()
			if r.Method != "GET" || !ok || u != "fixture-user" || p != token {
				t.Fatal("invalid Jenkins check")
			}
			body = `{"name":"fixture-user","authenticated":true,"anonymous":false}`
		case "https://www.jenkins.io/doc/book/using/remote-access-api/":
			if r.Header.Get("Authorization") != "" {
				t.Fatal("documentation got credentials")
			}
			body = "<main>Use a username and API token for authentication.</main>"
		case "https://redirect.example/whoAmI/api/json":
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://untrusted.example/"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
		default:
			t.Fatal("unexpected network destination")
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	model := func(r *http.Request, turns []chatTurn) (string, error) {
		modelCalls++
		if _, ok := r.Context().Deadline(); !ok || len(turns) != 2 {
			t.Fatal("unbounded model call")
		}
		for _, turn := range turns {
			if strings.Contains(turn.Content, token) {
				t.Fatal("model received staged credentials")
			}
		}
		if strings.Contains(turns[1].Content, "Jenkins") {
			return "jenkins", nil
		}
		if strings.Contains(turns[1].Content, "UnsafeVendor") {
			return "https://untrusted.example", nil
		}
		return "token", nil
	}
	mux := http.NewServeMux()
	registerConnectors(mux, true, time.Minute, client, model)
	scope := strings.Repeat("c", 64)
	call := func(in connectorInput, origin string, want int) string {
		t.Helper()
		raw, _ := json.Marshal(in)
		r := httptest.NewRequest("POST", "http://127.0.0.1:8766/api/connectors", strings.NewReader(string(raw)))
		r.Header.Set("X-Drydock-Credential-Card", "1")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("request %s for %s returned %d, want %d", in.Action, in.ID, w.Code, want)
		}
		if strings.Contains(w.Body.String(), token) || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("credential leak or cacheable response")
		}
		return w.Body.String()
	}
	post := func(in connectorInput, want int) string {
		t.Helper()
		return call(in, "http://127.0.0.1:8766", want)
	}
	var list []connectorCard
	if err := json.Unmarshal([]byte(post(connectorInput{Action: "catalog"}, 200)), &list); err != nil || len(list) < len(integrations) {
		t.Fatal("missing tool catalog")
	}
	in := connectorInput{Action: "stage", ID: "github", Scope: scope, Fields: map[string]string{"token": token}}
	call(in, "https://outside.example", 403)
	post(in, 200)
	if len(calls) != 0 {
		t.Fatal("staging made a network request")
	}
	if reply := post(connectorInput{Action: "verify", ID: "github", Scope: scope}, 200); !strings.Contains(reply, `"verification":"verified"`) {
		t.Fatal("GitHub sign-in not recognized")
	}
	post(connectorInput{Action: "verify", ID: "github", Scope: strings.Repeat("d", 64)}, 400)
	in.ID = "jenkins"
	in.Fields = map[string]string{"url": "https://jenkins.example/ci", "username": "fixture-user", "token": token}
	post(in, 200)
	if reply := post(connectorInput{Action: "verify", ID: "jenkins", Scope: scope}, 200); !strings.Contains(reply, `"verification":"verified"`) {
		t.Fatal("Jenkins sign-in not recognized")
	}
	in.Fields["url"] = "https://redirect.example"
	post(in, 200)
	if reply := post(connectorInput{Action: "verify", ID: "jenkins", Scope: scope}, 200); !strings.Contains(reply, `"verification":"failed"`) {
		t.Fatal("redirect did not fail closed")
	}
	if reply := post(connectorInput{Action: "recommend", ID: "jenkins", Scope: scope}, 200); !strings.Contains(reply, `"kind":"jenkins"`) {
		t.Fatal("official documentation recommendation missing")
	}
	custom := connectorInput{Action: "suggest", ID: "custom", Scope: scope, Name: "FixtureVendor", Docs: "Use an access token to authenticate the client. Generate it in settings."}
	if reply := post(custom, 200); !strings.Contains(reply, `"kind":"token"`) {
		t.Fatal("custom card missing")
	}
	custom.Name = "UnsafeVendor"
	if reply := post(custom, 200); !strings.Contains(reply, `"kind":"unsupported"`) {
		t.Fatal("unrecognized model output accepted")
	}
	post(connectorInput{Action: "stage", ID: "custom", Scope: scope, Kind: "token", Name: "FixtureVendor", Fields: map[string]string{"token": token}}, 200)
	post(connectorInput{Action: "verify", ID: "custom", Scope: scope, Kind: "token", Name: "FixtureVendor"}, 400)
	if reply := post(connectorInput{Action: "list", Scope: scope}, 200); !strings.Contains(reply, "FixtureVendor") || !strings.Contains(reply, `"verification":"verified"`) {
		t.Fatal("missing disclosable connection status")
	}
	if reply := post(connectorInput{Action: "list", Scope: strings.Repeat("d", 64)}, 200); strings.TrimSpace(reply) != "[]" {
		t.Fatal("another workspace leaked")
	}
	post(connectorInput{Action: "clear", ID: "github", Scope: scope}, 200)
	post(connectorInput{Action: "verify", ID: "github", Scope: scope}, 400)
	if len(calls) != 4 || modelCalls != 3 {
		t.Fatalf("unexpected work: %d network calls, %d model calls", len(calls), modelCalls)
	}
}

func TestConnectorInputTypes(t *testing.T) {
	for _, url := range []string{"http://jenkins.example", "https://user:pass@jenkins.example", "https://jenkins.example/?token=1", "https://jenkins.example/a/../b", "https://jenkins.example/a%2fb", "https://jenkins.example/#fragment"} {
		if _, ok := jenkinsController(url); ok {
			t.Fatal("unsafe controller form accepted")
		}
	}
	fixture := "-----BEGIN OPENSSH PRIVATE KEY-----\nZml4dHVyZQ==\n-----END OPENSSH PRIVATE KEY-----"
	if !connectorFields("pem", map[string]string{"key": fixture}) || connectorFields("pem", map[string]string{"key": fixture + "\n" + fixture}) ||
		connectorFields("pem", map[string]string{"key": "not a key"}) {
		t.Fatal("incorrect key format handling")
	}
}

func TestLiveConnectorDocumentation(t *testing.T) {
	if os.Getenv("DRYDOCK_CONNECTOR_LIVE") != "1" {
		t.Skip("opt-in public docs and configured Muse")
	}
	const url = "https://www.jenkins.io/doc/book/using/remote-access-api/"
	r := httptest.NewRequest("POST", "http://127.0.0.1:8766/api/connectors", nil)
	started := time.Now()
	docs := connectorDocExcerpt(r, fixedClient(4*time.Second), url)
	if docs == "" {
		t.Fatal("official Jenkins guide unavailable")
	}
	got, err := connectorModelChoice(r, museCompletion(fixedClient(13*time.Second)), "Jenkins", docs, "jenkins, unsupported")
	if err != nil {
		t.Fatalf("Muse request failed (%T) after %s", err, time.Since(started).Round(time.Millisecond))
	}
	if strings.TrimSpace(got) != "jenkins" {
		t.Fatalf("Muse did not select the Jenkins card (empty=%v, auth evidence=%v) after %s", got == "", strings.Contains(strings.ToLower(docs), "api token"), time.Since(started).Round(time.Millisecond))
	}
	t.Logf("read the official guide and selected the Jenkins card in %s", time.Since(started).Round(time.Millisecond))
}

func TestConnectorReferenceAvailableBeforeDocsScan(t *testing.T) {
	known := connectorGuidance("How do I sign in to Jenkins?", "")
	for _, match := range []string{"Jenkins username, API token", "named IAM Identity Center profile", "EC2 PEM is an SSH private key", "Check official docs with LLM"} {
		if !strings.Contains(known, match) {
			t.Fatalf("starter reference missing %q", match)
		}
	}
	if connectorGuidance("Build and test this jar", "") != "" {
		t.Fatal("reference added to an unrelated build turn")
	}
}
