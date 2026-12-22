//go:build linux || darwin

package servicerelease

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDurableRouteRestoresIdentityAndGeneration(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "route.json")
	old, next := "sha256:"+strings.Repeat("a", 64), "sha256:"+strings.Repeat("b", 64)
	serve := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }
	}
	slots := []Registration{{old, strings.Repeat("1", 24), serve("previous")}, {next, strings.Repeat("2", 24), serve("candidate")}}
	first, err := OpenDurableRouter(path, old, slots)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Close() })
	stale := first.Current()
	latest, err := first.Switch(stale, next)
	if err != nil {
		t.Fatal(err)
	}
	if other, err := OpenDurableRouter(path, old, slots); err == nil {
		_ = other.Close()
		t.Fatal("allowed competing writer")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if other, err := OpenDurableRouter(path, old, slots[:1]); err == nil {
		_ = other.Close()
		t.Fatal("replaced missing active release with default")
	}
	second, err := OpenDurableRouter(path, old, slots)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if second.Current() != latest {
		t.Fatal("restart lost the route identity or generation")
	}
	if _, err := second.Switch(stale, old); !errors.Is(err, ErrStale) {
		t.Fatal("accepted stale approval after restart")
	}
	w := httptest.NewRecorder()
	second.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1/", nil))
	if w.Code != 200 || w.Body.String() != "candidate" || w.Header().Get(routeIdentityHeader) != next {
		t.Fatal("restarted router served wrong identity")
	}
	if _, err := first.Switch(latest, old); !errors.Is(err, errRouteClosed) {
		t.Fatal("closed router could still change state")
	}
}

func crashFixtureSlots() []Registration {
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })
	return []Registration{{"sha256:" + strings.Repeat("c", 64), strings.Repeat("3", 24), h}, {"sha256:" + strings.Repeat("d", 64), strings.Repeat("4", 24), h}}
}

func TestRouteStateHelperProcess(t *testing.T) {
	path := os.Getenv("DRYDOCK_ROUTE_CRASH_FIXTURE")
	if path == "" {
		t.Skip("subprocess only")
	}
	slots := crashFixtureSlots()
	r, err := OpenDurableRouter(path, slots[0].Digest, slots)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Switch(r.Current(), slots[1].Digest); err != nil {
		t.Fatal(err)
	}
	fmt.Println("cutover-committed")
	// Parent kills this process without calling Close or handling a signal.
	time.Sleep(20 * time.Second)
	t.Fatal("parent did not end test fixture")
}
func TestDurableRouteSurvivesForcedProcessExit(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "route.json")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, exe, "-test.run=^TestRouteStateHelperProcess$")
	child.Env = append(os.Environ(), "DRYDOCK_ROUTE_CRASH_FIXTURE="+path)
	output, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	var committed bool
	scanner := bufio.NewScanner(output)
	for scanner.Scan() {
		if scanner.Text() == "cutover-committed" {
			committed = true
			break
		}
	}
	killErr := child.Process.Kill()
	_ = child.Wait()
	if !committed || killErr != nil || ctx.Err() != nil {
		t.Fatal("could not force exit after committed switch")
	}
	slots := crashFixtureSlots()
	router, err := OpenDurableRouter(path, slots[0].Digest, slots)
	if err != nil {
		t.Fatal(err)
	}
	defer router.Close()
	if router.Current() != (Snapshot{slots[1].Digest, 2}) {
		t.Fatal("restart did not recover exact committed route")
	}
}
