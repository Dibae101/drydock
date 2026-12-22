package servicerelease

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSystemdSupervisorRejectsForeignAndChangedInvocations(t *testing.T) {
	p := Plan{Service: "fixture", Previous: "sha256:" + strings.Repeat("a", 64), Candidate: "sha256:" + strings.Repeat("b", 64), Attempt: strings.Repeat("c", 24)}
	for _, scenario := range []string{"owned", "foreign-unit", "already-running", "changed-invocation", "uncertain-start"} {
		t.Run(scenario, func(t *testing.T) {
			starts, stops := 0, 0
			active, pid, invocation := "inactive", "0", ""
			unit := "drydock-try-" + p.Attempt + ".service"
			if scenario == "already-running" {
				active, pid, invocation = "active", "567", strings.Repeat("1", 32)
			}
			read := func() string {
				fragment := filepath.Join(fixedUnitDir, unit)
				if scenario == "foreign-unit" {
					fragment = "/run/user/1000/systemd/user/not-vetted.service"
				}
				return fmt.Sprintf("LoadState=loaded\nActiveState=%s\nInvocationID=%s\nMainPID=%s\nFragmentPath=%s\nNeedDaemonReload=no\n", active, invocation, pid, fragment)
			}
			manager := func(_ context.Context, args []string) (string, error) {
				if len(args) < 3 || args[0] != "--user" || args[len(args)-1] != unit {
					t.Fatal("incorrect manager scope")
				}
				switch args[1] {
				case "show":
					return read(), nil
				case "start":
					starts++
					active, pid, invocation = "active", "321", strings.Repeat("2", 32)
					if scenario == "uncertain-start" {
						return "", fmt.Errorf("lost connection")
					}
				case "stop":
					stops++
					active, pid, invocation = "inactive", "0", ""
				default:
					t.Fatal("unexpected manager command")
				}
				return "", nil
			}
			s, err := NewSystemdSupervisor(p, t.TempDir(), manager)
			if err != nil {
				t.Fatal(err)
			}
			// No test socket is planted: Start must fail without ever claiming a healthy service.
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			if _, err = s.Start(ctx, p); err == nil {
				t.Fatal("claimed readiness without a socket")
			}
			if scenario == "foreign-unit" || scenario == "already-running" {
				if starts != 0 {
					t.Fatal("started an unowned unit")
				}
				return
			}
			if starts != 1 {
				t.Fatal("candidate did not reach the manager")
			}
			if scenario == "changed-invocation" {
				invocation = strings.Repeat("3", 32)
			}
			err = s.Stop(context.Background(), p)
			if scenario == "owned" {
				if err != nil || stops != 1 {
					t.Fatalf("owned cleanup: %d %v", stops, err)
				}
			} else if err == nil || stops != 0 {
				t.Fatal("stopped an unproven invocation")
			}
		})
	}
}
