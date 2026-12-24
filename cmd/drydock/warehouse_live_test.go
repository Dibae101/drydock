package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Only the seven synthetic solution files are eligible. Never include an inventory,
// dotfiles, build output, Terraform state or a kubeconfig in this upload.
func warehouseSource(t *testing.T) map[string]string {
	t.Helper()
	root := os.Getenv("DRYDOCK_WAREHOUSE_SRC")
	if root == "" {
		root = "../../examples/warehouse/src"
	}
	files := map[string]string{}
	for _, name := range []string{"Warehouse.slnx", "Warehouse.Core/Reservation.cs", "Warehouse.Core/Warehouse.Core.csproj", "Warehouse.Api/Program.cs", "Warehouse.Api/Warehouse.Api.csproj", "Warehouse.Specs/Program.cs", "Warehouse.Specs/Warehouse.Specs.csproj"} {
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		files[name] = string(b)
	}
	return files
}

func TestWarehouseSource(t *testing.T) {
	_, p := workflowFixture(t, nil)
	importWarehouse(t, p)
	got := flowSourceText("Program.cs", `Password = Environment.GetEnvironmentVariable("PGPASSWORD") ?? "forbidden", // confidential
Password = "literal"`)
	if !strings.Contains(got, "PGPASSWORD") || strings.Contains(got, "forbidden") || strings.Contains(got, "confidential") || strings.Contains(got, "literal") {
		t.Fatal("binding must preserve the key alone")
	}
}
func importWarehouse(t *testing.T, p *flowProject) {
	t.Helper()
	z := workflowZIP(t, warehouseSource(t))
	if err := p.importSource(z, "", digestString(string(z)), "warehouse.zip", true); err != nil {
		t.Fatal(err)
	}
	if p.Config.Component != "Warehouse.Api" || p.Config.Build != "dotnet" || p.Config.Port != 8127 || !slices.Contains(p.Required, "PGPASSWORD") {
		t.Fatalf("inference: %q %q %d %v; eligible components %v", p.Config.Component, p.Config.Build, p.Config.Port, p.Required, p.Components)
	}
	t.Logf("%d source files; component %s, %s, port %d; possible inputs %v", len(p.Files), p.Config.Component, p.Config.Build, p.Config.Port, p.Required)
}

func TestLiveWarehousePlan(t *testing.T) {
	if os.Getenv("DRYDOCK_LIVE_WAREHOUSE") != "1" {
		t.Skip("opt-in read-only SSH and Muse check")
	}
	prof, ok, err := loadSSHProfile("server")
	if err != nil || !ok {
		t.Fatal("configure the isolated server profile")
	}
	s, p := workflowFixture(t, museCompletion(fixedClient(150*time.Second)))
	importWarehouse(t, p)
	if err := p.addReference(context.Background(), "runbook.md", []byte("Private validation only. Jenkins builds and runs Warehouse.Specs. Use Terraform for Kubernetes resources, PostgreSQL, Prometheus and Grafana. No external ingress. Rehearse before release. Restore last good if readiness fails."), true); err != nil {
		t.Fatal(err)
	}
	d := flowCall(t, s, flowInput{Action: "target", ID: p.ID, Version: p.Version, Target: "server", Profile: prof.scope("server"), Auth: "key"})
	if d.Target == nil || d.Target.CPU < 1 {
		t.Fatal("missing real SSH check")
	}
	t.Logf("Verified %s, %d CPUs via SSH", d.Target.OS, d.Target.CPU)
	ask := func(msg string, wants ...string) {
		t.Helper()
		d = flowCall(t, s, flowInput{Action: "chat", ID: p.ID, Version: d.Version, Message: msg, Turn: flowID()})
		if len(d.Turns) == 0 || d.Active != "" || d.Review != nil {
			t.Fatal("unexpected operational action or missing turn")
		}
		turn := d.Turns[len(d.Turns)-1]
		if turn.Status != "answered" || turn.Metrics == nil {
			t.Fatalf("live reply failed: %s %s", turn.Status, turn.Reply)
		}
		t.Logf("Muse %dms (%d/%d sections) %q", turn.Metrics.ElapsedMS, turn.Included, turn.Eligible, turn.Reply)
		for _, want := range wants {
			if !strings.Contains(strings.ToLower(turn.Reply), strings.ToLower(want)) {
				t.Errorf("missing %q", want)
			}
		}
	}
	ask("Use Jenkins. Read Program.cs and runbook.md. Give a concise private deployment plan only. Cite the exact app port, readiness path, metrics path, required database password variable name and all the tools from the runbook. No execution or credential values.", "8127", "/ready", "/metrics", "PGPASSWORD", "PostgreSQL", "Jenkins", "Kubernetes", "Terraform", "Prometheus", "Grafana")
	ask("From the source code, what HTTP status does readiness return for a rejected candidate and what should happen per the runbook? Give the exact fault flag name. Do not execute anything.", "503", "REJECT_CANDIDATE")
}

// Replay only the sanitized historical receipt. No credentials, inventory, SSH
// session, Terraform state or CI logs are needed to explain the result.
func TestLiveWarehouseReceipt(t *testing.T) {
	if os.Getenv("DRYDOCK_LIVE_RECEIPT") != "1" {
		t.Skip("opt-in Muse check against the recorded warehouse run")
	}
	s, p := workflowFixture(t, museCompletion(fixedClient(150*time.Second)))
	importWarehouse(t, p)
	b, err := os.ReadFile("../../examples/warehouse/receipt.md")
	if err != nil {
		t.Fatal(err)
	}
	if err = p.addReference(context.Background(), "receipt.md", b, true); err != nil {
		t.Fatal(err)
	}
	d := flowCall(t, s, flowInput{Action: "chat", ID: p.ID, Version: p.Version, Turn: flowID(),
		Message: "Using only receipt.md, summarize the historical run in three sentences. Include the exact fault HTTP code, recovery tool, final stock number, whether the app is still running, and the number of resources removed. Cite the file. Do not execute anything."})
	if len(d.Turns) != 1 || d.Active != "" || d.Review != nil {
		t.Fatal("expected one read-only turn")
	}
	turn := d.Turns[0]
	if turn.Status != "answered" || turn.Metrics == nil {
		t.Fatalf("no live reply: %s", turn.Status)
	}
	t.Logf("Muse %dms (%d/%d sections) %q", turn.Metrics.ElapsedMS, turn.Included, turn.Eligible, turn.Reply)
	for _, want := range []string{"receipt.md", "503", "terraform", "96", "16"} {
		if !strings.Contains(strings.ToLower(turn.Reply), want) {
			t.Errorf("missing %q", want)
		}
	}
}
