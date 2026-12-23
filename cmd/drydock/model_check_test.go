package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestModelCheckRejectsArbitraryContentAndRequiresModelReply(t *testing.T) {
	mux := http.NewServeMux()
	calls := 0
	reply := ""
	var probeErr error
	registerModelCheck(mux, func() modelCheckTarget {
		return modelCheckTarget{provider: "built-in", record: func(bool) {}, complete: func(_ *http.Request, turns []chatTurn) (string, error) {
			calls++
			if len(turns) != 2 || turns[1].Content != "Run the connection check." {
				t.Fatal("unexpected check prompt")
			}
			return reply, probeErr
		}}
	})
	call := func(origin, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/model/check", strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Drydock-Conversation", "1")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	const local = "http://127.0.0.1:8765"
	if call("https://outside.example", "{}").Code != 403 || call(local, `{"prompt":"send repository"}`).Code != 400 || calls != 0 {
		t.Fatal("unexpected input reached the test model")
	}
	probeErr = errMuseNotConfigured
	if !strings.Contains(call(local, "{}").Body.String(), "not-configured") {
		t.Fatal("missing setup not reported")
	}
	probeErr = nil
	if !strings.Contains(call(local, "{}").Body.String(), "unavailable") {
		t.Fatal("no reply treated as success")
	}
	reply = " DRYDOCK_OK\n"
	if body := call(local, "{}").Body.String(); !strings.Contains(body, `"state":"connected"`) || !strings.Contains(body, `"testedProvider":"built-in"`) {
		t.Fatal("valid reply did not pass")
	}
}

func TestDesktopCheckDoesNotProbeUnselectedOrPendingProvider(t *testing.T) {
	models := &modelConnection{pending: &modelProvider{name: "openai", model: "not-active"}}
	client := fixedClient(time.Second)
	client.Transport = connectorTransport(func(r *http.Request) (*http.Response, error) {
		t.Fatal("unselected model check made an outbound request")
		return nil, nil
	})
	mux := http.NewServeMux()
	registerModelCheck(mux, func() modelCheckTarget { return models.checkTarget(nil, client) })
	const origin = "http://127.0.0.1:8765"
	r := httptest.NewRequest("POST", origin+"/api/model/check", strings.NewReader("{}"))
	r.Header.Set("Origin", origin)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Drydock-Conversation", "1")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"state":"not-configured"`) || models.ready {
		t.Fatalf("an unselected provider passed its check: %d %s", w.Code, w.Body.String())
	}
}
