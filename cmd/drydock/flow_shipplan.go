package main

import (
	"errors"
	"fmt"
	"strings"
)

// approves applies the user's standing choice. Installing software on a server
// and every production release always wait for a person.
func (p *flowProject) approves(step string) bool {
	if !p.Config.managed() {
		return false
	}
	switch step {
	case "build", "rehearsal", "plan":
		return p.Autopilot != ""
	case "release", "logs", "monitor":
		return p.Autopilot == "release" && !flowProduction(p.Config.Environment)
	}
	return false
}
func (p *flowProject) setAutopilot(in flowInput) error {
	switch in.Kind {
	case "":
		p.event("notice", "", "", "Every step now waits for your approval.")
	case "rehearse":
		p.event("notice", "", "", "Builds and rehearsals now run without asking. Releases still wait for you.")
	case "release":
		p.event("notice", "", "", "Builds, rehearsals and releases to "+p.Config.Environment+" now run without asking. Production releases always wait for you.")
	default:
		return errChanged
	}
	p.Autopilot = in.Kind
	return p.save()
}

func (p *flowProject) deriveRecipe() {
	p.Recipe, p.RecipeError = nil, ""
	if !p.Config.managed() || p.Snapshot == "" {
		return
	}
	if p.App == "" {
		p.App = shipAppName(p.Name, p.ID)
	}
	derive := deriveRecipe
	if p.Config.clouds() {
		derive = deriveCloud
	}
	recipe, err := derive(p.sourceTexts(), p.Files, p.Config)
	if err != nil {
		p.RecipeError = err.Error()
		return
	}
	recipe.applyBuildEnv(p.Config.Env)
	p.Recipe = &recipe
}

// Browser bundles read their settings at build time. Declare only names that
// frameworks publish to the browser anyway.
func (r *flowRecipe) applyBuildEnv(env map[string]string) {
	if r.Origin != "generated" {
		return
	}
	var lines string
	for _, k := range sortedKeys(env) {
		if shipBuildEnv.MatchString(k) {
			lines += "ARG " + k + "\nENV " + k + "=$" + k + "\n"
		}
	}
	if lines != "" {
		r.Dockerfile = strings.Replace(r.Dockerfile, "\nWORKDIR /app\n", "\nWORKDIR /app\n"+lines, 1)
	}
}

func (p *flowProject) shipSteps(add func(id, name, tool, detail string, done bool)) {
	r := p.Recipe
	detail := "Build the pinned source inside Docker"
	kind := p.Config.Kind
	if r != nil {
		kind = r.Kind
		detail = map[string]string{"repository": "Use the repository's Dockerfile", "generated": "Build with a generated " + p.Config.Build + " recipe", "custom": "Build with this workflow's Dockerfile"}[r.Origin]
	} else if p.RecipeError != "" {
		detail = p.RecipeError
	}
	add("build", "Build", "docker", detail, false)
	if p.Config.Goal == "build" || kind == "artifact" {
		return
	}
	add("rehearsal", "Rehearsal", "docker", "Start a temporary copy and check it", false)
	if p.Config.Goal == "rehearse" {
		return
	}
	add("release", "Release to "+p.Config.Environment, "docker", "Switch versions, check health and restore on failure", false)
	if kind == "job" {
		return
	}
	if p.Config.Monitor {
		add("monitor", "Monitoring and alerts", "prometheus", "Check the app every minute from the server", false)
	}
	if p.Config.Logs {
		add("logs", "Logs", "grafana", "Confirm that the app writes readable logs", false)
	}
}

func (p *flowProject) cloudSteps(add func(id, name, tool, detail string, done bool)) {
	detail := "Install dependencies and package the app on this computer"
	if p.RecipeError != "" {
		detail = p.RecipeError
	}
	add("build", "Package", "aws", detail, false)
	if p.Config.Goal == "build" {
		return
	}
	add("plan", "Preview changes", "cloudformation", "Ask AWS to list every resource this would add, change or remove", false)
	if p.Config.Goal == "rehearse" {
		return
	}
	add("release", "Release to "+p.Config.Environment, "cloudformation", "Apply the previewed changes. AWS undoes them if one fails", false)
}
func (p *flowProject) renderCloud(files map[string][]byte, base string) {
	if p.Target != nil {
		files[base+"aws/deployer-policy.json"] = prettyFlow(p.deployerPolicy())
	}
	r := p.Recipe
	if r == nil || r.Cloud == nil {
		return
	}
	if text := p.cloudTemplate(); text != "" {
		files[base+"aws/template.yaml"] = []byte(text)
	}
	about := flowMap{"stack": p.shipName(), "type": r.Kind, "source": p.Revision, "secret": p.cloudSecretID(), "onFailure": "cloudformation-rollback"}
	if r.Cloud.Path != "" {
		about["template"] = r.Cloud.Path
	}
	if r.Cloud.Start != "" {
		about["start"] = r.Cloud.Start
	}
	if len(p.Config.Env) > 0 {
		about["environment"] = p.Config.Env
	}
	files[base+"aws/service.json"] = prettyFlow(about)
}

func (p *flowProject) renderShip(files map[string][]byte, base string) {
	c := p.Config
	if p.statusOf("host") != "" {
		files[base+"hosts/site.json"] = prettyFlow(flowPlaybook(c))
	}
	r := p.Recipe
	if r == nil {
		return
	}
	if r.Dockerfile != "" {
		files[base+"container/Dockerfile"] = []byte(r.Dockerfile)
	}
	for name, text := range r.Files {
		files[base+"container/"+name] = []byte(text)
	}
	service := flowMap{"name": p.shipName(), "type": r.Kind, "dockerfile": r.Origin, "context": r.Context, "source": p.Revision}
	if r.Dockerfile == "" {
		service["file"] = r.File
	}
	if r.Kind == "artifact" {
		service["output"] = firstOf(r.Output, "dist")
	} else {
		service["restart"] = "unless-stopped"
		service["logs"] = "json-file, 5 × 10 MB"
		service["onFailure"] = "restore-and-verify"
	}
	if r.Port > 0 {
		service["port"] = r.Port
		service["health"] = firstOf(r.Health, "/ (any response below 500)")
		service["access"] = firstOf(c.Expose, "private")
	}
	if c.HostPort > 0 {
		service["serverPort"] = c.HostPort
	}
	if c.Domain != "" {
		service["domain"] = c.Domain
	}
	if len(c.Services) > 0 {
		service["services"] = c.Services
	}
	if len(r.Migrate) > 0 {
		service["migrate"] = r.Migrate
	}
	if len(r.Volumes) > 0 {
		service["volumes"] = r.Volumes
	}
	if len(c.Env) > 0 {
		service["environment"] = c.Env
	}
	files[base+"container/service.json"] = prettyFlow(service)
}

// A failed step needs a fresh revision. This keeps every setting and starts a
// new run, so earlier evidence stays with the attempt it belongs to.
func (p *flowProject) rerun(in flowInput) error {
	if in.Version != p.Version || p.Config.Warehouse {
		return errChanged
	}
	if p.Active != "" {
		return errFlowBusy
	}
	if p.Status == "paused" || p.Status == "stopped" {
		p.Status = "planning"
	}
	return p.configure(p.Config, "restore")
}

// Carry the exact released image to the next environment. Nothing is rebuilt.
func (p *flowProject) promote(in flowInput) error {
	if in.Version != p.Version {
		return errChanged
	}
	if p.Active != "" {
		return errFlowBusy
	}
	rel := p.Release
	if rel == nil || !p.Config.ships() || rel.Image != p.Image || rel.Revision != p.Revision || rel.Target != flowProfileName(p.Target) || p.statusOf("release") != "verified" {
		return errors.New("Release this version successfully before promoting it.")
	}
	if !flowEnv.MatchString(in.Kind) || in.Kind == p.Config.Environment {
		return errors.New("Choose a different environment, for example production.")
	}
	image := p.Image
	c := p.Config
	c.Environment, c.HostPort, c.Domain = in.Kind, 0, ""
	from := p.Config.Environment
	if err := p.configure(c, "promote"); err != nil {
		return err
	}
	p.Image = image
	p.step("build", "verified", fmt.Sprintf("Uses the image already released to %s · %s", from, image[:19]))
	return p.save()
}
