package main

import (
	"fmt"
	"strings"
	"time"
)

// flowAsk is the single thing Drydock is waiting for. The interface shows it
// as one card and the model receives the same facts, so they never disagree.
type flowAsk struct {
	Kind, Title, Text string
	Items             []string `json:",omitempty"`
}

func (p *flowProject) yourTurn() *flowAsk {
	if p.Active != "" || p.Config.Warehouse {
		return nil
	}
	if p.Status == "paused" || p.Status == "stopped" {
		return &flowAsk{Kind: "resume", Title: "The workflow is on hold", Text: "Press Resume when you want to continue."}
	}
	if c := p.proposedScript(); c != nil {
		if _, err := p.scriptWhere(c); err != nil {
			return &flowAsk{Kind: "target", Title: "Where should this run?", Text: "Connect a Linux server over SSH, or use this computer. Then you can run: " + c.Title}
		}
		return &flowAsk{Kind: "script", Title: c.Title, Text: c.Why}
	}
	if p.Snapshot == "" && p.Config.Goal != "setup" {
		if len(p.Scripts) > 0 {
			return nil // Work on a server does not need a project.
		}
		if p.Target != nil {
			return &flowAsk{Kind: "source", Title: "What should we do here?", Text: "Ask for anything on this server. To deploy an app, paste a Git link in chat, or add your code."}
		}
		return &flowAsk{Kind: "source", Title: "Where is your code?", Text: "Paste a Git link in chat, or add a ZIP or a folder from this computer."}
	}
	if p.Target == nil && p.Config.Goal != "analyze" {
		return &flowAsk{Kind: "target", Title: "Where should it run?", Text: "Connect a Linux server over SSH, or use this computer."}
	}
	if p.Review != nil {
		if !p.Review.Expires.After(time.Now()) {
			return &flowAsk{Kind: "expired", Title: p.Review.Title, Text: "This review expired. Refresh it to get a current one."}
		}
		return &flowAsk{Kind: "approve", Title: p.Review.Title, Text: "Read what will change, then approve it."}
	}
	if len(p.Turns) > 0 {
		if t := p.Turns[len(p.Turns)-1]; t.Draft != nil && t.Version == p.Version {
			return &flowAsk{Kind: "suggestion", Title: "Review the suggested change", Text: "Accept it to update the plan, or keep your settings."}
		}
	}
	if p.RecipeError != "" && p.Config.managed() {
		if len(p.Components) > 1 && p.Config.Component == "" {
			return &flowAsk{Kind: "component", Title: "Which app should I deploy?", Text: "This repository has several.", Items: p.Components}
		}
		return &flowAsk{Kind: "recipe", Title: "I need to know how to build this", Text: p.RecipeError}
	}
	if needs := p.openNeeds(); len(needs) > 0 && p.Config.managed() && p.Config.Goal != "build" {
		ask := &flowAsk{Kind: "settings", Title: "Your app needs a few settings", Text: "Its code reads these and has no default for them. Enter them in the private form. They go straight to your server and never to the model."}
		if p.Config.clouds() {
			ask.Text = strings.Replace(ask.Text, "your server", "your AWS account", 1)
		}
		for _, n := range needs {
			ask.Items = append(ask.Items, n.Name)
		}
		return ask
	}
	switch p.Status {
	case "complete":
		if p.Release != nil {
			return nil
		}
	case "blocked", "failed", "unknown", "restored":
		for _, s := range p.Steps {
			if s.State == p.Status {
				return &flowAsk{Kind: p.Status, Title: s.Title + map[string]string{"blocked": " needs attention", "failed": " did not work", "unknown": " has no confirmed result", "restored": " was undone"}[p.Status], Text: s.Detail}
			}
		}
	case "planning", "verified":
		return &flowAsk{Kind: "start", Title: "Ready to continue", Text: "Press Continue. I'll check the next step and show you what will change before anything runs."}
	}
	return nil
}

const shipPrompt = " Drydock deploys this project itself with Docker on the selected machine: it builds an image from the project, starts a temporary copy to test it, then releases it and restores the old version if the new one fails its check. No other tool, builder or registration is needed. delivery describes the plan. If lastFailure is present, read its log, say in plain words what went wrong, and suggest the smallest fix that Drydock can apply: a corrected Dockerfile, a setting, a service or a plain environment value. If the application's own code must change, name the file and the change. If a value is missing, name it."

const cloudPrompt = " This project deploys to the user's own AWS account with CloudFormation: Drydock packages the code, asks AWS for a change preview, and applies it after approval. AWS undoes a failed change. A template in the repository is used as it is. Without one Drydock generates a Lambda function with its own least-privilege role, log and URL. Docker, Dockerfile, HostPort, Services and Volumes do not apply. If the app needs more, such as a queue, table, schedule, API or static hosting, or if there is no template that fits, suggest a complete Template. Use least-privilege IAM, no wildcard actions, encryption, private access by default, log retention and an Outputs Url. Point function code at the existing source folders with relative paths and the matching runtime. Use a parameter with NoEcho and no default for every secret. If lastFailure mentions a missing permission, name the exact action and say an administrator must add it."

// Everything here is safe to share: names, never values. Log text passed the
// same filter that protects the chat.
func (p *flowProject) shipContext(data map[string]any) {
	d := flowMap{"environment": p.Config.Environment, "savedSecretNames": p.SecretNames}
	if r := p.Recipe; r != nil {
		d["type"], d["dockerfile"], d["port"], d["health"] = r.Kind, r.Origin, r.Port, r.Health
		if r.Cloud != nil {
			delete(d, "dockerfile")
			d["template"], d["runtime"], d["handler"] = firstOf(r.Cloud.Path, r.Origin), r.Cloud.Runtime, r.Cloud.Handler
			if p.SourceShare && r.Cloud.Path == "" {
				d["currentTemplate"] = flowClip(p.cloudTemplate(), 9000)
			}
		}
		d["migrations"], d["dataFolders"], d["notes"], d["services"] = r.Migrate, r.Volumes, r.Notes, p.Config.Services
		if p.SourceShare && r.Dockerfile != "" && p.Failure != nil {
			d["currentDockerfile"] = r.Dockerfile
		}
		if needs := p.openNeeds(); len(needs) > 0 {
			d["missingSettings"] = needs
		}
	}
	if p.RecipeError != "" {
		d["problem"] = p.RecipeError
	}
	if rel := p.Release; rel != nil {
		d["running"] = flowMap{"environment": rel.Environment, "type": rel.Kind, "since": rel.At, "address": map[bool]string{true: "public", false: "private"}[strings.HasPrefix(rel.Address, "http")], "monitored": rel.Watch, "canRollBack": rel.Previous != ""}
	}
	data["delivery"] = d
	if f := p.Failure; f != nil && f.Version == p.Version {
		failure := flowMap{"step": f.Step, "at": f.At}
		if p.SourceShare {
			failure["log"] = f.Log
		} else {
			failure["log"] = "Not shared, because this project's text is private."
		}
		data["lastFailure"] = failure
	}
}

func failureQuestion(step string) string {
	return fmt.Sprintf("The %s step just failed. Tell me in one or two plain sentences what went wrong, then what to do next. If you can fix it from here, add the change.", step)
}
