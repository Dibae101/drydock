package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func validStageFixture() deploymentStageRequest {
	return deploymentStageRequest{Target: "server", Profile: strings.Repeat("a", 64), Auth: "agent", Repo: "owner/web",
		Revision: strings.Repeat("b", 40), Files: []deploymentStageFile{{"deploy/Dockerfile", "FROM fixture AS app\nRUN printf 'hello'\n"}, {"deploy/infra/Pulumi.yaml", "name: sample\nruntime: python\n"}}}
}
func TestDeploymentStageUsesExactCommitAndDoesNotExecuteDrafts(t *testing.T) {
	in := validStageFixture()
	script, err := deploymentStageScript(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{in.Revision, "https://github.com/owner/web.git", "--no-recurse-submodules", "--detach", "set -C", digestString(in.Files[0].Content), digestString(in.Files[1].Content)} {
		if !strings.Contains(script, text) {
			t.Fatalf("staging script omitted %q", text)
		}
	}
	for _, text := range []string{in.Files[0].Content, "docker build", "compose up", "sudo ", "eval ", "git pull"} {
		if strings.Contains(script, text) {
			t.Fatalf("unexpected script text %q", text)
		}
	}
	if runtime.GOOS != "windows" {
		cmd := exec.Command("/bin/sh", "-n")
		cmd.Stdin = strings.NewReader(script)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("shell syntax: %s %v", b, err)
		}
	}
}
func TestDeploymentStageRejectsPlaceholdersWrongRevisionAndUnboundTarget(t *testing.T) {
	for _, change := range []func(*deploymentStageRequest){
		func(in *deploymentStageRequest) { in.Files[0].Content = "FROM TODO_NODE_IMAGE" },
		func(in *deploymentStageRequest) { in.Revision = "main" },
		func(in *deploymentStageRequest) { in.Target = "local" },
		func(in *deploymentStageRequest) { in.Repo = "owner/repo; id" },
		func(in *deploymentStageRequest) { in.Files[0].Path = "deploy/../outside" },
	} {
		in := validStageFixture()
		change(&in)
		if _, err := deploymentStageScript(in); err == nil {
			t.Fatal("expected to reject unsafe staging input")
		}
	}
}
func TestDeploymentStageCannotRunWithoutReviewTicket(t *testing.T) {
	mux := http.NewServeMux()
	ran := false
	registerDeploymentStage(mux, &agentEvidenceStore{}, nil, func(context.Context, string, string, string, string) (commandOutput, error) {
		ran = true
		return commandOutput{}, nil
	})
	r := localConversationRequest("/api/deployment-stage/run", `{"Ticket":"not-issued"}`)
	r.Header.Set("Origin", "http://127.0.0.1:8765")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 409 || ran {
		t.Fatalf("unexpected execution or status %d", w.Code)
	}
}

func TestStagingCopiesExactBytesWithoutRunningBuildOrTouchingExistingFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell fixture")
	}
	for _, scenario := range []string{"empty destination", "source already contains deployment file"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			bin := filepath.Join(root, "bin")
			if err := os.Mkdir(bin, 0700); err != nil {
				t.Fatal(err)
			}
			in := validStageFixture()
			t.Setenv("DRYDOCK_STAGE_FIXTURE_REVISION", in.Revision)
			if scenario != "empty destination" {
				t.Setenv("DRYDOCK_STAGE_FIXTURE_CONFLICT", "1")
			}
			git := `#!/bin/sh
set -eu
test "$1" = -C
root="$2"; shift 2
while [ "$1" = -c ]; do shift 2; done
case "$1" in
 init|fetch) : ;;
 rev-parse) printf '%s\n' "$DRYDOCK_STAGE_FIXTURE_REVISION" ;;
 checkout) if [ "${DRYDOCK_STAGE_FIXTURE_CONFLICT:-}" = 1 ]; then mkdir "$root/deploy"; printf original >"$root/deploy/Dockerfile"; fi ;;
 *) exit 97 ;;
esac
`
			for name, body := range map[string]string{"git": git, "docker": "#!/bin/sh\ntest \"$*\" = 'compose version'\n"} {
				if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0700); err != nil {
					t.Fatal(err)
				}
			}
			if runtime.GOOS == "darwin" {
				// BSD base64 uses -D; the recipe runs only on remote Linux.
				if err := os.WriteFile(filepath.Join(bin, "base64"), []byte("#!/bin/sh\ntest \"$*\" = '-d' && exec /usr/bin/base64 -D\n"), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(bin, "sha256sum"), []byte("#!/bin/sh\nexec /usr/bin/shasum -a 256 \"$@\"\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			script, err := deploymentStageScript(in)
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("/bin/sh", "-s")
			cmd.Env = append(os.Environ(), "HOME="+root, "PATH="+bin+":/usr/bin:/bin")
			cmd.Stdin = strings.NewReader(script)
			logs, err := cmd.CombinedOutput()
			matches, _ := filepath.Glob(filepath.Join(root, ".drydock-stage.*"))
			if len(matches) != 1 {
				t.Fatalf("missing isolated checkout: %s %v", logs, err)
			}
			dockerfile, readErr := os.ReadFile(filepath.Join(matches[0], "deploy", "Dockerfile"))
			if readErr != nil {
				t.Fatal(readErr)
			}
			if scenario == "empty destination" {
				compose, readErr := os.ReadFile(filepath.Join(matches[0], "deploy", "infra", "Pulumi.yaml"))
				if err != nil || readErr != nil || string(dockerfile) != in.Files[0].Content || string(compose) != in.Files[1].Content || !strings.Contains(string(logs), "Nothing was installed, built, or deployed.") {
					t.Fatalf("bad staging result %s %v", logs, err)
				}
			} else if err == nil || string(dockerfile) != "original" {
				t.Fatalf("existing file not protected: %s %v", logs, err)
			}
		})
	}
}

func TestSourceOnlyStageNeedsNoDraftsAndCannotWriteThem(t *testing.T) {
	in := validStageFixture()
	in.SourceOnly = true
	if _, err := deploymentStageScript(in); err == nil {
		t.Fatal("source-only review accepted deployment files")
	}
	in.Files = nil
	script, err := deploymentStageScript(in)
	if err != nil || !strings.Contains(script, "Verified source checkout:") || !strings.Contains(script, in.Revision) || strings.Contains(script, "Writing and verifying") {
		t.Fatalf("invalid source-only script: %v", err)
	}
	in.SourceOnly = false
	if _, err := deploymentStageScript(in); err == nil {
		t.Fatal("empty drafts silently became a source-only checkout")
	}
}
