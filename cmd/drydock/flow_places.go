package main

import (
	"errors"
	"maps"
	"slices"
)

// flowPlace keeps one environment of a project: where it runs, what is
// released there, and the few settings that belong to it. Staging and
// production can use the same server or different ones.
type flowPlace struct {
	Environment    string
	Release        *flowRelease
	Target         *targetCheck
	Domain, Expose string            `json:",omitempty"`
	HostPort       int               `json:",omitempty"`
	Env            map[string]string `json:",omitempty"`
	SecretNames    []string          `json:",omitempty"`
	// Settings identifies the exact configuration that was released.
	Settings string `json:",omitempty"`
}

func (d *flowData) findPlace(env, target string) *flowPlace {
	for i := range d.Places {
		if v := &d.Places[i]; v.Environment == env && (target == "" || v.Release.Target == target) {
			return v
		}
	}
	return nil
}
func flowSettings(c flowConfig) string {
	c.Goal, c.Objective = "", ""
	return digestString(string(prettyFlow(c)))
}

// keepPlace mirrors the selected environment. It runs on every save, so a
// release, rollback or removal can't be forgotten when the user switches.
func (d *flowData) keepPlace() {
	env, target := d.Config.Environment, flowProfileName(d.Target)
	if target == "" {
		return
	}
	if d.Release == nil {
		d.Places = slices.DeleteFunc(d.Places, func(v flowPlace) bool { return v.Environment == env && v.Release.Target == target })
		return
	}
	if d.Release.Environment != env || d.Release.Target != target {
		return
	}
	rel := *d.Release
	v := d.findPlace(env, target)
	if v == nil {
		d.Places = append(d.Places, flowPlace{Environment: env})
		v = &d.Places[len(d.Places)-1]
	}
	if v.Release == nil || v.Release.Run != rel.Run {
		// Settings count as released only with the release they went out with.
		v.Settings = flowSettings(d.Config)
		v.Domain, v.Expose, v.HostPort, v.Env = d.Config.Domain, d.Config.Expose, d.Config.HostPort, maps.Clone(d.Config.Env)
	}
	v.Release, v.Target, v.SecretNames = &rel, d.Target, slices.Clone(d.SecretNames)
}

// followPlace makes the release shown match the environment and machine that
// the project now points at.
func (d *flowData) followPlace(oldEnv string) {
	v := d.findPlace(d.Config.Environment, flowProfileName(d.Target))
	d.Release = nil
	if v != nil {
		rel := *v.Release
		d.Release = &rel
	}
	if oldEnv != d.Config.Environment {
		// Every environment has its own values, even when the names match.
		d.SecretNames = nil
		if v != nil {
			d.SecretNames = slices.Clone(v.SecretNames)
		}
	}
}

// useEnvironment switches to a released environment, or starts a new one that
// shares the project's code and build settings.
func (p *flowProject) useEnvironment(in flowInput) error {
	if in.Version != p.Version {
		return errChanged
	}
	if p.Active != "" {
		return errFlowBusy
	}
	if !p.Config.managed() {
		return errors.New("Choose a server first.")
	}
	if !flowEnv.MatchString(in.Kind) {
		return errors.New("Use lowercase letters, numbers and dashes, for example staging or production.")
	}
	if in.Kind == p.Config.Environment && in.Profile == "" {
		return nil
	}
	c, target := p.Config, p.Target
	c.Environment = in.Kind
	v := p.findPlace(in.Kind, flowProfileName(p.Target))
	if v == nil || in.Profile != "" {
		v = p.findPlace(in.Kind, in.Profile)
	}
	if v != nil {
		c.Domain, c.Expose, c.HostPort, c.Env = v.Domain, v.Expose, v.HostPort, maps.Clone(v.Env)
		p.Target = v.Target
	} else {
		c.Domain, c.HostPort = "", 0
	}
	if err := p.configure(c, "environment"); err != nil {
		p.Target = target
		return err
	}
	if v = p.findPlace(in.Kind, flowProfileName(p.Target)); v != nil && v.Release.Revision == p.Revision && v.Settings == flowSettings(p.Config) {
		p.Image = v.Release.Image
		for i := range p.Steps {
			if p.Steps[i].State == "planned" {
				p.Steps[i].State, p.Steps[i].Detail = "verified", "Finished "+v.Release.At.Local().Format("2 Jan, 15:04")
			}
		}
		if p.Status == "planning" {
			p.Status = "complete"
		}
		return p.save()
	}
	return nil
}
