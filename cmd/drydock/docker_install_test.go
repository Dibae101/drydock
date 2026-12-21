package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDockerInstallOnlyAfterMatchingRehearsalAndSingleApproval(t *testing.T) {
	mux := http.NewServeMux()
	calls := make(chan bool, 2)
	release := make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	binding := "fixture-binding"
	ready := false
	localPass := false
	registerDockerInstall(mux, dockerInstallDeps{
		resolve: func(string) ([]string, string, string, error) {
			return []string{"fixture"}, "ubuntu.example", binding, nil
		},
		remote: func(_ context.Context, _ []string, script string, args ...string) (string, error) {
			switch script {
			case dockerPackageProbe:
				if ready {
					return "installed", nil
				}
				return "simulated\n3", nil
			case dockerVersionsScript:
				return "26.04\n29.1.3\n2.40.3", nil
			default:
				t.Error("Unknown script")
				return "", nil
			}
		},
		rehearse: func(_ context.Context, _ dockerSpec) error {
			if localPass {
				return nil
			}
			return context.DeadlineExceeded
		},
		install: func(ctx context.Context, _ []string, emit func(string), args ...string) (string, error) {
			if strings.Join(args, " ") != "26.04 29.1.3 2.40.3" {
				t.Error(args)
			}
			emit(dockerRecipeMarkers["drydock:installing"])
			calls <- true
			select {
			case <-release:
			case <-ctx.Done():
				return "", ctx.Err()
			}
			ready = true
			return "applied", nil
		},
	})
	post := func(path, origin string, v any) (int, dockerInstallation) {
		body, _ := json.Marshal(v)
		r := localConversationRequest(path, string(body))
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var p dockerInstallation
		_ = json.Unmarshal(w.Body.Bytes(), &p)
		return w.Code, p
	}
	origin := "http://127.0.0.1:8765"
	target := map[string]string{"target": "aws"}
	if code, _ := post("/api/docker/plan", "http://outside.example", target); code != 403 {
		t.Fatal(code)
	}
	if code, p := post("/api/docker/plan", origin, target); code != 200 || p.State != "blocked" || p.ID != "" {
		t.Fatal(code, p.State)
	}
	localPass = true
	_, plan := post("/api/docker/plan", origin, target)
	if plan.State != "awaiting-approval" || plan.ID == "" || len(plan.Packages) != 2 {
		t.Fatal(plan)
	}
	approve := map[string]string{"id": plan.ID, "digest": "bad", "host": plan.Host}
	if code, _ := post("/api/docker/approve", origin, approve); code != 409 {
		t.Fatal(code)
	}
	approve["digest"] = plan.Digest
	binding = "changed"
	if code, _ := post("/api/docker/approve", origin, approve); code != 409 {
		t.Fatal(code)
	}
	binding = "fixture-binding"
	if code, _ := post("/api/docker/approve", origin, approve); code != 202 {
		t.Fatal(code)
	}
	if code, _ := post("/api/docker/approve", origin, approve); code != 409 {
		t.Fatal(code)
	}
	select {
	case <-calls:
	case <-time.After(time.Second):
		t.Fatal("approved install didn't run")
	}
	status := func() dockerInstallation {
		r := httptest.NewRequest("GET", origin+"/api/docker/install-status?id="+plan.ID, nil)
		r.Header.Set("X-Drydock-Conversation", "1")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var p dockerInstallation
		_ = json.Unmarshal(w.Body.Bytes(), &p)
		return p
	}
	pending := status()
	if pending.State != "installing" || len(pending.Terminal) != 2 || pending.Terminal[1].Text != dockerRecipeMarkers["drydock:installing"] {
		t.Fatalf("missing live install progress: %+v", pending)
	}
	close(release)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		p := status()
		if p.State == "verified" {
			if len(p.Terminal) != 4 || !strings.Contains(p.Terminal[3].Text, "Independent check passed") {
				t.Fatalf("incomplete terminal: %+v", p.Terminal)
			}
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("independent verification was not recorded")
}

func TestDockerMarkerWriterOnlyReportsCompleteKnownMarkers(t *testing.T) {
	var events []string
	w := &dockerMarkerWriter{emit: func(s string) { events = append(events, s) }}
	for _, chunk := range []string{
		"untrusted output\n", "drydock:simu", "lating\r\n",
		"drydock:service with extra text\n", strings.Repeat("x", 200) + "drydock:checking\n",
		"drydock:service\n",
	} {
		if n, err := w.Write([]byte(chunk)); err != nil || n != len(chunk) {
			t.Fatalf("write %d %v", n, err)
		}
	}
	if len(events) != 2 || events[0] != dockerRecipeMarkers["drydock:simulating"] || events[1] != dockerRecipeMarkers["drydock:service"] {
		t.Fatalf("unexpected events: %q", events)
	}
}
