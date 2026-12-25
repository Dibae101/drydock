package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"
)

type ansibleExecution struct {
	bin, identity string
	route         executionRoute
}

var errExecutionUnknown = errors.New("Ansible did not confirm the result. Inspect the target and the skill's verification steps before retrying.")

func resolveAnsibleExecution() (*ansibleExecution, error) {
	bin := flowAnsible()
	if bin == "" {
		return nil, errors.New("Install ansible-playbook on the computer running Drydock before using an execution skill.")
	}
	b, err := os.ReadFile(bin)
	if err != nil {
		return nil, errors.New("Cannot read the Ansible executable. Check the local installation.")
	}
	return &ansibleExecution{bin: bin, identity: digestString(bin + "\x00" + string(b))}, nil
}

// The skill must explicitly observe health. An interrupted, skipped or
// unreachable play must never be taken as evidence for success or rollback.
func (op executionOp) playbook(req flowTaskRequest) []byte {
	// A skipped verification cannot reuse an optimistic value from Apply.
	reset := []flowMap{{"ansible.builtin.set_fact": flowMap{"drydock_healthy": nil, "drydock_restored": false}}}
	tasks := slices.Concat(op.Apply, reset, op.Verify)
	checks := []string{"drydock_healthy is boolean"}
	if req.Image != "" {
		checks = append(checks, "drydock_artifact == drydock_image")
	}
	tasks = append(tasks, flowMap{"ansible.builtin.assert": flowMap{"that": checks}})
	if len(op.Rollback) > 0 {
		recovery := slices.Concat(op.Rollback, []flowMap{{"ansible.builtin.set_fact": flowMap{"drydock_restored": false}}}, op.VerifyRollback)
		recovery = append(recovery, flowMap{"ansible.builtin.assert": flowMap{"that": []string{"drydock_restored is boolean", "drydock_restored"}}})
		tasks = append(tasks, flowMap{"when": "not drydock_healthy", "block": recovery})
	}
	tasks = append(tasks, flowMap{
		"name":        "Return bounded execution evidence",
		"delegate_to": "localhost",
		"ansible.builtin.copy": flowMap{
			"dest":    "{{ playbook_dir }}/receipt.json",
			"mode":    "0600",
			"content": "{{ {'healthy': drydock_healthy, 'restored': drydock_restored | default(false), 'artifact': drydock_artifact | default('')} | to_json }}",
		},
	})
	vars := flowMap{"drydock_image": req.Image, "drydock_revision": req.Revision, "drydock_environment": req.Environment, "drydock_run": req.Run, "drydock_project": req.Project, "drydock_step": req.Step}
	if op.Source {
		// Source directories can have arbitrary names. Don't interpolate their
		// contents or paths into Ansible's templating language.
		if flowJob.MatchString(req.Component) {
			vars["drydock_component"] = req.Component
		}
		vars["drydock_source"] = "{{ playbook_dir }}/source"
	}
	return prettyFlow([]flowMap{{"hosts": "managed", "gather_facts": false, "vars": vars, "tasks": tasks}})
}

func (w *flowWork) stageExecutionSource(dir string) error {
	for _, f := range w.Files {
		if f.Excluded {
			continue
		}
		b, err := readFlow(w.project.dir, "source/"+w.Snapshot+"/tree/"+w.SourcePrefix+f.Path, maxExpandedProject)
		if err != nil || digestString(string(b)) != f.Hash || !eligibleFlow(f.Path, b) || writeFlow(dir, "source/"+f.Path, b) != nil {
			return errChanged
		}
	}
	return nil
}

func (a *ansibleExecution) execute(ctx context.Context, w *flowWork, req flowTaskRequest, binding string) (flowTaskResult, error) {
	op, info := a.route.op, a.route.info
	site := op.playbook(req)
	plan := digestString(binding + string(site))
	r := flowTaskResult{Request: req, Plan: plan}
	var profile sshProfile
	if w.Target.Target != "local" {
		var err error
		profile, err = flowProfile(w.Target)
		if err != nil {
			return r, errors.New("Reconnect the approved SSH profile.")
		}
	}
	if w.ticket == nil {
		r.State = "preview"
		r.At = time.Now().UTC()
		r.Summary = fmt.Sprintf("Ansible · %s v%s · %s\n%s\nThis skill runs with your local account and can change the selected target.", info.Tool, info.Version, info.SHA256[:12], op.Summary)
		if op.Source {
			r.Summary += "\nIncludes a copy of eligible source files."
		}
		if len(op.Rollback) > 0 {
			r.Summary += "\nIncludes automatic rollback and recovery checks on explicit unhealthy status."
		}
		if op.DashboardPort != 0 {
			r.Summary += fmt.Sprintf("\nOffers a read-only dashboard on port %d after verification.", op.DashboardPort)
		}
		return r, nil
	}
	if plan != w.ticket.token {
		return r, errChanged
	}
	dir, err := os.MkdirTemp("", "drydock-execution-")
	if err != nil {
		return r, errors.New("Could not prepare a private execution folder.")
	}
	defer os.RemoveAll(dir)
	if w.Target.Target == "local" {
		err = writeFlow(dir, "inventory.yml", prettyFlow(flowMap{"all": flowMap{"hosts": flowMap{"managed": flowMap{"ansible_connection": "local", "ansible_python_interpreter": "{{ ansible_playbook_python }}"}}}}))
	} else {
		err = stageInventory(dir, "managed", profile)
	}
	if err != nil || writeFlow(dir, "ansible.cfg", []byte("[defaults]\nretry_files_enabled = False\n")) != nil || writeFlow(dir, "site.json", site) != nil {
		return r, errors.New("Could not stage approved Ansible inputs. Check the target profile.")
	}
	if op.Source && w.stageExecutionSource(dir) != nil {
		return r, errors.New("Cannot stage the pinned source. Refresh the project and review again.")
	}
	cmd := exec.CommandContext(ctx, a.bin, "-i", "inventory.yml", "site.json")
	cmd.Dir = dir
	cmd.Env = append(ansibleEnv(dir, a.bin), "ANSIBLE_CONFIG="+filepath.Join(dir, "ansible.cfg"))
	if profile.Agent {
		cmd.Env = append(cmd.Env, "SSH_AUTH_SOCK="+os.Getenv("SSH_AUTH_SOCK"))
	}
	w.log("command", req.Task.Tool, "ansible-playbook -i inventory.yml site.json")
	w.log("running", req.Task.Tool, op.Action+" · Running the approved Ansible tasks and health check.")
	if cmd.Start() != nil {
		return r, errors.New("Could not start Ansible. Check the local installation.")
	}
	if cmd.Wait() != nil {
		return r, errExecutionUnknown
	}
	b, err := readFlow(dir, "receipt.json", 1024)
	var result struct {
		Healthy, Restored *bool
		Artifact          string
	}
	if err != nil || json.Unmarshal(b, &result) != nil || result.Healthy == nil || result.Restored == nil {
		return r, errExecutionUnknown
	}
	r.At = time.Now().UTC()
	r.Restored = *result.Restored
	r.Healthy = *result.Healthy || r.Restored
	switch {
	case r.Restored:
		if *result.Healthy || len(op.Rollback) == 0 {
			return r, errExecutionUnknown
		}
		r.State = "restored"
	case r.Healthy:
		if req.Task.Stage == "build" && !agentBatchImageID.MatchString(result.Artifact) || req.Task.Stage != "build" && result.Artifact != req.Image {
			return r, errExecutionUnknown
		}
		r.State = "verified"
		r.ChecksPassed = 1
		r.Artifact = result.Artifact
	default:
		if len(op.Rollback) > 0 {
			return r, errExecutionUnknown
		}
		r.State = "failed"
	}
	if writeFlow(w.project.dir, "runs/"+w.Run+"/skills/"+w.step+".receipt.json", prettyFlow(flowMap{"Skill": info.SHA256, "Result": r})) != nil {
		return r, errExecutionUnknown
	}
	return r, nil
}
