package servicerelease

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type httpFixtureRuntime struct {
	mu                  sync.Mutex
	candidate, attempt  string
	router              *Router
	fixture             *httptest.Server
	failRoutedCandidate bool
}

func newHTTPFixture(t *testing.T, p Plan, fail bool) *httpFixtureRuntime {
	t.Helper()
	r := &httpFixtureRuntime{failRoutedCandidate: fail}
	var err error
	r.router, err = NewRouter(p.Previous, p.Attempt, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, p.Previous)
	}))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/service", r.router)
	mux.HandleFunc("/candidate", func(w http.ResponseWriter, _ *http.Request) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.candidate == "" {
			w.WriteHeader(404)
			return
		}
		_, _ = io.WriteString(w, r.candidate)
	})
	r.fixture = httptest.NewServer(mux)
	t.Cleanup(r.fixture.Close)
	return r
}
func (r *httpFixtureRuntime) Active(context.Context, string) (string, error) {
	return r.router.Current().Digest, nil
}
func (r *httpFixtureRuntime) PrepareCandidate(_ context.Context, _ string, id, attempt string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	err := r.router.Register(id, attempt, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if r.failRoutedCandidate {
			w.WriteHeader(503)
			return
		}
		_, _ = io.WriteString(w, id)
	}))
	if err == nil {
		r.candidate = id
		r.attempt = attempt
	}
	return err
}
func (r *httpFixtureRuntime) ProbeCandidate(ctx context.Context, _ string, want, _ string) error {
	return r.probe(ctx, "/candidate", want)
}
func (r *httpFixtureRuntime) ProbeActive(ctx context.Context, _ string, want string) error {
	return r.probe(ctx, "/service", want)
}
func (r *httpFixtureRuntime) probe(ctx context.Context, route, want string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.fixture.URL+route, nil)
	if err != nil {
		return err
	}
	res, err := r.fixture.Client().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	got, err := io.ReadAll(io.LimitReader(res.Body, 128))
	if err != nil || res.StatusCode != 200 || string(got) != want || (route == "/service" && res.Header.Get(routeIdentityHeader) != want) {
		return errors.New("the private route did not confirm the expected healthy release")
	}
	return nil
}
func (r *httpFixtureRuntime) Swap(_ context.Context, _ string, from, to string) error {
	current := r.router.Current()
	if current.Digest != from {
		return ErrStale
	}
	_, err := r.router.Switch(current, to)
	return err
}
func (r *httpFixtureRuntime) DiscardCandidate(_ context.Context, _ string, id, attempt string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.candidate != id || r.attempt != attempt {
		return errors.New("candidate cleanup is not permitted")
	}
	if err := r.router.Discard(id, attempt); err != nil {
		return err
	}
	r.candidate = ""
	return nil
}
func TestReleaseHTTPRouteIdentityAndRollback(t *testing.T) {
	p := Plan{Service: "fixture", Attempt: strings.Repeat("d", 24), Previous: "sha256:" + strings.Repeat("a", 64), Candidate: "sha256:" + strings.Repeat("b", 64)}
	t.Run("release", func(t *testing.T) {
		r := newHTTPFixture(t, p, false)
		got, err := Apply(context.Background(), r, p)
		if err != nil || got.State != "verified" {
			t.Fatalf("release %v %v", got, err)
		}
		if err := r.ProbeActive(context.Background(), p.Service, p.Candidate); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("rollback", func(t *testing.T) {
		r := newHTTPFixture(t, p, true)
		got, err := Apply(context.Background(), r, p)
		if err == nil || got.State != "previous-verified" || !got.CleanupVerified {
			t.Fatalf("rollback %v %v", got, err)
		}
		if err := r.ProbeActive(context.Background(), p.Service, p.Previous); err != nil {
			t.Fatal(err)
		}
		if err := r.ProbeCandidate(context.Background(), p.Service, p.Candidate, p.Attempt); err == nil {
			t.Fatal("failed candidate still present")
		}
	})
}
