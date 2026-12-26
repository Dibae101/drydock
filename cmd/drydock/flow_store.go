package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// A project is a single writer. External work runs without the lock. Every
// result has to match the original revision and task attempt before advancing.
type flowConfig struct {
	Language                                                        string     `json:",omitempty"`
	Framework                                                       string     `json:",omitempty"`
	Tasks                                                           []flowTask `json:",omitempty"`
	Warehouse                                                       bool       `json:",omitempty"`
	Goal, Component, CI, Job, Build, Health, Environment, Objective string
	Port                                                            int
	Monitor, Logs, Docker                                           bool
	Tools                                                           []string
	Bindings                                                        map[string]string
	// Container deployment. Driver is chosen by Drydock from the target.
	Driver, Kind, Dockerfile, Expose, Domain, Output string            `json:",omitempty"`
	Template                                         string            `json:",omitempty"` // CloudFormation, for an AWS account
	HostPort                                         int               `json:",omitempty"`
	Env                                              map[string]string `json:",omitempty"`
	Services, Migrate, Volumes                       []string          `json:",omitempty"`
}
type flowFile struct {
	Path, Hash string
	Size       int
	Excluded   bool
}
type flowReference struct {
	ID, Name, Hash, TextHash, Status string
	Pages                            int
	Share                            bool
}
type flowStep struct {
	ID, Title, Tool, State, Detail string
	Attempt                        int
}
type flowEvent struct {
	Run                    string
	Seq                    int
	At                     time.Time
	Kind, Step, Tool, Text string
	Attempt                int
	State                  string `json:",omitempty"`
	Title                  string `json:",omitempty"`
}
type flowTurn struct {
	ViewTool                      string `json:",omitempty"`
	fromView, fromTool            string
	View                          string   `json:",omitempty"`
	Skills                        []string `json:",omitempty"`
	Skill                         string   `json:",omitempty"`
	Guidance                      string   `json:",omitempty"`
	Automatic                     bool
	Revision, ContextMode         string
	Included, Eligible            int
	ID, User, Reply, Task, Status string
	At                            time.Time
	Sources, Suggestions          []string
	Metrics                       *modelReplyMetrics
	InputBytes, Version           int
	Draft                         *flowConfig
	Script                        string `json:",omitempty"`
}
type flowDecision struct {
	Key, Value, Origin string
	At                 time.Time
}
type flowData struct {
	// Choices about working style. They never change what is deployed, so they
	// do not create a new plan revision.
	Autopilot string   `json:",omitempty"`
	Skipped   []string `json:",omitempty"`
	AutoRead  bool     `json:",omitempty"`

	Scripts []flowScript `json:",omitempty"`

	App, Remote, Folder                                                                           string                  `json:",omitempty"`
	Private                                                                                       bool                    `json:",omitempty"`
	Recipe                                                                                        *flowRecipe             `json:",omitempty"`
	RecipeError                                                                                   string                  `json:",omitempty"`
	Release                                                                                       *flowRelease            `json:",omitempty"`
	Failure                                                                                       *flowFailure            `json:",omitempty"`
	Places                                                                                        []flowPlace             `json:",omitempty"`
	SecretNames                                                                                   []string                `json:",omitempty"`
	Artifacts                                                                                     []string                `json:",omitempty"`
	ExecutionPins                                                                                 map[string]executionPin `json:",omitempty"`
	BuildProof                                                                                    *flowBuildProof         `json:",omitempty"`
	Lab                                                                                           *warehouseRun           `json:",omitempty"`
	ArchiveHash                                                                                   string
	SourceShare                                                                                   bool
	ID, Name, Repo, Revision, Snapshot, SourcePrefix, Image, Preview, Digest, Run, Status, Active string
	Version, Seq                                                                                  int
	Created, Updated                                                                              time.Time
	Config                                                                                        flowConfig
	Files, Deploy                                                                                 []flowFile
	References                                                                                    []flowReference
	Decisions                                                                                     []flowDecision
	Steps                                                                                         []flowStep
	Events                                                                                        []flowEvent
	Turns                                                                                         []flowTurn
	Target                                                                                        *targetCheck
	Components, Required, Findings                                                                []string
	Review                                                                                        *flowReview
}
type flowReview struct {
	ID, Kind, Title, Detail, Digest string
	Expires                         time.Time
}
type flowProject struct {
	lastInspection *skillInspection
	live           *sshObservation
	checkSequence  uint64
	sync.Mutex
	flowData
	dir        string
	preview    *staticRun
	pending    *flowTicket
	cancel     context.CancelFunc
	notify     chan struct{}
	server     *flowServer
	labSession bool
	explained  string
}
type flowServer struct {
	sync.Mutex
	skillMu    sync.Mutex
	skillSlots chan struct{}
	root       string
	projects   map[string]*flowProject
	complete   textChat
	client     *http.Client
	cache      *agentEvidenceStore
	mux        *http.ServeMux
	execution  chan struct{}
	modelSlots chan struct{}
	secrets    *flowSecrets
	fetchGit   func(context.Context, flowSourceRef) (string, []byte, error)
	publicRepo func(context.Context, flowSourceRef) bool
}

func flowID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

var flowIDPattern = regexp.MustCompile(`^[0-9a-f]{24}$`)
var errChanged = errors.New("This project changed. Refresh the workflow before continuing.")
var errFlowBusy = errors.New("An operation is running. Pause or stop it before changing the workflow.")

func flowValidPath(name string) bool {
	return name != "." && fs.ValidPath(name) && filepath.IsLocal(filepath.FromSlash(name)) && !strings.ContainsAny(name, "\\:\x00") && len(name) < 1024
}

// Use a rooted descriptor even after a path has passed lexical validation.
// Never resolve a user-supplied symlink, including aliases inside the project.
func flowRoot(dir, name string) (*os.Root, error) {
	if !flowValidPath(name) {
		return nil, fs.ErrInvalid
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fs.ErrPermission
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	for part := name; part != "."; part = path.Dir(part) {
		fi, e := root.Lstat(filepath.FromSlash(part))
		if errors.Is(e, fs.ErrNotExist) {
			continue
		}
		if e != nil || fi.Mode()&os.ModeSymlink != 0 || (part == name && !fi.Mode().IsRegular()) {
			root.Close()
			return nil, fs.ErrPermission
		}
	}
	return root, nil
}
func readFlow(dir, name string, max int) ([]byte, error) {
	root, err := flowRoot(dir, name)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open(filepath.FromSlash(name))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(max+1)))
	if len(b) > max {
		return nil, errors.New("File exceeds read limit.")
	}
	return b, err
}
func writeFlow(dir, name string, b []byte) error {
	root, err := flowRoot(dir, name)
	if err != nil {
		return err
	}
	defer root.Close()
	if err = root.MkdirAll(filepath.FromSlash(path.Dir(name)), 0700); err != nil {
		return err
	}
	temp := filepath.FromSlash(name + "." + flowID() + ".tmp")
	f, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(temp)
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return root.Rename(temp, filepath.FromSlash(name))
}
func prettyFlow(v any) []byte {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		panic(err)
	}
	return append(b, '\n')
}
func (s *flowServer) project(id string) (*flowProject, error) {
	if !flowIDPattern.MatchString(id) {
		return nil, fs.ErrInvalid
	}
	s.Lock()
	defer s.Unlock()
	if p := s.projects[id]; p != nil {
		return p, nil
	}
	dir, err := filepath.Abs(filepath.Join(s.root, id))
	if err != nil {
		return nil, err
	}
	b, err := readFlow(dir, "project.json", 16<<20)
	if err != nil {
		return nil, err
	}
	p := &flowProject{server: s, dir: dir, notify: make(chan struct{})}
	if json.Unmarshal(b, &p.flowData) != nil || p.ID != id || !flowIDPattern.MatchString(p.Run) || p.Snapshot != "" && (!flowIDPattern.MatchString(p.Snapshot) || len(p.Revision) < 12) || p.validate(p.Config) != nil {
		return nil, errors.New("Invalid project metadata. The original files were kept.")
	}
	if p.Preview != "" {
		p.stopPreview()
	}
	if p.Active == "script" {
		p.Active = "" // The script keeps running on its machine. See followScript.
	}
	if p.Review != nil || p.Active != "" || p.labOpen() {
		if p.Review != nil {
			state := "planned"
			if p.labOpen() && p.Review.Kind == "plan" {
				state = "unknown"
			}
			p.step(p.Review.Kind, state, "Review expired with the previous session.")
		}
		p.Review = nil
		p.Status = "paused"
		if p.Active != "" {
			p.step(p.Active, "unknown", "Interrupted. Check the actual target before retrying.")
			p.Active = ""
		}
		p.event("notice", "", "", "Session restarted. Recheck status and review changes before continuing.")
		if p.labOpen() {
			p.Status = "unknown"
			p.event("notice", "", "", "Lab authorization expired. Review cleanup for the existing run before starting another.")
		}
	}
	for i := range p.Scripts {
		if p.Scripts[i].State == "running" {
			p.Scripts[i].State = "unknown"
		}
	}
	for i := range p.Turns {
		if p.Turns[i].Status == "thinking" {
			p.Turns[i].Status = "interrupted"
		}
	}
	if err = p.save(); err != nil {
		return nil, err
	}
	s.projects[id] = p
	return p, nil
}
func (s *flowServer) create(name string) (*flowProject, error) {
	name = strings.TrimSpace(name)
	if len(name) > 120 || strings.ContainsAny(name, "\n\r\t") || secretPattern.MatchString(name) {
		return nil, fs.ErrInvalid
	}
	if name == "" {
		name = "New project"
	}
	dir, err := filepath.Abs(s.root)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	stat, err := os.Lstat(dir)
	if err != nil || !stat.IsDir() || stat.Mode()&os.ModeSymlink != 0 {
		return nil, fs.ErrPermission
	}
	id := flowID()
	dir = filepath.Join(dir, id)
	if err = os.Mkdir(dir, 0700); err != nil {
		return nil, err
	}
	p := &flowProject{dir: dir, server: s, notify: make(chan struct{}), flowData: flowData{ID: id, Name: name, Created: time.Now().UTC(), Run: flowID(), Status: "planning", Config: flowConfig{Goal: "deploy", Environment: "staging", Bindings: map[string]string{}}}}
	for _, sub := range []string{"source", "deploy", "references", "memory", "runs", ".internal"} {
		if err = os.Mkdir(filepath.Join(dir, sub), 0700); err != nil {
			return nil, err
		}
	}
	p.resetSteps()
	if err = p.save(); err != nil {
		return nil, err
	}
	s.Lock()
	s.projects[id] = p
	s.Unlock()
	return p, nil
}
func (s *flowServer) list() any {
	type item struct {
		ID, Name, Repo, Status string
		Updated                time.Time
	}
	items := []item{}
	entries, _ := os.ReadDir(s.root)
	for _, entry := range entries {
		if !entry.IsDir() || !flowIDPattern.MatchString(entry.Name()) {
			continue
		}
		b, err := readFlow(filepath.Join(s.root, entry.Name()), "project.json", 16<<20)
		var info item
		if err == nil && json.Unmarshal(b, &info) == nil && info.ID == entry.Name() {
			items = append(items, info)
		}
	}
	slices.SortFunc(items, func(a, b item) int { return b.Updated.Compare(a.Updated) })
	return items
}
func (p *flowProject) save() error {
	p.Updated = time.Now().UTC()
	p.Seq++
	p.keepPlace()
	if err := writeFlow(p.dir, "project.json", prettyFlow(p.flowData)); err != nil {
		return err
	}
	close(p.notify)
	p.notify = make(chan struct{})
	return nil
}
func (p *flowProject) step(id, state, detail string) {
	for i := range p.Steps {
		st := &p.Steps[i]
		if st.ID != id {
			continue
		}
		if state == "running" && st.State != "running" && st.State != "review" {
			st.Attempt++
		}
		st.State = state
		st.Detail = detail
		p.event("step", id, st.Tool, detail)
		return
	}
}
func (p *flowProject) event(kind, step, tool, message string) {
	if len(message) > 2400 {
		message = message[:2400]
	}
	if secretPattern.MatchString(message) {
		message = "[Sensitive diagnostic omitted]"
	}
	p.Seq++
	e := flowEvent{Run: p.Run, Seq: p.Seq, At: time.Now().UTC(), Kind: kind, Step: step, Tool: tool, Text: message}
	for _, s := range p.Steps {
		if s.ID == step {
			e.Attempt = s.Attempt
			if kind == "step" {
				e.State, e.Title = s.State, s.Title
			}
		}
	}
	p.Events = append(p.Events, e)
	if len(p.Events) > 300 {
		p.Events = p.Events[len(p.Events)-300:]
	}
	name := "runs/" + p.Run + "/events.ndjson"
	root, err := flowRoot(p.dir, name)
	if err != nil {
		return
	}
	defer root.Close()
	if root.MkdirAll(filepath.FromSlash(path.Dir(name)), 0700) != nil {
		return
	}
	f, err := root.OpenFile(filepath.FromSlash(name), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err == nil {
		_ = json.NewEncoder(f).Encode(e)
		_ = f.Close()
	}
}
func (p *flowProject) snapshot() []byte {
	where := ""
	if c := p.proposedScript(); c != nil {
		where, _ = p.scriptWhere(c)
	}
	return prettyFlow(struct {
		flowData
		Folder             string
		WarehouseAvailable bool
		Needs              []flowNeed
		Ask                *flowAsk
		ScriptWhere        string `json:",omitempty"`
		flowInventory
	}{p.flowData, p.dir, p.warehouseMatches(), p.openNeeds(), p.yourTurn(), where, p.server.capabilities(p.ID, p.Target)})
}
func (p *flowProject) remember(key, value, origin string) {
	p.Decisions = append(p.Decisions, flowDecision{key, value, origin, time.Now().UTC()})
	if len(p.Decisions) > 200 {
		p.Decisions = p.Decisions[len(p.Decisions)-200:]
	}
}

type flowInput struct {
	View, ViewTool                                                                                   string
	Action, ID, Name, Repo, Revision, Message, Turn, File, Review, Kind, Target, Profile, Auth, Hash string
	Version, After                                                                                   int
	Config                                                                                           *flowConfig
	Script                                                                                           *flowScriptInput
}

func registerWorkflows(mux *http.ServeMux, root string, complete textChat, cache *agentEvidenceStore) *flowServer {
	s := &flowServer{root: root, skillSlots: make(chan struct{}, 2), projects: map[string]*flowProject{}, mux: mux, cache: cache, complete: complete, client: fixedClient(35 * time.Second), execution: make(chan struct{}, 1), modelSlots: make(chan struct{}, 3), secrets: newFlowSecrets()}
	s.fetchGit, s.publicRepo = fetchFlowGit, publicFlowGit
	mux.HandleFunc("POST /api/workflow", s.handle)
	mux.HandleFunc("POST /api/workflow/tool-view", s.toolView)
	mux.HandleFunc("POST /api/workflow/upload", s.upload)
	mux.HandleFunc("POST /api/workflow/secrets", s.secretCard)
	mux.HandleFunc("GET /api/workflow/artifact", s.artifact)
	return s
}
func flowFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		http.Error(w, "Project file unavailable. Refresh the workspace.", 404)
	case errors.Is(err, fs.ErrPermission), errors.Is(err, fs.ErrInvalid):
		http.Error(w, "Invalid or inaccessible workspace item.", 400)
	default:
		var pe *fs.PathError
		if errors.As(err, &pe) {
			http.Error(w, "Could not save or read the local workspace. Check its permissions and space.", 500)
			return
		}
		http.Error(w, err.Error(), 409)
	}
}
func (s *flowServer) handle(w http.ResponseWriter, r *http.Request) {
	if !dockerLocalOrigin(r) {
		http.Error(w, "Local workspace required.", 403)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	var in flowInput
	if !decodeLocalJSON(w, r, &in) {
		return
	}
	if in.Action == "list" {
		conversationJSON(w, s.list())
		return
	}
	if in.Action == "skills" {
		view := flowMap{"Entries": skillLibrary()}
		if err := s.materializeSkills(""); err != nil {
			view["Warning"] = err.Error()
		}
		conversationJSON(w, view)
		return
	}
	if in.Action == "jenkins-skills" {
		conversationJSON(w, s.skillView())
		return
	}
	var p *flowProject
	var err error
	if in.Action == "create" {
		p, err = s.create(in.Name)
	} else {
		p, err = s.project(in.ID)
	}
	if err != nil {
		flowFail(w, err)
		return
	}
	if in.Action == "connection" {
		observation, err := p.checkConnection(r.Context(), in, pingSSH)
		if err != nil {
			flowFail(w, err)
			return
		}
		conversationJSON(w, observation)
		return
	}
	if in.Action == "tool-check" {
		report, err := p.targetToolCheck(r.Context(), in, executeBoundTargetCommand)
		if err != nil {
			flowFail(w, err)
			return
		}
		conversationJSON(w, report)
		return
	}
	if in.Action == "skill-check" {
		report, err := p.skillCheck(r.Context(), in)
		if err != nil {
			flowFail(w, err)
			return
		}
		conversationJSON(w, report)
		return
	}
	if in.Action == "chat" {
		err = p.chat(r, in)
	} else if in.Action == "script" {
		err = p.scriptAction(in)
	} else if in.Action == "github" || in.Action == "source" {
		err = p.addSource(r, in)
	} else if in.Action == "service" {
		var view any
		if view, err = p.serviceAction(r.Context(), in); err == nil && view != nil {
			conversationJSON(w, view)
			return
		}
	} else if in.Action == "target" {
		err = p.target(r, in)
	} else if in.Action == "review" || in.Action == "approve" || in.Action == "lab-cleanup" {
		err = p.dispatch(in)
	} else {
		p.Lock()
		defer p.Unlock()
		switch in.Action {
		case "lab-replan":
			err = p.reviewReplan(in)
		case "warehouse":
			err = p.selectWarehouse(in)
		case "create", "state":
			if in.After > 0 && in.After == p.Seq {
				ch := p.notify
				p.Unlock()
				select {
				case <-ch:
				case <-r.Context().Done():
				case <-time.After(12 * time.Second):
				}
				p.Lock()
				if in.After == p.Seq {
					conversationJSON(w, map[string]bool{"unchanged": true})
					return
				}
			}
		case "file":
			var text string
			text, err = p.file(in.File)
			if err == nil {
				conversationJSON(w, map[string]string{"Text": text})
				return
			}
		case "settings":
			if in.Config == nil || in.Version != p.Version {
				err = errChanged
			} else if p.Active != "" {
				err = errFlowBusy
			} else {
				err = p.configure(*in.Config, "settings")
			}
		case "pause", "resume", "stop":
			if in.Version != p.Version {
				err = errChanged
				break
			}
			p.Review = nil
			p.pending = nil
			p.Status = map[string]string{"pause": "paused", "resume": "planning", "stop": "stopped"}[in.Action]
			if in.Action == "stop" && p.Preview != "" {
				p.stopPreview()
			}
			if in.Action == "stop" && p.cancel != nil && !p.labOpen() {
				p.cancel()
			}
			msg := map[string]string{"pause": "Pause requested. No following step will start.", "resume": "Ready to continue from the last verified step.", "stop": "Stop requested. Check any active remote work before retrying."}[in.Action]
			if in.Action == "stop" && p.labOpen() && p.Active != "" {
				msg = "Finishing the current lab step before stopping. Review cleanup once the operation settles."
			}
			p.event("control", p.Active, "", msg)
			err = p.save()
		case "dismiss":
			if p.Review != nil && p.Review.ID == in.Review {
				state := "planned"
				if p.labOpen() && p.Review.Kind == "plan" {
					state = "unknown"
				}
				p.step(p.Review.Kind, state, "Review dismissed. No action taken.")
				p.Review = nil
				p.pending = nil
				p.Status = "planning"
				err = p.save()
			}
		case "retry-rehearsal":
			if p.Config.Warehouse || in.Version != p.Version || p.Active != "" || p.statusOf("release") != "blocked" || p.statusOf("rehearsal") != "verified" {
				err = errChanged
				break
			}
			p.step("rehearsal", "planned", "Previous rehearsal receipt superseded.")
			p.step("release", "planned", "Awaiting fresh rehearsal.")
			p.pending = nil
			p.Review = nil
			p.Status = "planning"
			err = p.save()
		case "clear-chat":
			p.lastInspection = nil
			p.Turns = nil
			err = p.save()
		case "remove-reference":
			err = p.removeReference(in)
		case "inspect":
			var v flowInspection
			v, err = p.inspectDeploy()
			if err == nil {
				conversationJSON(w, v)
				return
			}
		case "reconcile":
			err = p.reconcile(in)
		case "refresh":
			err = p.refresh()
		case "share":
			err = p.shareSource(in)
		case "rerun":
			err = p.rerun(in)
		case "autopilot":
			err = p.setAutopilot(in)
		case "keep-settings":
			for i := range p.Turns {
				p.Turns[i].Draft = nil
			}
			err = p.save()
		case "environment":
			err = p.useEnvironment(in)
		case "promote":
			err = p.promote(in)
		default:
			err = fmt.Errorf("Unsupported workflow request.")
		}
		if err == nil {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(p.snapshot())
			return
		}
	}
	if err != nil {
		flowFail(w, err)
		return
	}
	p.Lock()
	defer p.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(p.snapshot())
}
