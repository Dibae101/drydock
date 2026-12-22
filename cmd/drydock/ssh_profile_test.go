package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSSHProfileKeepsFixedTrustAndLocalAuth(t *testing.T) {
	agent := sshProfile{Host: "2001:db8::7", User: "deploy", Port: 2222, Agent: true, Trust: "/home/test/.ssh/local trusted hosts"}
	if err := agent.validate(); err != nil {
		t.Fatal(err)
	}
	args := strings.Join(agent.args(), " ")
	for _, value := range []string{"-F /dev/null", "BatchMode=yes", "StrictHostKeyChecking=yes", "ForwardAgent=no", "PasswordAuthentication=no", "IdentityFile=none", "-p 2222 -l deploy -- 2001:db8::7"} {
		if !strings.Contains(args, value) {
			t.Fatalf("missing %q", value)
		}
	}
	key := agent
	key.Agent = false
	key.Key = "/home/test/key"
	args = strings.Join(key.args(), " ")
	if !strings.Contains(args, "IdentityAgent=none") || !strings.Contains(args, "-i /home/test/key") {
		t.Fatal(args)
	}
	if agent.scope("azure") == sshProfileAtDefaultPort(agent).scope("azure") {
		t.Fatal("port changes must change scope")
	}
	for _, host := range []string{"-oBad", "host; echo bad", "other/user", "host%en0", "host\nfoo", "bad..host"} {
		agent.Host = host
		if agent.validate() == nil {
			t.Fatalf("accepted %q", host)
		}
	}
}
func sshProfileAtDefaultPort(p sshProfile) sshProfile { p.Port = 22; return p }
func TestSSHProfileSavesOnlyAfterVerification(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "ssh-profile.json")
	p := sshProfile{Host: "host.example", User: "deploy", Port: 22, Agent: true, Trust: "/home/test/trust"}
	if err := persistSSHProfile(file, p, false, func(sshProfile) error { return errors.New("failed verification") }); err == nil {
		t.Fatal("saved despite failed probe")
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("profile exists after failed probe")
	}
	checked := false
	check := func(got sshProfile) error {
		checked = true
		if got != p {
			t.Fatal(got)
		}
		return nil
	}
	if err := persistSSHProfile(file, p, false, check); err != nil || !checked {
		t.Fatal(err)
	}
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(err)
	}
	checked = false
	if err := persistSSHProfile(file, p, false, check); err == nil || checked {
		t.Fatal("replaced without consent")
	}
}
func TestReadinessRejectsMismatchedProfileWithoutContactingAnotherHost(t *testing.T) {
	t.Setenv("DRYDOCK_AWS_SSH_HOST", "different.example")
	t.Setenv("DRYDOCK_AWS_SSH_USER", "deploy")
	t.Setenv("DRYDOCK_AWS_SSH_KEY", "/local/key")
	t.Setenv("DRYDOCK_AWS_KNOWN_HOSTS", "/local/trust")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/readiness?target=aws&auth=key&profile="+strings.Repeat("a", 64), nil)
	req.Header.Set("X-Drydock-Check", "readiness")
	webHandler(t.TempDir()).ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "does not match the saved profile") {
		t.Fatal(rec.Code, rec.Body.String())
	}
	if _, err := sshCheck(context.Background(), &targetCheck{Target: "aws"}, strings.Repeat("b", 64), "agent"); err != errDifferentSSHProfile {
		t.Fatal(err)
	}
}

func TestWorkspaceSSHProfileSaveRequiresLocalOriginAndTrustedProbe(t *testing.T) {
	root := t.TempDir()
	oldDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(oldDir); err != nil {
			t.Error(err)
		}
	})
	t.Setenv("HOME", root)
	t.Setenv("SSH_AUTH_SOCK", "test-agent")
	trust := filepath.Join(root, ".ssh", "drydock_known_hosts")
	if err := os.MkdirAll(filepath.Dir(trust), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(trust, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"DRYDOCK_AWS_SSH_HOST", "DRYDOCK_AWS_SSH_USER", "DRYDOCK_AWS_SSH_KEY", "DRYDOCK_AWS_KNOWN_HOSTS"} {
		t.Setenv(name, "")
	}
	mux := http.NewServeMux()
	calls := 0
	registerSSHProfileSave(mux, func(ctx context.Context, in sshSaveRequest) (string, error) {
		return saveWorkspaceSSHProfile(ctx, in, func(_ context.Context, p sshProfile) error {
			calls++
			if p.Trust != trust || !p.Agent || !strings.Contains(strings.Join(p.args(), " "), "StrictHostKeyChecking=yes") {
				t.Fatal("untrusted probe configuration")
			}
			if p.Host == "unverified.example" {
				return errors.New("fixture host key mismatch")
			}
			return nil
		})
	})
	for _, tt := range []struct {
		origin, host  string
		replace       bool
		status, calls int
	}{
		{"https://other.example", "test.example", false, 403, 0},
		{"http://127.0.0.1:8765", "unverified.example", false, 400, 1},
		{"http://127.0.0.1:8765", "test.example", false, 200, 2},
		{"http://127.0.0.1:8765", "other.example", false, 400, 2},
		{"http://127.0.0.1:8765", "unverified.example", true, 400, 3},
	} {
		req := localConversationRequest("/api/ssh/profile", fmt.Sprintf(`{"target":"aws","host":%q,"user":"deploy","port":2222,"agent":true,"replace":%t}`, tt.host, tt.replace))
		req.Header.Set("Origin", tt.origin)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != tt.status || calls != tt.calls {
			t.Fatalf("status %d calls %d: %s", rec.Code, calls, rec.Body.String())
		}
		if tt.calls < 2 {
			if _, present, _ := loadSSHProfile("aws"); present {
				t.Fatal("unverified profile saved")
			}
		} else {
			if p, present, err := loadSSHProfile("aws"); err != nil || !present || p.Host != "test.example" {
				t.Fatal("verified profile lost after a rejected replacement")
			}
		}
	}
}

func TestSavedSSHProfileSummaryIsLocalAndNeverIncludesPaths(t *testing.T) {
	t.Setenv("DRYDOCK_AWS_SSH_HOST", "saved-server.example")
	t.Setenv("DRYDOCK_AWS_SSH_USER", "deploy")
	t.Setenv("DRYDOCK_AWS_SSH_KEY", "/private/test-key")
	t.Setenv("DRYDOCK_AWS_KNOWN_HOSTS", "/private/test-trust")
	mux := http.NewServeMux()
	registerSSHProfileSave(mux, func(context.Context, sshSaveRequest) (string, error) {
		t.Fatal("GET should not save or contact a server")
		return "", nil
	})
	for _, tt := range []struct {
		host, origin, header string
		code                 int
	}{
		{"localhost:8765", "", "ssh-profile", 200},
		{"localhost:8765", "https://foreign.example", "ssh-profile", 403},
		{"localhost:8765", "", "", 403},
		{"other.example:8765", "", "ssh-profile", 403},
	} {
		req := httptest.NewRequest("GET", "http://"+tt.host+"/api/ssh/profile?target=aws", nil)
		req.Header.Set("Origin", tt.origin)
		req.Header.Set("X-Drydock-Workspace", tt.header)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != tt.code {
			t.Fatalf("status %d, want %d", w.Code, tt.code)
		}
		if w.Code == 200 && (!strings.Contains(w.Body.String(), "saved-server.example") || strings.Contains(w.Body.String(), "/private/")) {
			t.Fatal("unexpected saved-profile summary")
		}
	}
}

func TestGenericLinuxServerKeepsProfilesAndTrustSeparate(t *testing.T) {
	for target, want := range map[string]string{
		"server": "ssh-server.json", "aws": "ssh-aws.json", "azure": "ssh-azure.json",
	} {
		path, err := profilePath(target)
		if err != nil || path != filepath.Join(".drydock", want) {
			t.Fatalf("%s: %q %v", target, path, err)
		}
	}
	if _, err := profilePath("../server"); err == nil {
		t.Fatal("unexpected provider accepted")
	}

	t.Setenv("DRYDOCK_SERVER_SSH_HOST", "fixture-server.example")
	t.Setenv("DRYDOCK_SERVER_SSH_USER", "deploy")
	t.Setenv("DRYDOCK_SERVER_SSH_KEY", "/tests/private/key")
	t.Setenv("DRYDOCK_SERVER_KNOWN_HOSTS", "/tests/private/trusted-hosts")
	p, configured, err := loadSSHProfile("server")
	if err != nil || !configured || p.Host != "fixture-server.example" {
		t.Fatalf("generic profile not loaded: %v %v", configured, err)
	}
	if p.scope("server") == p.scope("aws") || !strings.Contains(strings.Join(p.args(), " "), "StrictHostKeyChecking=yes") {
		t.Fatal("generic target lost scope isolation or trusted host check")
	}

	request := httptest.NewRequest("GET", "/api/readiness?target=server&auth=key&profile="+p.scope("aws"), nil)
	request.Header.Set("X-Drydock-Check", "readiness")
	result := httptest.NewRecorder()
	mux := http.NewServeMux()
	registerTargets(mux)
	mux.ServeHTTP(result, request)
	if result.Code != 200 || !strings.Contains(result.Body.String(), "does not match the saved profile") {
		t.Fatalf("mismatched scope not rejected: %d %s", result.Code, result.Body.String())
	}

	request = httptest.NewRequest("GET", "http://localhost:8765/api/workspace/profiles", nil)
	request.Header.Set("X-Drydock-Workspace", "profiles")
	result = httptest.NewRecorder()
	workspaceProfiles(result, request)
	if result.Code != 200 || !strings.Contains(result.Body.String(), p.scope("server")) || strings.Contains(result.Body.String(), "/tests/private/") {
		t.Fatalf("generic profile scope unavailable: %d %s", result.Code, result.Body.String())
	}
}

func TestForgetOnlyTheReviewedLocalSSHProfile(t *testing.T) {
	root := t.TempDir()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(cwd); err != nil {
			t.Error(err)
		}
	})
	trust := filepath.Join(root, "known_hosts")
	key := filepath.Join(root, "key")
	for _, p := range []string{trust, key} {
		if err := os.WriteFile(p, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	profile := sshProfile{Host: "fixture.example", User: "deploy", Port: 22, Trust: trust, Key: key}
	path, _ := profilePath("server")
	if err := persistSSHProfile(path, profile, false, func(sshProfile) error { return nil }); err != nil {
		t.Fatal(err)
	}
	revision := sshProfileRevision(profile)
	replaced := profile
	replaced.Port = 2200
	if err := persistSSHProfile(path, replaced, true, func(sshProfile) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := forgetSSHProfile("server", revision); err == nil {
		t.Fatal("stale approval removed the replacement")
	}
	if err := forgetSSHProfile("server", sshProfileRevision(replaced)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("profile still exists")
	}
	for _, p := range []string{trust, key} {
		if data, err := os.ReadFile(p); err != nil || string(data) != "fixture" {
			t.Fatal("trust or key changed")
		}
	}
}
