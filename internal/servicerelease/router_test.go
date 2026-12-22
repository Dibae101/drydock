package servicerelease

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestRouterServesPinnedVersionsAndRejectsStaleRelease(t *testing.T) {
	previous, candidate := "sha256:"+strings.Repeat("a", 64), "sha256:"+strings.Repeat("b", 64)
	a, b := strings.Repeat("1", 24), strings.Repeat("2", 24)
	handler := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get(routeIdentityHeader) != "" {
				t.Error("client header reached upstream")
			}
			w.Header().Set(routeIdentityHeader, "spoofed by upstream")
			_, _ = io.WriteString(w, body)
		}
	}
	router, err := NewRouter(previous, a, handler("previous"))
	if err != nil {
		t.Fatal(err)
	}
	if err := router.Register(candidate, b, handler("candidate")); err != nil {
		t.Fatal(err)
	}
	if err := router.Register(candidate, a, handler("replacement")); err == nil {
		t.Fatal("overwrote an immutable slot")
	}
	check := func(id, body string) {
		req := httptest.NewRequest("GET", "http://127.0.0.1/", nil)
		req.Header.Set(routeIdentityHeader, "spoofed by client")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != 200 || w.Header().Get(routeIdentityHeader) != id || w.Body.String() != body {
			t.Fatalf("route %d %v %q", w.Code, w.Header(), w.Body)
		}
	}
	check(previous, "previous")
	before := router.Current()
	if _, err := router.Switch(before, "sha256:"+strings.Repeat("c", 64)); err == nil {
		t.Fatal("routed to an unregistered release")
	}
	var wg sync.WaitGroup
	var wins atomic.Int32
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := router.Switch(before, candidate); err == nil {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatal("competing release did not have exactly one winner")
	}
	check(candidate, "candidate")
	if err := router.Discard(candidate, b); err == nil {
		t.Fatal("discarded active release")
	}
	if _, err := router.Switch(router.Current(), previous); err != nil {
		t.Fatal(err)
	}
	check(previous, "previous")
	if _, err := router.Switch(before, candidate); !errors.Is(err, ErrStale) {
		t.Fatal("switch away and back accepted old snapshot")
	}
	if err := router.Discard(candidate, a); err == nil {
		t.Fatal("discarded another attempt's slot")
	}
	if err := router.Discard(candidate, b); err != nil {
		t.Fatal(err)
	}
}
