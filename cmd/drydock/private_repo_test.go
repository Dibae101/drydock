package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestPreviewLocalRepoRestrictsOriginBranchAndCommittedFiles(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		if b, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("git %v: %v %s", args, e, b)
		}
	}
	write := func(p string) {
		t.Helper()
		p = filepath.Join(dir, filepath.FromSlash(p))
		if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(p, []byte("never read this"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	run("init", "-b", "test-only")
	run("remote", "add", "origin", "git@github.com:example/private.git")
	write("fixture/go.mod")
	write("fixture/Jenkinsfile")
	write("fixture/compose.yaml")
	write("package.json")
	run("add", ".")
	run("commit", "-m", "fixture")
	write("fixture/requirements.txt")
	profile := localRepoSelection{Repo: "example/private", Checkout: dir, Branch: "test-only", AppDir: "fixture"}
	report, e := previewLocalRepo(context.Background(), profile, "example/private")
	if e != nil {
		t.Fatal(e)
	}
	if !report.LocalCheckout || report.Branch != "test-only" || len(report.Revision) != 40 || !report.DockerConfig ||
		!slices.Equal(report.NativeTools, []string{"go"}) || !slices.Equal(report.IntegrationTools, []string{"jenkins"}) {
		t.Fatalf("unexpected report: %+v", report)
	}
	if _, e := previewLocalRepo(context.Background(), profile, "example/unrelated"); !errors.Is(e, errNoLocalRepo) {
		t.Fatalf("unexpected error %v", e)
	}
	profile.Branch = "main"
	if _, e := previewLocalRepo(context.Background(), profile, "example/private"); e == nil {
		t.Fatal("unexpected branch accepted")
	}
	profile.Branch = "test-only"
	run("remote", "set-url", "origin", "https://github.com/example/unrelated.git")
	if _, e := previewLocalRepo(context.Background(), profile, "example/private"); e == nil {
		t.Fatal("unexpected origin accepted")
	}
}

func TestPrivateRepoProfilePermissions(t *testing.T) {
	p := filepath.Join(t.TempDir(), "profile.json")
	if e := os.WriteFile(p, []byte(`{"Repo":"example/private","Checkout":"/tmp/test","Branch":"test"}`), 0644); e != nil {
		t.Fatal(e)
	}
	if _, e := readLocalRepoProfile(p); e == nil {
		t.Fatal("non-private profile accepted")
	}
	if e := os.Chmod(p, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := readLocalRepoProfile(p); e != nil {
		t.Fatal(e)
	}
}
