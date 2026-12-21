package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const localRepoProfile = ".drydock/local-repo-preview.json"

type localRepoSelection struct{ Repo, Checkout, Branch, AppDir string }

var fullLocalRevision = regexp.MustCompile(`^[a-f0-9]{40}$`)
var safeLocalAppDir = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_/-]{0,127}$`)
var safeLocalBranch = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_./-]{0,127}$`)
var errNoLocalRepo = errors.New("no matching local checkout configured")

func readLocalRepoProfile(filename string) (localRepoSelection, error) {
	var selection localRepoSelection
	st, e := os.Lstat(filename)
	if errors.Is(e, os.ErrNotExist) {
		return selection, errNoLocalRepo
	}
	if e != nil {
		return selection, e
	}
	if !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 4096 {
		return selection, errors.New("checkout profile must be a private regular file")
	}
	data, e := os.ReadFile(filename)
	if e != nil {
		return selection, e
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(&selection) != nil || d.Decode(new(any)) != io.EOF || selection.Repo == "" {
		return selection, errors.New("invalid checkout profile")
	}
	return selection, nil
}

func previewLocalRepo(ctx context.Context, selection localRepoSelection, repo string) (repoReport, error) {
	if !strings.EqualFold(selection.Repo, repo) {
		return repoReport{}, errNoLocalRepo
	}
	if !filepath.IsAbs(selection.Checkout) || !safeLocalBranch.MatchString(selection.Branch) || strings.Contains(selection.Branch, "..") {
		return repoReport{}, errors.New("invalid local repository profile")
	}
	appDir := selection.AppDir
	if appDir != "" && (!safeLocalAppDir.MatchString(appDir) || path.Clean(appDir) != appDir) {
		return repoReport{}, errors.New("invalid configured app directory")
	}
	dir, e := filepath.EvalSymlinks(selection.Checkout)
	if e != nil {
		return repoReport{}, e
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	run := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir, "--no-optional-locks"}, args...)...)
		// Do not route Git through caller-provided repository or tracing settings.
		for _, v := range os.Environ() {
			if !strings.HasPrefix(v, "GIT_") {
				cmd.Env = append(cmd.Env, v)
			}
		}
		cmd.Env = append(cmd.Env, "GIT_OPTIONAL_LOCKS=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1")
		var buf bytes.Buffer
		r, e := cmd.StdoutPipe()
		if e != nil {
			return "", e
		}
		if e = cmd.Start(); e != nil {
			return "", e
		}
		n, readErr := io.Copy(&buf, io.LimitReader(r, (1<<20)+1))
		if n > 1<<20 || readErr != nil {
			_ = cmd.Process.Kill()
		}
		e = cmd.Wait()
		if n > 1<<20 {
			return "", errors.New("local repository listing too large")
		}
		if readErr != nil {
			return "", readErr
		}
		return buf.String(), e
	}
	root, e := run("rev-parse", "--show-toplevel")
	if e != nil || strings.TrimSpace(root) != dir {
		return repoReport{}, errors.New("the registered checkout is not a Git root")
	}
	origin, e := run("config", "--local", "--get", "remote.origin.url")
	found, parse := parsePublicRepo(strings.TrimSpace(origin))
	if !parse {
		if s, ok := strings.CutPrefix(strings.TrimSpace(origin), "git@github.com:"); ok {
			found, parse = parsePublicRepo("https://github.com/" + s)
		}
	}
	if e != nil || !parse || !strings.EqualFold(found, repo) {
		return repoReport{}, errors.New("local checkout origin does not match this repository")
	}
	branch, e := run("symbolic-ref", "--short", "HEAD")
	if e != nil || strings.TrimSpace(branch) != selection.Branch {
		return repoReport{}, errors.New("local checkout is not on its registered branch")
	}
	head, e := run("rev-parse", "--verify", "HEAD")
	head = strings.TrimSpace(head)
	if e != nil || !fullLocalRevision.MatchString(head) {
		return repoReport{}, errors.New("invalid local commit")
	}
	treeArgs := []string{"ls-tree", "-r", "-z", head}
	if appDir != "" {
		treeArgs = append(treeArgs, "--", appDir+"/")
	}
	tree, e := run(treeArgs...)
	if e != nil {
		return repoReport{}, fmt.Errorf("cannot read committed file list: %w", e)
	}
	entries := []repoEntry{}
	for _, line := range strings.Split(tree, "\x00") {
		meta, name, ok := strings.Cut(line, "\t")
		if !ok || !(strings.HasPrefix(meta, "100644 blob ") || strings.HasPrefix(meta, "100755 blob ")) {
			continue
		}
		if appDir != "" {
			if !strings.HasPrefix(name, appDir+"/") {
				continue
			}
			name = strings.TrimPrefix(name, appDir+"/")
		}
		if strings.HasPrefix(name, ".github/workflows/") && (path.Ext(name) == ".yml" || path.Ext(name) == ".yaml") {
			entries = append(entries, repoEntry{Name: ".github/workflows", Type: "file"})
			continue
		}
		if strings.Contains(name, "/") {
			continue
		}
		entries = append(entries, repoEntry{Name: name, Type: "file"})
	}
	if len(entries) == 0 {
		return repoReport{}, errors.New("no committed project files found at the registered path")
	}
	signals, tools, docker := repoFacts(entries, "")
	return repoReport{Repo: repo, Branch: selection.Branch, Signals: signals, NativeTools: tools, IntegrationTools: repoIntegrations(entries), DockerConfig: docker, LocalCheckout: true, Revision: head, AppDir: appDir}, nil
}
