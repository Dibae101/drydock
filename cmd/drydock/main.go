package main

import (
	"encoding/json"
	"fmt"
	"os"

	"drydock/internal/inventory"
	"drydock/internal/parcel"
	"drydock/internal/workflow"
)

type demoResult struct {
	Mode   string         `json:"mode"`
	Stages []workflow.Run `json:"stages"`
}

func fixtureResult() (demoResult, error) {
	fixture, err := parcel.Load("broken")
	if err != nil {
		return demoResult{}, err
	}
	initial, err := workflow.New(fixture).Check()
	if err != nil {
		return demoResult{}, err
	}
	if initial.Stage != workflow.Failed {
		return demoResult{}, fmt.Errorf("broken fixture must fail")
	}
	proposed, err := initial.ProposeDatabaseHost(fixture.Database)
	if err != nil {
		return demoResult{}, err
	}
	result, err := proposed.Check()
	if err != nil {
		return demoResult{}, err
	}
	if result.Stage != workflow.Verified {
		return demoResult{}, fmt.Errorf("corrected fixture failed independent check")
	}
	return demoResult{"offline-static-fixture", []workflow.Run{initial, proposed, result}}, nil
}
func demo() error {
	out, err := fixtureResult()
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}
func main() {
	if len(os.Args) == 2 && os.Args[1] == "logs" {
		if err := logServer(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "inspect" {
		result, err := inventory.Inspect(os.Args[2])
		if err == nil {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			err = enc.Encode(result)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) >= 2 && os.Args[1] == "manual-ssh-launch" {
		if err := writeManualSSHLaunch(os.Args[2:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) >= 2 && os.Args[1] == "ssh-profile" {
		if err := configureSSHProfile(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) != 2 || os.Args[1] != "demo" && os.Args[1] != "serve" {
		fmt.Fprintln(os.Stderr, "usage: drydock demo | serve | inspect DIRECTORY | ssh-profile -help")
		os.Exit(2)
	}
	run := demo
	if os.Args[1] == "serve" {
		run = serve
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
