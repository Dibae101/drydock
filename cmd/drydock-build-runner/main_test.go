package main

import (
	"bytes"
	"context"
	"io"
	"time"

	"drydock/internal/buildlog"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRunnerExecutesOwnerDriverOnceAndScopesInput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("runner is Unix only")
	}
	root := t.TempDir()
	driver := filepath.Join(root, "driver")
	image := "sha256:" + strings.Repeat("f", 64)
	// A real child process checks the typed request and its isolated environment.
	script := "#!/bin/sh\nset -eu\ntest -z \"${DRYDOCK_FIXTURE_SECRET:-}\"\ncase \"$(cat)\" in *'owner/sample'*'bbbbbbb'*) ;; *) exit 11;; esac\nprintf '%s\\n' '" + image + "'\n"
	if err := os.WriteFile(driver, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DRYDOCK_FIXTURE_SECRET", "not passed to the driver")
	p := policy{Name: "fixture", Generation: "v1", Daemon: "fixture-daemon", Profile: strings.Repeat("a", 64), Driver: driver, Repositories: []string{"owner/sample"}}
	if err := validatePolicy(p); err != nil {
		t.Fatal(err)
	}
	mux := routes(p, root, runDriver)
	input := buildInput{Repo: "owner/sample", Revision: strings.Repeat("b", 40), Profile: p.Profile, Run: strings.Repeat("c", 48), Generation: p.Generation, Daemon: p.Daemon}
	post := func(h interface {
		ServeHTTP(http.ResponseWriter, *http.Request)
	}, v buildInput) *httptest.ResponseRecorder {
		b, _ := json.Marshal(v)
		r := httptest.NewRequest("POST", "/v1/build", bytes.NewReader(b))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	wrong := input
	wrong.Repo = "other/project"
	if w := post(mux, wrong); w.Code != 400 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := post(mux, input); w.Code != 200 || !strings.Contains(w.Body.String(), image) {
		t.Fatal(w.Code, w.Body.String())
	}
	w := post(routes(p, root, runDriver), input)
	if w.Code != 409 {
		t.Fatal("runner replayed an existing run", w.Code, w.Body.String())
	}
	result, err := os.ReadFile(filepath.Join(root, input.Run, "receipt.json"))
	if err != nil || !strings.Contains(string(result), input.Revision) {
		t.Fatal("receipt missing", err)
	}
	if err := os.Chmod(driver, 0777); err != nil {
		t.Fatal(err)
	}
	if err := validatePolicy(p); err == nil {
		t.Fatal("accepted writable driver")
	}
}

func TestPublicOutputArrivesBeforeTheBuildReceipt(t *testing.T) {
	root := t.TempDir()
	p := policy{Name: "fixture", Generation: "v1", Daemon: "fixture-daemon", Profile: strings.Repeat("a", 64), Repositories: []string{"owner/sample"}}
	input := buildInput{Repo: "owner/sample", Revision: strings.Repeat("b", 40), Profile: p.Profile, Run: strings.Repeat("c", 48), Generation: p.Generation, Daemon: p.Daemon}
	image := "sha256:" + strings.Repeat("f", 64)
	proceed := make(chan struct{})
	srv := httptest.NewServer(routes(p, root, func(ctx context.Context, _ policy, _ buildInput, _ string) (string, error) {
		emit := buildlog.Sink(ctx)
		if emit == nil {
			return "", io.ErrUnexpectedEOF
		}
		w := &buildlog.Writer{Emit: emit}
		io.WriteString(w, "unmarked internal detail\n"+buildlog.Prefix+"compile started\n"+buildlog.Prefix+"password=never-visible\n")
		select {
		case <-proceed:
			return image, nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	b, _ := json.Marshal(input)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/v1/build", bytes.NewReader(b))
	req.Header.Set("Accept", buildlog.MediaType)
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	dec := json.NewDecoder(res.Body)
	var evt buildlog.Event
	if err := dec.Decode(&evt); err != nil || evt.Line != "compile started" || len(evt.Result) != 0 {
		t.Fatalf("wrong live event: %+v, %v", evt, err)
	}
	close(proceed)
	evt = buildlog.Event{}
	if err := dec.Decode(&evt); err != nil || !bytes.Contains(evt.Result, []byte(image)) {
		t.Fatalf("wrong final receipt: %+v, %v", evt, err)
	}
}
