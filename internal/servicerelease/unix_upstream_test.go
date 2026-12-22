//go:build linux || darwin

package servicerelease

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnixUpstreamRealSocketAndReadOnlyRouting(t *testing.T) {
	dir, err := os.MkdirTemp("", "dd-sock-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	// Avoid the macOS path length limit under a long user temporary location.
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(dir, "fixture.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(socket, 0600); err != nil {
		listener.Close()
		t.Fatal(err)
	}
	id := "sha256:" + strings.Repeat("e", 64)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != upstreamHost || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Header.Get(routeIdentityHeader) != "" {
			t.Error("unsafe upstream request")
		}
		switch r.URL.Path {
		case upstreamHealthPath:
			_, _ = io.WriteString(w, id)
		case "/redirect":
			http.Redirect(w, r, "http://not-registered.invalid/", http.StatusFound)
		default:
			w.Header().Set("Set-Cookie", "example=unsafe")
			_, _ = io.WriteString(w, "private service")
		}
	})}
	go func() { _ = srv.Serve(listener) }()
	t.Cleanup(func() { _ = srv.Close() })
	u, err := NewUnixUpstream(dir, "fixture.sock")
	if err != nil {
		t.Fatal(err)
	}
	if err := u.Probe(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if err := u.Probe(context.Background(), "sha256:"+strings.Repeat("f", 64)); err == nil {
		t.Fatal("accepted the wrong release identity")
	}
	router, err := NewRouter(id, strings.Repeat("1", 24), u)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "http://127.0.0.1/", nil)
	req.URL.Scheme = ""
	req.URL.Host = ""
	req.Header.Set("Cookie", "secret=fixture")
	req.Header.Set("Authorization", "Bearer test")
	req.Header.Set(routeIdentityHeader, "spoofed")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != 200 || w.Body.String() != "private service" || w.Header().Get(routeIdentityHeader) != id || w.Header().Get("Set-Cookie") != "" {
		t.Fatalf("response %d %v", w.Code, w.Header())
	}
	redirect := httptest.NewRequest("GET", "/redirect", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, redirect)
	if w.Code != 502 || w.Header().Get("Location") != "" {
		t.Fatal("followed or exposed an upstream redirect")
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("POST", "/", nil))
	if w.Code != 405 {
		t.Fatal("forwarded an unsupported mutation")
	}
	if _, err := NewUnixUpstream(dir, "../fixture.sock"); err == nil {
		t.Fatal("allowed another socket scope")
	}
	if err := os.Symlink(socket, filepath.Join(dir, "alias.sock")); err != nil {
		t.Fatal(err)
	}
	if _, err := NewUnixUpstream(dir, "alias.sock"); err == nil {
		t.Fatal("allowed a symlink socket")
	}
}
