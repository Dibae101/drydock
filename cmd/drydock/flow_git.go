package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// A source request names where code comes from. Credentials never travel in it.
// Private access uses a session token from the secure card or the Git sign-in
// that already exists on this computer.
type flowSourceRef struct {
	Kind   string // github, git or folder
	Repo   string // owner/name for GitHub, host/path for other Git hosts
	Remote string // clone address without credentials
	Ref    string // branch, tag or full commit
	Subdir string
	Folder string
}

var flowGitHost = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9.-]{0,251}[a-zA-Z0-9])?(:[0-9]{1,5})?$`)
var flowGitPath = regexp.MustCompile(`^[a-zA-Z0-9_~][a-zA-Z0-9_.~-]*(/[a-zA-Z0-9_~][a-zA-Z0-9_.~-]*)+$`)
var flowGitRef = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_./-]{0,199}$`)
var flowGitUser = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
var errFlowSource = errors.New("Use a Git repository link, for example https://github.com/owner/repository, or the full path of a folder on this computer.")

func validFlowRef(ref string) bool {
	return ref == "" || flowGitRef.MatchString(ref) && !strings.Contains(ref, "..") && !strings.HasSuffix(ref, ".lock") && !strings.Contains(ref, "//") && !strings.HasSuffix(ref, "/")
}

func parseFlowSource(raw string) (flowSourceRef, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) == 0 || len(raw) > 600 || strings.ContainsAny(raw, "\r\n\t\x00") {
		return flowSourceRef{}, errFlowSource
	}
	if strings.HasPrefix(raw, "~/") || raw == "~" || filepath.IsAbs(raw) {
		if strings.HasPrefix(raw, "~") {
			home, err := os.UserHomeDir()
			if err != nil {
				return flowSourceRef{}, errFlowSource
			}
			raw = filepath.Join(home, strings.TrimPrefix(raw, "~"))
		}
		return flowSourceRef{Kind: "folder", Folder: filepath.Clean(raw)}, nil
	}
	// scp form: git@host:owner/name.git
	if user, rest, ok := strings.Cut(raw, "@"); ok && !strings.Contains(raw, "://") {
		host, repo, ok := strings.Cut(rest, ":")
		root := ""
		if strings.HasPrefix(repo, "/") {
			root = "/"
		}
		repo = strings.TrimSuffix(strings.Trim(repo, "/"), ".git")
		if !ok || !flowGitUser.MatchString(user) || !flowGitHost.MatchString(host) || strings.Contains(host, ":") || !validFlowGitPath(repo) {
			return flowSourceRef{}, errFlowSource
		}
		return gitFlowRef(host, repo, user+"@"+host+":"+root+repo+".git"), nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.RawQuery != "" || u.RawPath != "" || !flowGitHost.MatchString(u.Host) {
		return flowSourceRef{}, errFlowSource
	}
	repo := strings.Trim(u.Path, "/")
	switch u.Scheme {
	case "ssh":
		user := "git"
		if u.User != nil {
			user = u.User.Username()
			if _, secret := u.User.Password(); secret || !flowGitUser.MatchString(user) {
				return flowSourceRef{}, errFlowSource
			}
		}
		repo = strings.TrimSuffix(repo, ".git")
		if !validFlowGitPath(repo) {
			return flowSourceRef{}, errFlowSource
		}
		return gitFlowRef(u.Host, repo, "ssh://"+user+"@"+u.Host+"/"+repo+".git"), nil
	case "https":
	default:
		return flowSourceRef{}, errFlowSource
	}
	if u.User != nil {
		return flowSourceRef{}, errors.New("Remove the credentials from this link. Use Private repository access to sign in instead.")
	}
	out := flowSourceRef{}
	if strings.EqualFold(u.Host, "github.com") {
		parts := strings.Split(repo, "/")
		if len(parts) < 2 {
			return flowSourceRef{}, errFlowSource
		}
		repo = parts[0] + "/" + parts[1]
		switch {
		case len(parts) == 2:
		case len(parts) == 4 && parts[2] == "commit" && reviewRevision.MatchString(parts[3]):
			out.Ref = parts[3]
		case len(parts) >= 4 && parts[2] == "tree":
			// A slash in a branch name is ambiguous here. The first segment wins
			// and a missing branch gets a clear error from the lookup.
			out.Ref, out.Subdir = parts[3], strings.Join(parts[4:], "/")
		default:
			return flowSourceRef{}, errors.New("Use the repository page, a branch page or a commit page from GitHub.")
		}
	} else if name, rest, ok := strings.Cut(repo, "/-/tree/"); ok { // GitLab
		repo = name
		out.Ref, out.Subdir, _ = strings.Cut(rest, "/")
	}
	repo = strings.TrimSuffix(repo, ".git")
	if !validFlowGitPath(repo) || !validFlowRef(out.Ref) || out.Subdir != "" && !flowValidPath(out.Subdir) {
		return flowSourceRef{}, errFlowSource
	}
	ref := gitFlowRef(u.Host, repo, "https://"+strings.ToLower(u.Host)+"/"+repo+".git")
	ref.Ref, ref.Subdir = out.Ref, out.Subdir
	return ref, nil
}
func validFlowGitPath(repo string) bool {
	return len(repo) < 300 && flowGitPath.MatchString(repo) && !strings.Contains(repo, "..") && !sensitiveFlow(repo)
}
func gitFlowRef(host, repo, remote string) flowSourceRef {
	if strings.EqualFold(host, "github.com") && strings.Count(repo, "/") == 1 {
		return flowSourceRef{Kind: "github", Repo: repo, Remote: remote}
	}
	return flowSourceRef{Kind: "git", Repo: strings.ToLower(host) + "/" + repo, Remote: remote}
}

// Repository content is untrusted. Fetching must never run its hooks, filters
// or submodules, prompt for a password, or reach the local filesystem.
func flowGit(ctx context.Context, dir string, max int, args ...string) ([]byte, error) {
	bin, err := exec.LookPath("git")
	if err != nil {
		for _, f := range []string{"/usr/bin/git", "/opt/homebrew/bin/git", "/usr/local/bin/git"} {
			if _, e := os.Stat(f); e == nil {
				bin = f
				break
			}
		}
	}
	if bin == "" {
		return nil, errors.New("Install Git on the computer running Drydock to read this repository.")
	}
	fixed := []string{"-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false", "-c", "protocol.allow=never", "-c", "protocol.https.allow=always", "-c", "protocol.ssh.allow=always", "-c", "filter.lfs.smudge=", "-c", "filter.lfs.required=false", "-c", "credential.interactive=false", "-c", "fetch.recurseSubmodules=false"}
	cmd := exec.CommandContext(ctx, bin, append(fixed, args...)...)
	cmd.Dir = dir
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "GIT_") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never", "GIT_LFS_SKIP_SMUDGE=1", "GIT_NO_REPLACE_OBJECTS=1", "GIT_SSH_COMMAND=ssh -o BatchMode=yes -o ConnectTimeout=10", "LC_ALL=C")
	out := &flowLimited{max: max}
	diag := &flowLimited{max: 64 << 10}
	cmd.Stdout, cmd.Stderr = out, diag
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, errors.New("Git did not finish in time. Check the network and try again.")
		}
		return nil, gitFailure(diag.data.String())
	}
	return out.data.Bytes(), nil
}

var errFlowPrivate = errors.New("This repository is private or does not exist. Open Private repository access to sign in, then try again.")

// Raw Git diagnostics can hold addresses and helper output. Classify them.
func gitFailure(s string) error {
	s = strings.ToLower(s)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(s, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("host key verification failed", "remote host identification has changed"):
		return errors.New("The Git server's SSH host key is not trusted on this computer. Connect once from your own terminal and verify the key.")
	case has("permission denied", "authentication failed", "could not read username", "terminal prompts disabled", "repository not found", "access denied", "403", "401", "not found", "does not appear to be a git repository"):
		return errFlowPrivate
	case has("couldn't find remote ref", "not our ref", "unadvertised object"):
		return errors.New("That branch, tag or commit was not found in this repository.")
	case has("could not resolve host", "connection", "timed out", "unable to access"):
		return errors.New("Could not reach the Git server. Check the network and the address.")
	}
	return errors.New("Git could not read this repository. Check the address and your access.")
}

// fetchFlowGit pins a revision and exports it as a ZIP using the Git sign-in
// already configured on this computer.
func fetchFlowGit(ctx context.Context, ref flowSourceRef) (string, []byte, error) {
	dir, err := os.MkdirTemp("", "drydock-git-")
	if err != nil {
		return "", nil, errors.New("Could not prepare a temporary folder for Git.")
	}
	defer os.RemoveAll(dir)
	if _, err = flowGit(ctx, dir, 64<<10, "init", "-q", "--bare", "."); err != nil {
		return "", nil, err
	}
	want := ref.Ref
	if want == "" {
		want = "HEAD"
	}
	if _, err = flowGit(ctx, dir, 1<<20, "fetch", "-q", "--depth", "1", "--no-tags", "--", ref.Remote, want); err != nil {
		return "", nil, err
	}
	raw, err := flowGit(ctx, dir, 256, "rev-parse", "--verify", "FETCH_HEAD^{commit}")
	rev := strings.TrimSpace(string(raw))
	if err != nil || !reviewRevision.MatchString(rev) || reviewRevision.MatchString(ref.Ref) && rev != ref.Ref {
		return "", nil, errors.New("Git returned a different revision than requested.")
	}
	data, err := flowGit(ctx, dir, maxProjectZIP, "archive", "--format=zip", "--prefix=source/", rev)
	if err == nil {
		_, err = inspectProjectArchive(data)
	}
	if err != nil && ref.Subdir != "" {
		// A large monorepo can still be deployed one folder at a time.
		data, err = flowGit(ctx, dir, maxProjectZIP, "archive", "--format=zip", "--prefix=source/", rev, "--", ref.Subdir)
	}
	if err != nil {
		if len(data) > 0 {
			return rev, data, nil
		}
		return "", nil, errors.New("This revision is larger than the 64 MiB import limit, or could not be exported.")
	}
	return rev, data, nil
}

// A repository that answers without any sign-in is public. Nothing from this
// computer's credential store is offered.
func publicFlowGit(ctx context.Context, ref flowSourceRef) bool {
	if !strings.HasPrefix(ref.Remote, "https://") {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	_, err := flowGit(ctx, os.TempDir(), 1<<20, "-c", "credential.helper=", "-c", "http.extraHeader=", "-c", "core.askPass=", "ls-remote", "--quiet", ref.Remote, "HEAD")
	return err == nil
}

// flowGitHubAPI covers the token path. The token is sent only to GitHub's API
// host. Its archive redirect carries its own short-lived authorization.
func flowGitHubAPI(ctx context.Context, client *http.Client, token string, ref flowSourceRef) (rev string, private bool, data []byte, err error) {
	get := func(address string, auth bool, max int) ([]byte, string, int, error) {
		req, e := http.NewRequestWithContext(ctx, "GET", address, nil)
		if e != nil {
			return nil, "", 0, e
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "Drydock")
		if auth {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, e := client.Do(req)
		if e != nil {
			return nil, "", 0, errors.New("Could not reach GitHub. Check the network and try again.")
		}
		defer res.Body.Close()
		b, e := io.ReadAll(io.LimitReader(res.Body, int64(max)+1))
		if e != nil || len(b) > max {
			return nil, "", 0, errors.New("This repository is larger than the 64 MiB import limit.")
		}
		return b, res.Header.Get("Location"), res.StatusCode, nil
	}
	b, _, code, err := get("https://api.github.com/repos/"+ref.Repo, true, 2<<20)
	if err != nil {
		return "", false, nil, err
	}
	if code != 200 {
		if code == 401 {
			return "", false, nil, errors.New("GitHub rejected the saved token. Create a new one and add it again.")
		}
		return "", false, nil, errors.New("The GitHub token cannot read this repository. Give it Contents: Read access to " + ref.Repo + ".")
	}
	var info struct{ Private bool }
	_ = json.Unmarshal(b, &info)
	want := ref.Ref
	if want == "" {
		want = "HEAD"
	}
	b, _, code, err = get("https://api.github.com/repos/"+ref.Repo+"/commits/"+url.PathEscape(want), true, 4<<20)
	if err != nil {
		return "", false, nil, err
	}
	var commit struct{ SHA string }
	if code != 200 || json.Unmarshal(b, &commit) != nil || !reviewRevision.MatchString(commit.SHA) {
		return "", false, nil, errors.New("That branch, tag or commit was not found in this repository.")
	}
	b, next, code, err := get("https://api.github.com/repos/"+ref.Repo+"/zipball/"+commit.SHA, true, maxProjectZIP)
	if err != nil {
		return "", false, nil, err
	}
	if code == 302 || code == 301 || code == 307 {
		u, e := url.Parse(next)
		if e != nil || u.Scheme != "https" || u.Host != "codeload.github.com" || u.User != nil {
			return "", false, nil, errors.New("GitHub returned an unexpected download address. Nothing was imported.")
		}
		if b, _, code, err = get(next, false, maxProjectZIP); err != nil {
			return "", false, nil, err
		}
	}
	if code != 200 {
		return "", false, nil, fmt.Errorf("GitHub returned HTTP %d for this revision.", code)
	}
	return commit.SHA, info.Private, b, nil
}

var flowFolderSkip = regexp.MustCompile(`^(\.git|\.hg|\.svn|node_modules|\.venv|venv|__pycache__|\.terraform|\.gradle|\.idea|\.DS_Store|\.drydock)$`)

// A local folder is copied once. Later edits need an explicit refresh.
func zipFlowFolder(dir string) ([]byte, error) {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil, errors.New("That folder was not found on the computer running Drydock.")
	}
	if home, e := os.UserHomeDir(); e == nil && (dir == home || strings.HasPrefix(home+string(filepath.Separator), dir+string(filepath.Separator))) {
		return nil, errors.New("Choose the project folder itself, not a home or system folder.")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errors.New("Drydock cannot read that folder. Check its permissions.")
	}
	defer root.Close()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	files, total := 0, 0
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return errors.New("Drydock cannot read part of that folder. Check its permissions.")
		}
		if name != "." && flowFolderSkip.MatchString(d.Name()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return nil
		}
		files++
		total += int(st.Size())
		if files > maxProjectMembers || total > maxExpandedProject {
			return errors.New("That folder is larger than the import limit. Choose a smaller project folder.")
		}
		data, err := fs.ReadFile(root.FS(), name)
		if err != nil {
			return errors.New("Drydock cannot read " + path.Base(name) + ". Check its permissions.")
		}
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		h.SetMode(st.Mode().Perm())
		// A fixed time keeps the digest stable for unchanged files.
		h.Modified = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		w, err := z.CreateHeader(h)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	})
	if err != nil {
		return nil, err
	}
	if files == 0 {
		return nil, errors.New("That folder has no project files.")
	}
	if z.Close() != nil || b.Len() > maxProjectZIP {
		return nil, errors.New("That folder is larger than the import limit. Choose a smaller project folder.")
	}
	return b.Bytes(), nil
}

// addSource accepts any supported address. The previous source stays selected
// until the new revision has been downloaded, checked and indexed.
func (p *flowProject) addSource(r *http.Request, in flowInput) error {
	ref, err := parseFlowSource(in.Repo)
	if err != nil {
		return err
	}
	if in.Revision != "" {
		if !validFlowRef(in.Revision) {
			return errors.New("Use a branch, tag or full commit.")
		}
		ref.Ref = in.Revision
	}
	repo := ref.Repo
	if ref.Kind == "folder" {
		repo = ""
	}
	p.Lock()
	if p.Active != "" {
		p.Unlock()
		return errFlowBusy
	}
	if p.Version != in.Version {
		p.Unlock()
		return errChanged
	}
	if p.Snapshot != "" && (!strings.EqualFold(p.Repo, repo) || ref.Kind == "folder" && p.Folder != ref.Folder) {
		p.Unlock()
		return errors.New("This project already uses another source. Start a new project for this one.")
	}
	hadShare, had := p.SourceShare, p.Snapshot != ""
	p.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Minute)
	defer cancel()
	s := p.server
	var rev string
	var data []byte
	private := false
	switch ref.Kind {
	case "folder":
		if data, err = zipFlowFolder(ref.Folder); err != nil {
			return err
		}
		rev, private = digestString(string(data)), true
	case "github":
		if token := s.githubToken(); token != "" {
			rev, private, data, err = flowGitHubAPI(ctx, s.client, token, ref)
		} else if rev, data, err = s.publicGitHub(r.WithContext(ctx), ref); err != nil && s.fetchGit != nil {
			// A failed public read can mean private, rate limited or offline.
			// The local Git sign-in distinguishes these without asking for a token.
			if rev, data, err = s.fetchGit(ctx, ref); err == nil {
				private = !s.publicRepo(ctx, ref)
			}
		}
	default:
		if s.fetchGit == nil {
			return errors.New("Git access is unavailable in this session.")
		}
		rev, data, err = s.fetchGit(ctx, ref)
		private = err == nil && !s.publicRepo(ctx, ref)
	}
	if err != nil {
		return err
	}
	name := repo
	if ref.Kind == "folder" {
		name = filepath.Base(ref.Folder)
	}
	p.Lock()
	defer p.Unlock()
	if p.Version != in.Version || p.Active != "" {
		return errChanged
	}
	// Private code stays on this computer until the user allows sharing. A
	// refresh keeps the choice already made for this project.
	share := !private || had && hadShare
	oldPrivate, oldRemote, oldFolder := p.Private, p.Remote, p.Folder
	p.Private, p.Remote, p.Folder = private, ref.Remote, ref.Folder
	if err = p.importSource(data, repo, rev, name, share); err != nil {
		p.Private, p.Remote, p.Folder = oldPrivate, oldRemote, oldFolder
		return err
	}
	if ref.Subdir != "" && p.sourceDirectory(ref.Subdir) && p.Config.Component != ref.Subdir {
		c := p.Config
		c.Component = ref.Subdir
		c = p.inferSource(c, true)
		return p.configure(c, "source")
	}
	return nil
}

func (s *flowServer) publicGitHub(r *http.Request, ref flowSourceRef) (string, []byte, error) {
	pin := ref.Ref
	if !reviewRevision.MatchString(pin) {
		route := ref.Repo + "/commits?per_page=1"
		if pin != "" {
			route += "&sha=" + url.QueryEscape(pin)
		}
		var rows []struct{ SHA string }
		if getGitHub(r, s.client, route, &rows) != nil || len(rows) == 0 {
			return "", nil, errors.New("Cannot resolve the public GitHub commit. Check repository access or retry after the GitHub rate limit.")
		}
		pin = rows[0].SHA
	}
	if !reviewRevision.MatchString(pin) {
		return "", nil, errors.New("Choose a full commit SHA.")
	}
	req, err := http.NewRequestWithContext(r.Context(), "GET", "https://codeload.github.com/"+ref.Repo+"/zip/"+url.PathEscape(pin), nil)
	if err != nil {
		return "", nil, err
	}
	res, err := s.client.Do(req)
	if err != nil {
		return "", nil, errors.New("GitHub archive download failed. The previous source is unchanged.")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", nil, fmt.Errorf("GitHub returned HTTP %d for this revision.", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxProjectZIP+1))
	if err != nil || len(data) > maxProjectZIP {
		return "", nil, errors.New("Could not download the pinned ZIP within 64 MiB.")
	}
	return pin, data, nil
}

func (p *flowProject) shareSource(in flowInput) error {
	if in.Version != p.Version || p.Snapshot == "" {
		return errChanged
	}
	on := in.Kind == "on"
	if on == p.SourceShare {
		return nil
	}
	p.SourceShare = on
	text := "The connected model can now read filtered project text."
	if !on {
		p.Turns = nil
		text = "Project text is private again. The conversation that used it was cleared."
	}
	p.event("notice", "", "", text)
	return p.save()
}
