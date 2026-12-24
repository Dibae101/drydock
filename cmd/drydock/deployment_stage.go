package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type deploymentStageFile struct{ Path, Content string }
type deploymentStageRequest struct {
	Target, Profile, Auth, Repo, Revision string
	Files                                 []deploymentStageFile
	SourceOnly                            bool
}
type deploymentStagePlan struct {
	request       deploymentStageRequest
	host, binding string
	expires       time.Time
}

var draftPlaceholder = regexp.MustCompile(`(?i)\b(?:TODO(?:_[a-z0-9_]+)?|FIXME|CHANGEME|REPLACE_ME)\b`)

func deploymentStageScript(in deploymentStageRequest) (string, error) {
	if !isSSHTarget(in.Target) || !profileScopePattern.MatchString(in.Profile) || (in.Auth != "agent" && in.Auth != "key") ||
		!chatProjectSlug.MatchString(in.Repo) || !reviewRevision.MatchString(in.Revision) {
		return "", fmt.Errorf("verify a public GitHub revision and the intended SSH target before staging")
	}
	if in.SourceOnly && len(in.Files) != 0 {
		return "", fmt.Errorf("source-only staging cannot include deployment files")
	}
	if !in.SourceOnly && (len(in.Files) < 1 || len(in.Files) > 8) {
		return "", fmt.Errorf("review one to eight deployment files before staging")
	}
	files := append([]deploymentStageFile(nil), in.Files...)
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	seen, dirs := map[string]bool{}, map[string]bool{}
	total := 0
	for _, file := range files {
		lower := strings.ToLower(file.Path)
		if !agentDraftPath.MatchString(file.Path) || path.Clean(file.Path) != file.Path || seen[lower] ||
			strings.Contains(lower, "credential") || strings.Contains(lower, "secret") || strings.Contains(lower, "token") ||
			strings.HasSuffix(lower, ".pem") || strings.HasSuffix(lower, ".key") || strings.HasSuffix(lower, ".env") ||
			strings.HasSuffix(lower, ".exe") || strings.HasSuffix(lower, ".bin") {
			return "", fmt.Errorf("only reviewed, unique text artifacts under deploy/ can be staged")
		}
		if _, reason := validateDeploymentDraft(file.Content); reason != "" {
			return "", fmt.Errorf("incomplete or unsafe deployment draft: %s", reason)
		}
		if draftPlaceholder.MatchString(file.Content) {
			return "", fmt.Errorf("resolve deployment draft placeholders before staging")
		}
		total += len(file.Content)
		seen[lower] = true
		for dir := path.Dir(file.Path); dir != "."; dir = path.Dir(dir) {
			dirs[dir] = true
		}
	}
	for dir := range dirs {
		if seen[strings.ToLower(dir)] {
			return "", fmt.Errorf("a deployment path is both a file and a folder")
		}
	}
	if total > 20000 {
		return "", fmt.Errorf("the combined deployment files exceed the staging limit")
	}
	script := fmt.Sprintf(`set -eu
umask 077
command -v git >/dev/null
printf 'Git is available. Staging only; no tool, build or deployment is started.\n'
root="$(mktemp -d "$HOME/.drydock-stage.XXXXXXXX")"
export GIT_TERMINAL_PROMPT=0 GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null GIT_ALLOW_PROTOCOL=https
unset GIT_CONFIG GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_CONFIG_COUNT GIT_CONFIG_PARAMETERS GIT_TEMPLATE_DIR GIT_ASKPASS
git -C "$root" -c core.hooksPath=/dev/null init --quiet --template=''
printf 'Fetching the reviewed public GitHub commit.\n'
git -C "$root" -c core.hooksPath=/dev/null -c credential.helper= fetch --quiet --depth=1 --no-tags --no-recurse-submodules 'https://github.com/%s.git' '%s'
test "$(git -C "$root" rev-parse FETCH_HEAD)" = '%s'
git -C "$root" -c core.hooksPath=/dev/null checkout --quiet --detach FETCH_HEAD
test "$(git -C "$root" rev-parse HEAD)" = '%s'
cd "$root"
inspect_dir(){
 if [ -L "$1" ] || { [ -e "$1" ] && [ ! -d "$1" ]; }; then
  printf 'A deployment folder conflicts with a source path. No reviewed files were written.\n'
  exit 1
 fi
}
inspect_file(){
 if [ -e "$1" ] || [ -L "$1" ]; then
  printf 'A destination file already exists. No deployment files were overwritten.\n'
  exit 1
 fi
}
`, in.Repo, in.Revision, in.Revision, in.Revision)
	if in.SourceOnly {
		return script + "printf 'Verified source checkout: %s\\n' \"$root\"\n", nil
	}
	var directoryOrder []string
	for dir := range dirs {
		directoryOrder = append(directoryOrder, dir)
	}
	sort.Strings(directoryOrder)
	for _, dir := range directoryOrder {
		script += fmt.Sprintf("inspect_dir '%s'\n", dir)
	}
	for _, file := range files {
		script += fmt.Sprintf("inspect_file '%s'\n", file.Path)
	}
	for _, dir := range directoryOrder {
		script += fmt.Sprintf("mkdir -p '%s'\n", dir)
	}
	script += "printf 'Writing and verifying the approved artifacts.\\n'\n"
	for _, file := range files {
		script += fmt.Sprintf("(set -C; printf '%%s' '%s' | base64 -d > '%s')\n", base64.StdEncoding.EncodeToString([]byte(file.Content)), file.Path)
		script += fmt.Sprintf("test \"$(sha256sum '%s' | cut -d ' ' -f 1)\" = '%s'\n", file.Path, digestString(file.Content))
	}
	script += "printf 'Verified staged revision and file checksums. Workspace: %s\\n' \"$root\"\nprintf 'Nothing was installed, built, or deployed.\\n'\n"
	return script, nil
}

func registerDeploymentStage(mux *http.ServeMux, evidence *agentEvidenceStore, resolve func(string) ([]string, string, string, error),
	execute func(context.Context, string, string, string, string) (commandOutput, error)) {
	var mu sync.Mutex
	var pending deploymentStagePlan
	var ticket string
	running := make(chan struct{}, 1)
	mux.HandleFunc("POST /api/deployment-stage/plan", func(w http.ResponseWriter, r *http.Request) {
		var in deploymentStageRequest
		if !dockerLocalOrigin(r) {
			http.Error(w, "Open the local Drydock workspace.", 403)
			return
		}
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		if _, err := deploymentStageScript(in); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if len(evidence.get(in.Repo, in.Revision)) == 0 {
			http.Error(w, "Refresh source review for this exact public revision first.", 409)
			return
		}
		profile, ok, err := loadSSHProfile(in.Target)
		if err != nil || !ok || !terminalProfileMatches(profile, in.Target, in.Profile, in.Auth) {
			http.Error(w, "The verified SSH identity no longer matches.", 409)
			return
		}
		_, host, binding, err := resolve(in.Target)
		if err != nil {
			http.Error(w, "Could not bind the SSH destination.", 409)
			return
		}
		var nonce [24]byte
		if _, err = rand.Read(nonce[:]); err != nil {
			http.Error(w, "Could not prepare staging approval.", 500)
			return
		}
		id := hex.EncodeToString(nonce[:])
		mu.Lock()
		pending = deploymentStagePlan{in, host, binding, time.Now().Add(5 * time.Minute)}
		ticket = id
		mu.Unlock()
		conversationJSON(w, map[string]string{"Ticket": id, "Host": host, "Repo": in.Repo, "Revision": in.Revision})
	})
	mux.HandleFunc("POST /api/deployment-stage/run", func(w http.ResponseWriter, r *http.Request) {
		var request struct{ Ticket string }
		if !dockerLocalOrigin(r) {
			http.Error(w, "Open the local Drydock workspace.", 403)
			return
		}
		if !decodeLocalJSON(w, r, &request) {
			return
		}
		select {
		case running <- struct{}{}:
			defer func() { <-running }()
		default:
			http.Error(w, "Staging is already running.", 429)
			return
		}
		mu.Lock()
		plan := pending
		ok := request.Ticket != "" && request.Ticket == ticket && time.Now().Before(plan.expires)
		if ok {
			ticket = ""
			pending = deploymentStagePlan{}
		}
		mu.Unlock()
		if !ok {
			http.Error(w, "Review the current staging task before approving it.", 409)
			return
		}
		in := plan.request
		_, host, binding, err := resolve(in.Target)
		if err != nil || host != plan.host || binding != plan.binding || len(evidence.get(in.Repo, in.Revision)) == 0 {
			http.Error(w, "The destination or source review changed. Prepare a fresh approval.", 409)
			return
		}
		script, err := deploymentStageScript(in)
		if err != nil {
			http.Error(w, "The reviewed staging task is invalid.", 409)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "Live staging progress is unavailable.", 503)
			return
		}
		w.Header().Set("Content-Type", terminalStreamType)
		w.Header().Set("Cache-Control", "no-store")
		streamDeploymentStep(w, r.Context(), flusher, 120*time.Second, "Staging did not finish. The isolated checkout may exist; no build or release was requested.", func(ctx context.Context) (commandOutput, error) {
			return execute(ctx, in.Target, script, in.Profile, in.Auth)
		})
	})
}

func streamDeploymentStep(w http.ResponseWriter, parent context.Context, flusher http.Flusher, limit time.Duration, failure string, run func(context.Context) (commandOutput, error)) {
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()
	encoder := json.NewEncoder(w)
	emit := func(event terminalStreamEvent) { _ = encoder.Encode(event); flusher.Flush() }
	result, err := run(context.WithValue(ctx, terminalEmitterKey{}, func(line string) { emit(terminalStreamEvent{Line: &line}) }))
	if err != nil {
		emit(terminalStreamEvent{Error: failure})
		return
	}
	emit(terminalStreamEvent{Result: &result})
}
