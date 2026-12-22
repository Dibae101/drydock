package main

import (
	"encoding/json"
	"errors"
	"io"
)

type manualSSHSession struct {
	Label string   `json:"label"`
	Args  []string `json:"args"`
	Agent bool     `json:"agent"`
}

func manualSSHLaunch(p sshProfile, target, scope, auth string) (manualSSHSession, error) {
	if !isSSHTarget(target) || !profileScopePattern.MatchString(scope) ||
		p.validate() != nil || !terminalProfileMatches(p, target, scope, auth) {
		return manualSSHSession{}, errors.New("verify the saved SSH profile again before opening the shell")
	}
	// Reuse the same host-key and public-key policy used by readiness checks.
	// No remote command is appended: the person gets the server's normal shell.
	args := append([]string{"-tt", "-e", "none"}, p.args()...)
	return manualSSHSession{Label: p.User + "@" + p.label(), Args: args, Agent: p.Agent}, nil
}

func writeManualSSHLaunch(args []string, w io.Writer) error {
	if len(args) != 3 || !isSSHTarget(args[0]) {
		return errors.New("choose a verified saved SSH profile")
	}
	p, found, err := loadSSHProfile(args[0])
	if err != nil || !found {
		return errors.New("saved SSH profile is unavailable")
	}
	launch, err := manualSSHLaunch(p, args[0], args[1], args[2])
	if err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(launch)
}
