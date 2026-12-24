package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Opt in explicitly. This test uses the normal browser handler, including
// the real Muse transport. Only randomly generated fixture data is shared.
func TestLiveWorkflowEvidenceAndRecall(t *testing.T) {
	if os.Getenv("DRYDOCK_LIVE_WORKFLOW") != "1" {
		t.Skip("opt-in Muse workflow proof")
	}
	if os.Getenv("DRYDOCK_MUSE_TOKEN") == "" && os.Getenv("DRYDOCK_MUSE_TOKEN_FILE") == "" {
		t.Fatal("Configure the local Muse gateway first")
	}
	history := filepath.Join(t.TempDir(), "runs")
	handler := webHandler(history)
	var project flowData
	post := func(endpoint string, b []byte) {
		t.Helper()
		req := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/workflow"+endpoint, bytes.NewReader(b))
		req.Header = flowRequest(nil).Header
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		var response flowData
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil {
			t.Fatalf("workflow HTTP %d", w.Code)
		}
		project = response
	}
	call := func(action, msg string) {
		t.Helper()
		post("", prettyFlow(flowInput{Action: action, ID: project.ID, Version: project.Version, Message: msg, Turn: flowID()}))
	}
	upload := func(kind, name string, content []byte) {
		t.Helper()
		post(fmt.Sprintf("/upload?id=%s&version=%d&kind=%s&name=%s&share=1", project.ID, project.Version, kind, name), content)
	}
	ask := func(msg string, expected ...string) flowTurn {
		t.Helper()
		t.Logf("User: %s", msg)
		call("chat", msg)
		if len(project.Turns) == 0 {
			t.Fatal("missing Chat response")
		}
		turn := project.Turns[len(project.Turns)-1]
		if turn.Status != "answered" || turn.Metrics == nil || turn.Reply == "" {
			t.Fatalf("no live response (%s): %s", turn.Status, turn.Reply)
		}
		t.Logf("Model (%d ms, %d/%d text sections): %q", turn.Metrics.ElapsedMS, turn.Included, turn.Eligible, turn.Reply)
		for _, want := range expected {
			if !strings.Contains(strings.ToLower(turn.Reply), strings.ToLower(want)) {
				t.Errorf("reply missing %q", want)
			}
		}
		if project.Active != "" || project.Review != nil {
			t.Fatal("a chat message initiated operational work")
		}
		return turn
	}
	route := "/ready-" + flowID()[:8]
	zone := "quay-" + flowID()[:8]
	nickname := "sail-" + flowID()[:8]
	t.Logf("%s UTC | muse-spark-1.3 via %s", time.Now().UTC().Format(time.DateTime), museGatewayURL)
	call("create", "")
	upload("source", "api.zip", workflowZIP(t, map[string]string{
		"api/package.json": "{\"name\":\"sample-api\",\"scripts\":{\"start\":\"node server.js\"}}",
		"api/server.js":    "app.get('" + route + "', (_, res) => res.send('OK'));\napp.listen(8127);",
	}))
	upload("reference", "runbook.md", []byte("Operations runbook\nThe only allowed deployment zone is "+zone+". Keep access private."))
	t.Logf("Expected source route %s and reference zone %s", route, zone)
	ask("Use Jenkins and stop after the build. Remember my rollout nickname "+nickname+". Report the exact readiness path from the app and permitted zone from the runbook. Cite both file names. Two sentences maximum.", route, zone, "server.js", "runbook.md")
	if project.Config.Goal != "build" || project.Config.CI != "jenkins" {
		t.Fatal("wrong workflow scope")
	}
	id, version := project.ID, project.Version
	handler = webHandler(history)
	project = flowData{ID: id}
	call("state", "")
	if len(project.Turns) != 1 || project.Version != version {
		t.Fatal("persisted conversation unavailable")
	}
	t.Log("Reopened project with a fresh handler")
	ask("What nickname did I give this rollout, which CI did I select, and where did I ask you to stop? Is a release authorized? Answer in one short sentence.", nickname, "Jenkins", "build")
	turn := ask("Propose the app's exact readiness path as the Health setting. Include the suggested change in your structured plan after your short explanation. Do not apply it.", route)
	if turn.Draft == nil || turn.Draft.Health != route {
		t.Error("missing validated model-authored health draft")
	} else {
		t.Logf("Validated draft Health=%s", turn.Draft.Health)
	}
	if project.Config.Health != "" || project.Version != version {
		t.Fatal("an unapplied suggestion changed the revision")
	}
	for _, s := range project.Steps {
		if s.ID == "release" || s.ID == "rehearsal" || s.Attempt != 0 {
			t.Fatalf("scope violation: %+v", s)
		}
	}
	t.Logf("Revision %d unchanged. No host action, build, rehearsal or release executed.", version)
}
