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
	"path/filepath"
	"strings"
	"testing"
)

func startPreparedSocket(t *testing.T, dir, name, id string, failRouted bool) *UnixUpstream {
	t.Helper()
	socket := filepath.Join(dir, name)
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(socket, 0600); err != nil {
		_ = l.Close()
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failRouted && r.URL.Query().Get("routed") == "yes" {
			w.WriteHeader(503)
			return
		}
		_, _ = io.WriteString(w, id)
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	upstream, err := NewUnixUpstream(dir, name)
	if err != nil {
		t.Fatal(err)
	}
	return upstream
}
func TestPreparedPrivateServiceReleaseAndRollback(t *testing.T) {
	for _, fail := range []bool{false, true} {
		name := "cutover"
		if fail {
			name = "rollback"
		}
		t.Run(name, func(t *testing.T) {
			dir, err := os.MkdirTemp("", "dd-runtime-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			dir, err = filepath.EvalSymlinks(dir)
			if err != nil {
				t.Fatal(err)
			}
			p := Plan{Service: "fixture", Previous: "sha256:" + strings.Repeat("1", 64), Candidate: "sha256:" + strings.Repeat("2", 64), Attempt: strings.Repeat("3", 24)}
			old := startPreparedSocket(t, dir, "old.sock", p.Previous, false)
			candidate := startPreparedSocket(t, dir, "candidate.sock", p.Candidate, fail)
			router, err := OpenDurableRouter(filepath.Join(dir, "route.json"), p.Previous, []Registration{{p.Previous, strings.Repeat("4", 24), old}})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = router.Close() })
			listener := httptest.NewServer(router)
			defer listener.Close()
			probe := func(ctx context.Context, want string) error {
				req, err := http.NewRequestWithContext(ctx, "GET", listener.URL+upstreamHealthPath+"?routed=yes", nil)
				if err != nil {
					return err
				}
				res, err := listener.Client().Do(req)
				if err != nil {
					return err
				}
				defer res.Body.Close()
				body, err := io.ReadAll(io.LimitReader(res.Body, 128))
				if err != nil || res.StatusCode != 200 || res.Header.Get(routeIdentityHeader) != want || string(body) != want {
					return errors.New("routed identity or health check failed")
				}
				return nil
			}
			adapter, err := NewPreparedRuntime(router, p, router.Current(), candidate, probe)
			if err != nil {
				t.Fatal(err)
			}
			report, err := Apply(context.Background(), adapter, p)
			want := p.Candidate
			if fail {
				want = p.Previous
				if err == nil || report.State != "previous-verified" || !report.CleanupVerified {
					t.Fatalf("expected verified rollback: %+v %v", report, err)
				}
			} else if err != nil || report.State != "verified" {
				t.Fatalf("expected verified cutover: %+v %v", report, err)
			}
			if err := probe(context.Background(), want); err != nil {
				t.Fatal(err)
			}
			if router.Current().Digest != want {
				t.Fatal("the private route has the wrong release")
			}
		})
	}
}
