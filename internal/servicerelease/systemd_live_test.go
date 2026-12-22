//go:build linux

package servicerelease

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSystemdSupervisorLive(t *testing.T) {
	dir, attempt := os.Getenv("DRYDOCK_SYSTEMD_TEST_DIR"), os.Getenv("DRYDOCK_SYSTEMD_TEST_ATTEMPT")
	if dir == "" || attempt == "" {
		t.Skip("operator-installed disposable unit required")
	}
	p := Plan{Service: "fixture", Previous: "sha256:" + strings.Repeat("a", 64), Candidate: "sha256:" + strings.Repeat("b", 64), Attempt: attempt}
	s, err := NewSystemdSupervisor(p, dir, func(ctx context.Context, args []string) (string, error) {
		out, err := exec.CommandContext(ctx, "/usr/bin/systemctl", args...).CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("systemctl %s: %w (%s)", args[1], err, out)
		}
		return string(out), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	defer cancel()
	defer func() {
		c, done := context.WithTimeout(context.Background(), 6*time.Second)
		defer done()
		if err := s.Stop(c, p); err != nil {
			t.Error(err)
		}
	}()
	upstream, err := s.Start(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if err := upstream.Probe(ctx, p.Candidate); err != nil {
		t.Fatal(err)
	}
	if err := s.Stop(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "candidate-"+attempt+".sock")); !os.IsNotExist(err) {
		t.Fatalf("socket remained: %v", err)
	}
	t.Log("dedicated user unit started, served the pinned health identity, stopped and removed its socket")
}
