package main

import (
	"bytes"
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestConnectionIsLiveEvidenceOnly(t *testing.T) {
	_, p := workflowFixture(t, nil)
	p.Target = &targetCheck{Target: "server", Reachable: true, SSHScope: strings.Repeat("a", 64), SSHAuth: "key"}
	in := flowInput{Target: "server", Profile: p.Target.SSHScope, Auth: "key"}
	before := prettyFlow(p.flowData)
	if p.connectionStatus() != "unverified" {
		t.Fatal("a saved target is not live evidence")
	}
	check := func(detail, want string) {
		t.Helper()
		result, err := p.checkConnection(t.Context(), in, func(_ context.Context, target *targetCheck) string {
			if target != p.Target {
				t.Fatal("wrong target")
			}
			return detail
		})
		if err != nil || result.Reachable != (detail == "") || result.Detail != detail || p.connectionStatus() != want {
			t.Fatalf("%+v %v", result, err)
		}
		messages, _, err := p.contextFor("status", &flowTurn{})
		if err != nil || !strings.Contains(messages[1].Content, `"connection":"`+want+`"`) || strings.Contains(messages[1].Content, p.Target.SSHScope) {
			t.Fatal("missing or unsafe model connection evidence", err)
		}
		if !bytes.Equal(before, prettyFlow(p.flowData)) {
			t.Fatal("health polling changed a workflow or its approval")
		}
	}
	check("", "connected")
	p.live.CheckedAt = time.Now().Add(-time.Minute)
	if p.connectionStatus() != "unverified" {
		t.Fatal("success did not expire")
	}
	check("The saved SSH port refused the connection.", "disconnected")
	if err := p.dispatch(flowInput{Version: p.Version, Action: "review"}); !errors.Is(err, errOffline) {
		t.Fatalf("offline dispatch: %v", err)
	}
	check("", "connected")
}
func TestConnectionRejectsReplacedOrUnboundTargets(t *testing.T) {
	s, p := workflowFixture(t, nil)
	p.Target = &targetCheck{Target: "aws", SSHScope: strings.Repeat("b", 64), SSHAuth: "agent", Reachable: true}
	in := flowInput{Action: "connection", ID: p.ID, Target: "aws", Profile: p.Target.SSHScope, Auth: "agent"}
	for _, field := range []string{"target", "profile", "auth"} {
		other := in
		switch field {
		case "target":
			other.Target = "server"
		case "profile":
			other.Profile = strings.Repeat("c", 64)
		case "auth":
			other.Auth = "key"
		}
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, flowRequest(prettyFlow(other)))
		if w.Code != 409 || p.live != nil {
			t.Fatalf("accepted different %s", field)
		}
	}
	_, err := p.checkConnection(t.Context(), in, func(context.Context, *targetCheck) string {
		p.Lock()
		p.Target = &targetCheck{Target: "local", Reachable: true}
		p.Unlock()
		return "late failure"
	})
	if !errors.Is(err, errChanged) || p.live != nil {
		t.Fatal("applied result for a previous target")
	}
}
func TestConnectionPrefersNewerObservation(t *testing.T) {
	_, p := workflowFixture(t, nil)
	p.Target = &targetCheck{Target: "azure", SSHScope: strings.Repeat("e", 64), SSHAuth: "key"}
	in := flowInput{Target: "azure", Profile: p.Target.SSHScope, Auth: "key"}
	_, err := p.checkConnection(t.Context(), in, func(context.Context, *targetCheck) string {
		if _, err := p.checkConnection(t.Context(), in, func(context.Context, *targetCheck) string { return "disconnected" }); err != nil {
			t.Fatal(err)
		}
		return ""
	})
	if !errors.Is(err, errChanged) || p.connectionStatus() != "disconnected" {
		t.Fatal("older success hid a newer failure")
	}
}

func TestTargetSelectionGivesFirstChatFreshSSHWithoutSharingApproval(t *testing.T) {
	_, p := workflowFixture(t, nil)
	target := &targetCheck{Target: "server", Reachable: true, SSHScope: strings.Repeat("a", 64), SSHAuth: "key", CheckedAt: time.Now().UTC()}
	if err := p.selectCheckedTarget(target, p.Version); err != nil {
		t.Fatal(err)
	}
	p.Review = &flowReview{ID: "sensitive-id", Kind: "rehearsal", Detail: "private-meter-host", Expires: time.Now().Add(time.Minute)}
	messages, _, err := p.contextFor("what is next?", &flowTurn{})
	if err != nil {
		t.Fatal(err)
	}
	data := messages[1].Content
	for _, expected := range []string{`"connection":"connected"`, `"pendingReview":`, `"kind":"rehearsal"`, `"expired":false`} {
		if !strings.Contains(data, expected) {
			t.Errorf("model was missing %s", expected)
		}
	}
	for _, item := range []string{target.SSHScope, p.Review.ID, p.Review.Detail} {
		if strings.Contains(data, item) {
			t.Errorf("unexpected private approval field")
		}
	}
	if _, err := p.checkConnection(t.Context(), flowInput{Target: "server", Profile: target.SSHScope, Auth: "key"}, func(context.Context, *targetCheck) string { return "unreachable" }); err != nil {
		t.Fatal(err)
	}
	refreshed := *target
	if err := p.selectCheckedTarget(&refreshed, p.Version+1); !errors.Is(err, errChanged) || p.connectionStatus() != "disconnected" {
		t.Fatal("stale target selection overwrote offline state")
	}
	if err := p.selectCheckedTarget(&refreshed, p.Version); err != nil || p.connectionStatus() != "connected" {
		t.Fatal("successful recheck did not reach chat", err)
	}
}
