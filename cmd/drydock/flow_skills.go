package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Only shipped resources participate in execution. A workspace can keep a
// private copy for inspection. Project archives never supply skill code.
//
//go:embed skills/jenkins/jenkins-plan/SKILL.md skills/jenkins/jenkins-verify/SKILL.md skills/jenkins/references/jenkins.md skills/jenkins/scripts/check.py
var skillAssets embed.FS

const jenkinsProofSchema = "jenkins/v1"

type flowSkillManifest struct {
	Tool, Version, Schema, Reviewed, Compatibility string
	Files                                          map[string]string
}

var jenkinsSkill = func() flowSkillManifest {
	m := flowSkillManifest{"jenkins", "1.0.0", jenkinsProofSchema, "2026-12-24", "Jenkins 2.x · build with a pinned controller version", map[string]string{}}
	for _, name := range []string{"jenkins-plan/SKILL.md", "jenkins-verify/SKILL.md", "references/jenkins.md", "scripts/check.py"} {
		m.Files[name] = digestString(jenkinsAsset(name))
	}
	return m
}()

func jenkinsAsset(name string) string {
	b, err := skillAssets.ReadFile("skills/jenkins/" + name)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func (s *flowServer) checkSkills() error {
	s.skillMu.Lock()
	defer s.skillMu.Unlock()
	dir := filepath.Dir(s.root)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errors.New("Could not prepare the local skills folder.")
	}
	files := map[string][]byte{
		"skills/jenkins/manifest.json": prettyFlow(jenkinsSkill),
		"skills/index.json":            libraryIndex(),
	}
	for name := range jenkinsSkill.Files {
		files["skills/jenkins/"+name] = []byte(jenkinsAsset(name))
	}
	for path, expected := range files {
		actual, err := readFlow(dir, path, 64<<10)
		if errors.Is(err, fs.ErrNotExist) || (path == "skills/index.json" && err == nil && bytes.Equal(actual, prettyFlow([]flowSkillManifest{jenkinsSkill}))) {
			if err = writeFlow(dir, path, expected); err == nil {
				continue
			}
		}
		if err != nil || !bytes.Equal(expected, actual) {
			return fmt.Errorf("Check %s. The local copy is unavailable or differs from the bundled version. Preserve local edits and restore the reviewed copy.", path)
		}
	}
	return nil
}

func (s *flowServer) skillView() flowMap {
	v := flowMap{"Manifest": jenkinsSkill, "Planning": jenkinsAsset("jenkins-plan/SKILL.md"), "Verification": jenkinsAsset("jenkins-verify/SKILL.md"), "References": jenkinsAsset("references/jenkins.md")}
	if err := s.checkSkills(); err != nil {
		v["Warning"] = err.Error()
	}
	return v
}

var jenkinsTerm = regexp.MustCompile(`(?i)\bjenkins(?:file)?\b`)

// Read just the selected guidance into the model context. No user-supplied
// file or tool metadata is ever promoted into the system message.
func (p *flowProject) skillContext(message string, turn *flowTurn, data map[string]any, policy *jenkinsPolicy) {
	if p.Config.Warehouse {
		return
	}
	selected := jenkinsTerm.MatchString(message) || turn.fromTool == "jenkins"
	if policy != nil {
		data["registeredJenkinsBuild"] = policy
		lower := strings.ToLower(message)
		selected = selected || strings.Contains(lower, "connected") || strings.Contains(lower, "registered")
	}
	for _, st := range p.Steps {
		if st.Tool == "jenkins" && (p.Active == st.ID || p.Active == "" && st.State != "verified") {
			selected = true
		}
	}
	if !selected && (p.BuildProof == nil || !turn.Automatic && !strings.Contains(strings.ToLower(message), "build")) {
		return
	}
	mode := "jenkins-plan"
	if p.BuildProof != nil || turn.Automatic {
		mode = "jenkins-verify"
		if p.BuildProof != nil {
			data["buildProof"] = p.BuildProof
		}
	}
	if err := p.server.checkSkills(); err != nil {
		data["skillWarning"] = err.Error()
	}
	turn.Skill = mode + "@" + jenkinsSkill.Version
	data["selectedSkill"] = flowMap{"id": turn.Skill, "guidance": jenkinsAsset(mode + "/SKILL.md"), "reference": jenkinsAsset("references/jenkins.md")}
}

// The connector owns the real Jenkins job. A suggested name is never an
// alternative execution target. Retain any explicit project choice for review.
func (p *flowProject) bindSuggestedJob(next *flowConfig) bool {
	inv := p.server.capabilities(p.ID, p.Target)
	if inv.JenkinsBuild == nil {
		return false
	}
	for _, task := range next.Tasks {
		if task.Stage == "build" && task.Tool == "jenkins" && slices.Contains(inv.Capabilities, task) {
			job := inv.JenkinsBuild.Job
			if p.Config.Job != "" {
				job = p.Config.Job
			}
			replaced := next.Job != "" && next.Job != job
			next.Job = job
			return replaced
		}
	}
	return false
}

type jenkinsPolicy struct {
	Schema, Job, Version string
	MinTests             int
	TestsOnly            bool
}
type jenkinsObservation struct {
	Version, Job, Result, Checkout, Artifact string
	Number                                   int
	Passed, Failed                           *int
}
type flowProofCheck struct{ ID, Expected, Actual, Status string }
type flowBuildProof struct {
	Schema, Skill, Run, Step, Attempt, Plan, Revision, Target, State string
	At                                                               time.Time
	Checks                                                           []flowProofCheck
}

var jenkinsVersion = regexp.MustCompile(`^2\.[0-9]{1,5}(\.[0-9]{1,5})?$`)
var jenkinsSourceID = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

func validJenkinsJob(job string) bool {
	return len(job) > 0 && len(job) <= 160 && flowJob.MatchString(job) && !strings.Contains(job, "..") && !sensitiveFlow(job)
}
func (policy *jenkinsPolicy) valid() bool {
	return policy != nil && policy.Schema == jenkinsProofSchema && validJenkinsJob(policy.Job) && jenkinsVersion.MatchString(policy.Version) && policy.MinTests > 0 && policy.MinTests <= 10000000
}

func skillPython() string {
	paths := []string{"/usr/bin/python3", "/opt/homebrew/bin/python3", "/usr/local/bin/python3"}
	if runtime.GOOS == "windows" {
		paths = nil
		if root := os.Getenv("ProgramFiles"); filepath.IsAbs(root) {
			for _, v := range []string{"315", "314", "313", "312", "311", "310", "39"} {
				paths = append(paths, filepath.Join(root, "Python"+v, "python.exe"))
			}
		}
	}
	for _, bin := range paths {
		if st, err := os.Stat(bin); err == nil && st.Mode().IsRegular() && (runtime.GOOS == "windows" || st.Mode()&0111 != 0) {
			return bin
		}
	}
	return ""
}

func (w *flowWork) pinJenkins(policy *jenkinsPolicy) error {
	if !policy.valid() || policy.TestsOnly && w.Config.Goal != "build" || w.Config.Job != "" && policy.Job != w.Config.Job {
		return errors.New("Register a matching Jenkins job, controller version and test minimum in BuildProof. Tests-only jobs require build-only scope.")
	}
	if !jenkinsSourceID.MatchString(w.Revision) {
		return errors.New("Jenkins requires a pinned source revision.")
	}
	if skillPython() == "" {
		return errors.New("Install Python 3 on the Drydock computer for Jenkins verification.")
	}
	if err := w.project.server.checkSkills(); err != nil {
		return err
	}
	lock := prettyFlow(flowMap{"Run": w.Run, "Manifest": jenkinsSkill, "Policy": policy})
	dir := w.project.dir
	path := "runs/" + w.Run + "/skills/jenkins.lock.json"
	current, err := readFlow(dir, path, 64<<10)
	if errors.Is(err, fs.ErrNotExist) && w.ticket == nil {
		if writeFlow(dir, path, lock) != nil || writeFlow(dir, "skills.lock.json", lock) != nil {
			return errors.New("Could not pin the Jenkins skill for this project.")
		}
	} else if err != nil || !bytes.Equal(current, lock) {
		return errors.New("The Jenkins skill or build policy changed. Save a new workflow revision.")
	}
	projectLock, err := readFlow(dir, "skills.lock.json", 64<<10)
	if err != nil || !bytes.Equal(projectLock, lock) {
		return errors.New("Jenkins project skill selection changed. Review the project files.")
	}
	return nil
}

func checkJenkins(ctx context.Context, policy *jenkinsPolicy, revision, artifact string, observed *jenkinsObservation) ([]flowProofCheck, error) {
	invalid := errors.New("The Jenkins checker returned incomplete evidence.")
	// Reject unbounded fields and free-form job output before persisting any
	// value or exposing it in chat.
	if o := observed; o != nil {
		if o.Job != "" && !validJenkinsJob(o.Job) || o.Version != "" && !jenkinsVersion.MatchString(o.Version) || o.Result != "" && !flowIdentifier.MatchString(o.Result) || o.Checkout != "" && !jenkinsSourceID.MatchString(o.Checkout) || o.Artifact != "" && !agentBatchImageID.MatchString(o.Artifact) {
			return nil, invalid
		}
	}
	if !policy.valid() || !jenkinsSourceID.MatchString(revision) || artifact != "" && !agentBatchImageID.MatchString(artifact) {
		return nil, invalid
	}
	data := prettyFlow(flowMap{"policy": policy, "revision": revision, "artifact": artifact, "observed": observed})
	b, err := runSkillPython(ctx, jenkinsAsset("scripts/check.py"), data)
	if err != nil {
		return nil, invalid
	}
	var report struct {
		Schema string
		Checks []flowProofCheck
	}
	ids := []string{"Version", "Job", "Result", "Checkout", "Number", "Passed", "Failed"}
	if !policy.TestsOnly {
		ids = append(ids, "Artifact")
	}
	if json.Unmarshal(b, &report) != nil || report.Schema != jenkinsProofSchema || len(report.Checks) != len(ids) {
		return nil, invalid
	}
	for i, check := range report.Checks {
		if check.ID != ids[i] || check.Status != "unknown" && check.Status != "failed" && check.Status != "passed" {
			return nil, invalid
		}
	}
	return report.Checks, nil
}

func (w *flowWork) verifyJenkins(ctx context.Context, policy *jenkinsPolicy, res flowTaskResult) flowOutcome {
	if err := w.pinJenkins(policy); err != nil {
		return flowUnknown(err.Error())
	}
	checks, err := checkJenkins(ctx, policy, w.Revision, res.Artifact, res.Jenkins)
	if err != nil {
		return flowUnknown("Jenkins proof unavailable. Inspect the original job before retrying.")
	}
	proof := &flowBuildProof{Schema: jenkinsProofSchema, Skill: jenkinsSkill.Version, Run: w.Run, Step: w.step, Attempt: res.Request.Attempt, Plan: res.Plan, Revision: w.Revision, Target: res.Request.Profile, At: res.At, Checks: checks, State: "verified"}
	for _, check := range checks {
		if check.Status == "failed" {
			proof.State = "failed"
			break
		}
		if check.Status == "unknown" {
			proof.State = "unknown"
		}
	}
	result := flowOutcome{state: proof.State, proof: proof}
	if result.state == "verified" {
		if o := res.Jenkins; o == nil || o.Checkout != w.Revision || o.Job != policy.Job || o.Version != policy.Version || o.Number < 1 || o.Result != "SUCCESS" || o.Passed == nil || *o.Passed < policy.MinTests || o.Failed == nil || *o.Failed != 0 || !policy.TestsOnly && (res.Artifact == "" || o.Artifact != res.Artifact) {
			return flowUnknown("Jenkins evidence did not match the selected build.")
		}
		result.detail = fmt.Sprintf("Jenkins %s #%d verified · %d tests passed.", policy.Job, res.Jenkins.Number, *res.Jenkins.Passed)
		if !policy.TestsOnly {
			result.image = res.Artifact
			result.detail += " Artifact " + result.image
		}
	} else {
		for _, check := range checks {
			if check.Status == result.state {
				result.detail = "Jenkins " + check.ID + " evidence missing. Inspect the original build."
				if result.state == "failed" {
					result.detail = fmt.Sprintf("Jenkins %s mismatch. Expected %s, observed %s. Artifact withheld.", check.ID, check.Expected, check.Actual)
				}
				break
			}
		}
	}
	if writeFlow(w.project.dir, "runs/"+w.Run+"/skills/"+w.step+"-"+proof.Attempt+".json", prettyFlow(proof)) != nil {
		return flowUnknown("Could not persist Jenkins evidence. Inspect the original build.")
	}
	return result
}
