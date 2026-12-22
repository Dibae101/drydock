package main

import (
	"strings"
	"testing"
)

func TestManualSSHLaunchKeepsVerifiedDestinationAndHostKeyPolicy(t *testing.T) {
	p := sshProfile{Host: "fixture.example", User: "deploy", Port: 2222, Trust: "/tmp/fixture-known-hosts", Agent: true}
	scope := p.scope("server")
	launch, err := manualSSHLaunch(p, "server", scope, "agent")
	if err != nil || launch.Label != "deploy@fixture.example:2222" || !launch.Agent {
		t.Fatalf("verified profile not accepted: %+v %v", launch, err)
	}
	cmd := strings.Join(launch.Args, " ")
	for _, want := range []string{"-tt -e none", "StrictHostKeyChecking=yes", "ClearAllForwardings=yes", "ForwardAgent=no", "-p 2222 -l deploy -- fixture.example"} {
		if !strings.Contains(cmd, want) {
			t.Fatalf("missing %q", want)
		}
	}
	if launch.Args[len(launch.Args)-1] != "fixture.example" {
		t.Fatal("unexpected inline remote command")
	}
	changed := p
	changed.Host = "other.example"
	if _, err := manualSSHLaunch(changed, "server", scope, "agent"); err == nil {
		t.Fatal("changed profile was accepted")
	}
	if _, err := manualSSHLaunch(p, "server", scope, "key"); err == nil {
		t.Fatal("changed mode was accepted")
	}
}
