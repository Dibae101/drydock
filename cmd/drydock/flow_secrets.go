package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Secret values live in this process only. There is no reader endpoint, and
// nothing here is written to a project, a log or a model request. The release
// step sends them to a private file on the selected server.
type flowSecrets struct {
	sync.Mutex
	github  string
	entries map[string]map[string]string
}

func newFlowSecrets() *flowSecrets { return &flowSecrets{entries: map[string]map[string]string{}} }
func (s *flowSecrets) values(project, env string) map[string]string {
	s.Lock()
	defer s.Unlock()
	out := map[string]string{}
	for k, v := range s.entries[project+"/"+env] {
		out[k] = v
	}
	return out
}
func (s *flowSecrets) set(project, env, name, value string) {
	s.Lock()
	defer s.Unlock()
	key := project + "/" + env
	if s.entries[key] == nil {
		s.entries[key] = map[string]string{}
	}
	if value == "" {
		delete(s.entries[key], name)
		return
	}
	s.entries[key][name] = value
}
func (s *flowServer) githubToken() string {
	s.secrets.Lock()
	defer s.secrets.Unlock()
	return s.secrets.github
}
func (s *flowServer) setGitHubToken(token string) {
	s.secrets.Lock()
	s.secrets.github = token
	s.secrets.Unlock()
}

var flowGitHubToken = regexp.MustCompile(`^(gh[pousr]_[A-Za-z0-9]{20,255}|github_pat_[A-Za-z0-9_]{20,255}|[a-f0-9]{40})$`)

type secretInput struct {
	Action, ID, Environment string
	Values                  map[string]string
	Names, Skip             []string
	Version                 int
	URL                     string
	Heal                    bool
}

func (s *flowServer) secretCard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !dockerLocalOrigin(r) || r.Header.Get("X-Drydock-Credential-Card") != "1" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "Open the private form in Drydock.", 403)
		return
	}
	var in secretInput
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
	d.DisallowUnknownFields()
	if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF {
		http.Error(w, "Invalid private form request.", 400)
		return
	}
	if in.Action == "github" || in.Action == "github-clear" || in.Action == "github-status" {
		if in.Action == "github" {
			token := strings.TrimSpace(in.Values["token"])
			if !flowGitHubToken.MatchString(token) {
				http.Error(w, "Paste a GitHub token that starts with github_pat_ or ghp_.", 400)
				return
			}
			login, err := s.checkGitHubToken(r, token)
			if err != nil {
				http.Error(w, err.Error(), 409)
				return
			}
			s.setGitHubToken(token)
			conversationJSON(w, flowMap{"Connected": true, "Login": login})
			return
		}
		if in.Action == "github-clear" {
			s.setGitHubToken("")
		}
		conversationJSON(w, flowMap{"Connected": s.githubToken() != ""})
		return
	}
	p, err := s.project(in.ID)
	if err != nil {
		flowFail(w, err)
		return
	}
	if in.Action == "alerts" {
		if err := p.setAlerts(r.Context(), in.Version, alertInput{URL: in.URL, Heal: in.Heal}); err != nil {
			http.Error(w, err.Error(), 409)
			return
		}
		conversationJSON(w, flowMap{"Saved": true})
		return
	}
	p.Lock()
	defer p.Unlock()
	env := p.Config.Environment
	switch in.Action {
	case "status":
	case "save":
		if err = p.saveSecrets(in); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
	default:
		http.Error(w, "Invalid private form request.", 400)
		return
	}
	held := s.secrets.values(p.ID, env)
	names := slices.Clone(p.SecretNames)
	view := []flowMap{}
	for _, name := range names {
		_, ok := held[name]
		view = append(view, flowMap{"Name": name, "InMemory": ok})
	}
	conversationJSON(w, flowMap{"Environment": env, "Names": view, "Suggested": p.Required, "Needs": p.openNeeds()})
}

func (s *flowServer) checkGitHubToken(r *http.Request, token string) (string, error) {
	req, err := http.NewRequestWithContext(r.Context(), "GET", "https://api.github.com/user", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Drydock")
	res, err := s.client.Do(req)
	if err != nil {
		return "", errors.New("Could not reach GitHub to check this token. Try again.")
	}
	defer res.Body.Close()
	var user struct{ Login string }
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&user) != nil || user.Login == "" {
		return "", errors.New("GitHub did not accept this token. Check that it has not expired.")
	}
	return user.Login, nil
}

// Saving a value never changes the plan revision. Names are recorded so a
// release can tell when a value is missing.
func (p *flowProject) saveSecrets(in secretInput) error {
	if in.Environment != "" && in.Environment != p.Config.Environment {
		return errChanged
	}
	if p.Active != "" {
		return errFlowBusy
	}
	names := []string{}
	for _, n := range in.Names {
		if !shipEnvName.MatchString(n) || slices.Contains(names, n) {
			return errors.New("Use simple names such as DATABASE_URL.")
		}
		names = append(names, n)
	}
	if len(names) > 80 {
		return errors.New("Save up to 80 secret values.")
	}
	for k, v := range in.Values {
		if !slices.Contains(names, k) || len(v) > 16<<10 {
			return errors.New("Check the names and lengths of these values.")
		}
		if strings.ContainsAny(v, "\r\n\x00") {
			return errors.New(k + " has line breaks. Docker environment files hold single-line values. Encode it as Base64 first.")
		}
	}
	for _, old := range p.SecretNames {
		if !slices.Contains(names, old) {
			p.server.secrets.set(p.ID, p.Config.Environment, old, "")
		}
	}
	for k, v := range in.Values {
		if v != "" {
			p.server.secrets.set(p.ID, p.Config.Environment, k, v)
		}
	}
	for _, n := range in.Skip {
		if !shipEnvName.MatchString(n) || len(p.Skipped) > 80 {
			return errors.New("Use simple names such as DATABASE_URL.")
		}
		if !slices.Contains(p.Skipped, n) {
			p.Skipped = append(p.Skipped, n)
		}
	}
	p.Skipped = slices.DeleteFunc(p.Skipped, func(n string) bool { return slices.Contains(names, n) })
	slices.Sort(names)
	p.SecretNames = names
	// An approval given before the change must not run with other values.
	if p.Review != nil && (p.Review.Kind == "rehearsal" || p.Review.Kind == "release") {
		p.step(p.Review.Kind, "planned", "Secret values changed. Review this step again.")
		p.Review, p.pending = nil, nil
		p.Status = "planning"
	}
	if p.Config.clouds() {
		// The generated template lists these names, and a new value needs a new
		// change preview.
		if err := p.configure(p.Config, "secrets"); err != nil {
			return err
		}
	}
	p.event("notice", "", "", "Secret values saved for "+p.Config.Environment+": "+firstOf(strings.Join(names, ", "), "none")+".")
	return p.save()
}

func (s *flowServer) artifact(w http.ResponseWriter, r *http.Request) {
	if !workspaceLoopback(r.Host) || r.Header.Get("X-Drydock-Conversation") != "1" {
		http.Error(w, "Local workspace required.", 403)
		return
	}
	p, err := s.project(r.URL.Query().Get("id"))
	if err != nil {
		flowFail(w, err)
		return
	}
	p.Lock()
	run, ok, name, dir := p.Run, len(p.Artifacts) > 0, p.App, p.dir
	p.Unlock()
	if !ok {
		http.Error(w, "This run has no build output.", 404)
		return
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		flowFail(w, err)
		return
	}
	defer root.Close()
	f, err := root.Open(filepath.Join("runs", run, "artifacts.tar.gz"))
	if err != nil {
		http.Error(w, "The build output is no longer on this computer.", 404)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.tar.gz"`)
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(10 * time.Minute))
	_, _ = io.Copy(w, f)
}
