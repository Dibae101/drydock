//go:build linux || darwin

package servicerelease

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type childSupervisor struct {
	dir  string
	fail bool
	plan Plan
	cmd  *exec.Cmd
	done chan error
}

func (s *childSupervisor) Start(ctx context.Context, p Plan) (*UnixUpstream, error) {
	if p != s.plan || s.cmd != nil {
		return nil, ErrInvalid
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	socket := filepath.Join(s.dir, "managed.sock")
	cmd := exec.Command(exe, "-test.run=^TestManagedServiceChild$")
	cmd.Env = append(os.Environ(), "DD_MANAGED_TEST_SOCKET="+socket, "DD_MANAGED_TEST_ID="+p.Candidate)
	if s.fail {
		cmd.Env = append(cmd.Env, "DD_MANAGED_TEST_FAIL=routed")
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	s.cmd = cmd
	s.done = make(chan error, 1)
	go func() { s.done <- cmd.Wait() }()
	for i := 0; i < 120; i++ {
		upstream, err := NewUnixUpstream(s.dir, "managed.sock")
		if err == nil {
			return upstream, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
	return nil, errors.New("candidate process did not expose its private socket")
}
func (s *childSupervisor) Stop(ctx context.Context, p Plan) error {
	if p != s.plan {
		return ErrInvalid
	}
	if s.cmd == nil {
		return nil
	}
	if err := s.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	select {
	case <-s.done:
		s.cmd = nil
		if err := os.Remove(filepath.Join(s.dir, "managed.sock")); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestManagedServiceChild(t *testing.T) {
	socket, id := os.Getenv("DD_MANAGED_TEST_SOCKET"), os.Getenv("DD_MANAGED_TEST_ID")
	if socket == "" {
		t.Skip("subprocess only")
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(socket, 0600); err != nil {
		_ = listener.Close()
		t.Fatal(err)
	}
	srv := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if os.Getenv("DD_MANAGED_TEST_FAIL") == "routed" && r.URL.Query().Get("routed") == "yes" {
			w.WriteHeader(503)
			return
		}
		_, _ = io.WriteString(w, id)
	})}
	if err := srv.Serve(listener); err != nil {
		t.Fatal(err)
	}
}

func TestManagedReleaseStartsAndStopsCandidate(t *testing.T) {
	for _, fail := range []bool{false, true} {
		name := "verified"
		if fail {
			name = "rollback"
		}
		t.Run(name, func(t *testing.T) {
			dir, err := os.MkdirTemp("", "dd-managed-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			dir, err = filepath.EvalSymlinks(dir)
			if err != nil {
				t.Fatal(err)
			}
			p := Plan{Service: "fixture", Previous: "sha256:" + strings.Repeat("a", 64), Candidate: "sha256:" + strings.Repeat("b", 64), Attempt: strings.Repeat("d", 24)}
			old := startPreparedSocket(t, dir, "old.sock", p.Previous, false)
			router, err := NewRouter(p.Previous, strings.Repeat("0", 24), old)
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(router)
			defer server.Close()
			sup := &childSupervisor{dir: dir, fail: fail, plan: p}
			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				_ = sup.Stop(ctx, p)
			})
			probe := func(ctx context.Context, id string) error {
				req, err := http.NewRequestWithContext(ctx, "GET", server.URL+upstreamHealthPath+"?routed=yes", nil)
				if err != nil {
					return err
				}
				res, err := server.Client().Do(req)
				if err != nil {
					return err
				}
				defer res.Body.Close()
				body, err := io.ReadAll(io.LimitReader(res.Body, 128))
				if err != nil || res.StatusCode != 200 || res.Header.Get(routeIdentityHeader) != id || string(body) != id {
					return errors.New("unexpected routed identity or health")
				}
				return nil
			}
			adapter, err := NewManagedRuntime(router, p, router.Current(), sup, probe)
			if err != nil {
				t.Fatal(err)
			}
			if sup.cmd != nil {
				t.Fatal("candidate started before apply")
			}
			out, err := Apply(context.Background(), adapter, p)
			if fail {
				if err == nil || out.State != "previous-verified" || !out.CleanupVerified || sup.cmd != nil {
					t.Fatalf("rollback %+v %v child active=%t", out, err, sup.cmd != nil)
				}
				if err := probe(context.Background(), p.Previous); err != nil {
					t.Fatal(err)
				}
			} else {
				if err != nil || out.State != "verified" || sup.cmd == nil {
					t.Fatalf("cutover %+v %v", out, err)
				}
				if err := probe(context.Background(), p.Candidate); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
