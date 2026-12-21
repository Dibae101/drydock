package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceSeesOnlyPlannedDeploymentArtifacts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prepared.json")
	fixture := `[{"path":"cmd/drydock/main.go","content":"application-only"},{"path":"deploy/target.example.yaml","content":"example"}]`
	if err := os.WriteFile(path, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("GET", "/api/workspace", nil)
	request.Header.Set("X-Drydock-Workspace", "tree")
	rec := httptest.NewRecorder()
	workspaceHandler(path).ServeHTTP(rec, request)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "deploy/target.example.yaml") || strings.Contains(rec.Body.String(), "application-only") {
		t.Fatal(rec.Code, rec.Body.String())
	}
}

func TestWorkspaceProfilesDoNotMixConfiguredDestinations(t *testing.T) {
	for _, target := range []string{"AWS", "AZURE"} {
		t.Setenv("DRYDOCK_"+target+"_SSH_HOST", strings.ToLower(target)+".example")
		t.Setenv("DRYDOCK_"+target+"_SSH_USER", "ubuntu")
		t.Setenv("DRYDOCK_"+target+"_SSH_KEY", "/local/private-key")
		t.Setenv("DRYDOCK_"+target+"_KNOWN_HOSTS", "/local/known-hosts")
	}
	fetch := func(host, header string) (int, string) {
		request := httptest.NewRequest("GET", "http://"+host+"/api/workspace/profiles", nil)
		request.Header.Set("X-Drydock-Workspace", header)
		rec := httptest.NewRecorder()
		workspaceProfiles(rec, request)
		return rec.Code, rec.Body.String()
	}
	if code, _ := fetch("outside.example", "profiles"); code != 403 {
		t.Fatalf("nonlocal host: %d", code)
	}
	if code, _ := fetch("127.0.0.1:8765", ""); code != 403 {
		t.Fatalf("missing header: %d", code)
	}
	aws := digestString("aws\x00aws.example\x00ubuntu")
	azure := digestString("azure\x00azure.example\x00ubuntu")
	code, body := fetch("127.0.0.1:8765", "profiles")
	if code != 200 || !strings.Contains(body, aws) || !strings.Contains(body, azure) || !strings.Contains(body, "\"local\":\"local\"") || strings.Contains(body, "private-key") || strings.Contains(body, ".example") {
		t.Fatalf("unexpected profile response: %d %s", code, body)
	}
	t.Setenv("DRYDOCK_AWS_SSH_HOST", "replacement.example")
	t.Setenv("DRYDOCK_AZURE_SSH_HOST", "")
	_, replacement := fetch("localhost:8765", "profiles")
	if strings.Contains(replacement, aws) || strings.Contains(replacement, azure) || !strings.Contains(replacement, digestString("aws\x00replacement.example\x00ubuntu")) {
		t.Fatalf("unexpected replacement response: %s", replacement)
	}
}
